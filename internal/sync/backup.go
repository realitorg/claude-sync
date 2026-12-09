package sync

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/tawanorg/claude-sync/internal/config"
)

// BackupPrefix holds the snapshots, one folder per device:
// _backups/<device>/<id>/part-00001.age, ..., then a "complete" marker once
// every part is uploaded. Push, pull and diff ignore it.
const BackupPrefix = "_backups/"

const backupComplete = "complete"

// backupIDLayout names a snapshot after its local start time.
const backupIDLayout = "20060102-150405"

// backupPartSize stays under the download limit: a snapshot is one encrypted
// stream, cut into objects of at most this size.
var backupPartSize int64 = 512 << 20

// backupNow is the clock naming snapshots, replaced in tests.
var backupNow = time.Now

// BackupInfo describes a snapshot stored remotely.
type BackupInfo struct {
	Device string
	ID     string
	Time   time.Time
	Parts  int
	Size   int64
}

// BackupDevice names this machine's backup folder. It is derived from the
// hostname once, then kept in ~/.claude-sync/device so it never drifts.
func BackupDevice() string {
	path := filepath.Join(config.ConfigDirPath(), "device")
	if data, err := os.ReadFile(path); err == nil {
		if name := strings.TrimSpace(string(data)); name != "" {
			return name
		}
	}
	name, _ := os.Hostname()
	name, _, _ = strings.Cut(strings.ToLower(name), ".")
	name = strings.NewReplacer("/", "-", "\\", "-", " ", "-").Replace(name)
	if name == "" {
		name = "unknown"
	}
	_ = os.WriteFile(path, []byte(name+"\n"), 0600)
	return name
}

func backupDir(device string) string { return BackupPrefix + device + "/" }

// Backup streams a snapshot of every synced file (tar, gzip, age) to storage,
// then keeps only the newest keep snapshots of this device.
func (s *Syncer) Backup(ctx context.Context, keep int) (*BackupInfo, error) {
	files, err := GetLocalFiles(s.claudeDir, s.syncPaths(), s.isExcluded)
	if err != nil {
		return nil, fmt.Errorf("failed to list local files: %w", err)
	}
	paths := make([]string, 0, len(files))
	for p := range files {
		paths = append(paths, p)
	}
	sort.Strings(paths)

	device := BackupDevice()
	now := backupNow()
	info := &BackupInfo{ID: now.Format(backupIDLayout), Time: now}
	parts := &partWriter{ctx: ctx, s: s, prefix: backupDir(device) + info.ID + "/"}

	err = func() error {
		aw, err := s.encryptor.EncryptWriter(parts)
		if err != nil {
			return err
		}
		if err := writeArchive(aw, s.claudeDir, paths); err != nil {
			return err
		}
		if err := aw.Close(); err != nil {
			return err
		}
		if err := parts.Close(); err != nil {
			return err
		}
		marker := parts.prefix + backupComplete
		if err := s.storage.Upload(ctx, marker, strings.NewReader(info.ID)); err != nil {
			return err
		}
		parts.keys = append(parts.keys, marker)
		return nil
	}()
	if err != nil {
		_ = parts.abort()
		if len(parts.keys) > 0 {
			_ = s.storage.DeleteBatch(context.Background(), parts.keys)
		}
		return nil, err
	}
	info.Parts = len(parts.keys) - 1
	info.Device = device
	info.Size = parts.total

	if err := s.pruneBackups(ctx, device, keep); err != nil {
		return info, fmt.Errorf("backup %s done, pruning failed: %w", info.ID, err)
	}
	return info, nil
}

// writeArchive streams the files as a gzipped tar into w. A file growing while
// it is read (a live session) is cut at the size it had when opened.
func writeArchive(w io.Writer, root string, paths []string) error {
	gz := gzip.NewWriter(w)
	tw := tar.NewWriter(gz)
	for _, rel := range paths {
		if err := addToArchive(tw, root, rel); err != nil {
			return err
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return gz.Close()
}

func addToArchive(tw *tar.Writer, root, rel string) error {
	f, err := os.Open(filepath.Join(root, filepath.FromSlash(rel)))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	fi, err := f.Stat()
	if err != nil {
		return err
	}
	if !fi.Mode().IsRegular() {
		return nil
	}
	hdr := &tar.Header{
		Name:    filepath.ToSlash(rel),
		Mode:    int64(fi.Mode().Perm()),
		Size:    fi.Size(),
		ModTime: fi.ModTime(),
	}
	if err := tw.WriteHeader(hdr); err != nil {
		return err
	}
	if _, err := io.CopyN(tw, f, fi.Size()); err != nil {
		return fmt.Errorf("failed to archive %s: %w", rel, err)
	}
	return nil
}

// partWriter streams what it receives into objects of backupPartSize, each
// uploaded while it is written.
type partWriter struct {
	ctx    context.Context
	s      *Syncer
	prefix string
	keys   []string
	total  int64

	pw      *io.PipeWriter
	written int64
	done    chan error
}

func (p *partWriter) Write(b []byte) (int, error) {
	n := 0
	for len(b) > 0 {
		if p.pw == nil {
			p.open()
		}
		chunk := b
		if room := backupPartSize - p.written; int64(len(chunk)) > room {
			chunk = chunk[:room]
		}
		m, err := p.pw.Write(chunk)
		n += m
		p.written += int64(m)
		p.total += int64(m)
		if err != nil {
			return n, err
		}
		b = b[m:]
		if p.written >= backupPartSize {
			if err := p.finishPart(); err != nil {
				return n, err
			}
		}
	}
	return n, nil
}

func (p *partWriter) open() {
	key := fmt.Sprintf("%spart-%05d.age", p.prefix, len(p.keys)+1)
	p.keys = append(p.keys, key)
	pr, pw := io.Pipe()
	p.pw, p.written, p.done = pw, 0, make(chan error, 1)
	go func() {
		err := p.s.storage.Upload(p.ctx, key, pr)
		_ = pr.CloseWithError(fmt.Errorf("upload of %s ended: %v", key, err))
		p.done <- err
	}()
}

func (p *partWriter) finishPart() error {
	_ = p.pw.Close()
	err := <-p.done
	p.pw = nil
	return err
}

// Close uploads the last part.
func (p *partWriter) Close() error {
	if p.pw == nil {
		return nil
	}
	return p.finishPart()
}

// abort stops the part being uploaded and returns its upload error.
func (p *partWriter) abort() error {
	if p.pw == nil {
		return nil
	}
	_ = p.pw.CloseWithError(fmt.Errorf("backup aborted"))
	err := <-p.done
	p.pw = nil
	return err
}

// ListBackups returns the complete snapshots of device, or of every device
// when device is empty, newest first.
func (s *Syncer) ListBackups(ctx context.Context, device string) ([]BackupInfo, error) {
	all, err := s.scanBackups(ctx, device)
	if err != nil {
		return nil, err
	}
	var backups []BackupInfo
	for _, b := range all {
		if b.complete {
			backups = append(backups, b.BackupInfo)
		}
	}
	return backups, nil
}

type scannedBackup struct {
	BackupInfo
	complete bool
	keys     []string
}

func (s *Syncer) scanBackups(ctx context.Context, device string) ([]scannedBackup, error) {
	prefix := BackupPrefix
	if device != "" {
		prefix = backupDir(device)
	}
	objects, err := s.storage.List(ctx, prefix)
	if err != nil {
		return nil, err
	}
	byID := map[string]*scannedBackup{}
	for _, obj := range objects {
		parts := strings.Split(strings.TrimPrefix(obj.Key, BackupPrefix), "/")
		if len(parts) != 3 {
			continue
		}
		dev, id, name := parts[0], parts[1], parts[2]
		b := byID[dev+"/"+id]
		if b == nil {
			t, _ := time.ParseInLocation(backupIDLayout, id, time.Local)
			b = &scannedBackup{BackupInfo: BackupInfo{Device: dev, ID: id, Time: t}}
			byID[dev+"/"+id] = b
		}
		b.keys = append(b.keys, obj.Key)
		if name == backupComplete {
			b.complete = true
			continue
		}
		b.Parts++
		b.Size += obj.Size
	}
	backups := make([]scannedBackup, 0, len(byID))
	for _, b := range byID {
		backups = append(backups, *b)
	}
	sort.Slice(backups, func(i, j int) bool {
		if backups[i].Device != backups[j].Device {
			return backups[i].Device < backups[j].Device
		}
		return backups[i].ID > backups[j].ID
	})
	return backups, nil
}

// pruneBackups keeps the newest keep complete snapshots of device and drops
// the leftovers of interrupted ones. It runs under the backup lock, so no
// snapshot of this device is being written.
func (s *Syncer) pruneBackups(ctx context.Context, device string, keep int) error {
	if keep < 1 {
		keep = 1
	}
	all, err := s.scanBackups(ctx, device)
	if err != nil {
		return err
	}
	var keys []string
	kept := 0
	for _, b := range all {
		if b.complete && kept < keep {
			kept++
			continue
		}
		keys = append(keys, b.keys...)
	}
	if len(keys) == 0 {
		return nil
	}
	return s.storage.DeleteBatch(ctx, keys)
}

// RestoreBackup extracts snapshot id of device into dir and returns the
// number of files. It never writes outside dir.
func (s *Syncer) RestoreBackup(ctx context.Context, device, id, dir string) (int, error) {
	all, err := s.scanBackups(ctx, device)
	if err != nil {
		return 0, err
	}
	var keys []string
	for _, b := range all {
		if b.ID == id && b.complete {
			for _, k := range b.keys {
				if !strings.HasSuffix(k, "/"+backupComplete) {
					keys = append(keys, k)
				}
			}
		}
	}
	if len(keys) == 0 {
		return 0, fmt.Errorf("no complete backup %s for %s", id, device)
	}
	sort.Strings(keys)

	pr := &partReader{ctx: ctx, s: s, keys: keys}
	defer pr.close()
	plain, err := s.encryptor.DecryptReader(pr)
	if err != nil {
		return 0, err
	}
	gz, err := gzip.NewReader(plain)
	if err != nil {
		return 0, err
	}
	defer func() { _ = gz.Close() }()
	return extractArchive(tar.NewReader(gz), dir)
}

func extractArchive(tr *tar.Reader, dir string) (int, error) {
	root, err := filepath.Abs(dir)
	if err != nil {
		return 0, err
	}
	count := 0
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return count, nil
		}
		if err != nil {
			return count, err
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		dst := filepath.Join(root, filepath.FromSlash(hdr.Name))
		if !isWithin(root, dst) || dst == root {
			return count, fmt.Errorf("unsafe path in backup: %s", hdr.Name)
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0700); err != nil {
			return count, err
		}
		f, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, os.FileMode(hdr.Mode).Perm()|0600)
		if err != nil {
			return count, err
		}
		_, err = io.Copy(f, tr)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return count, err
		}
		_ = os.Chtimes(dst, hdr.ModTime, hdr.ModTime)
		count++
	}
}

// partReader streams the parts of a snapshot one after the other.
type partReader struct {
	ctx  context.Context
	s    *Syncer
	keys []string
	cur  io.ReadCloser
}

func (r *partReader) Read(b []byte) (int, error) {
	for {
		if r.cur == nil {
			if len(r.keys) == 0 {
				return 0, io.EOF
			}
			rc, err := r.s.storage.Download(r.ctx, r.keys[0])
			if err != nil {
				return 0, err
			}
			r.cur, r.keys = rc, r.keys[1:]
		}
		n, err := r.cur.Read(b)
		if err == io.EOF {
			r.close()
			if n > 0 {
				return n, nil
			}
			continue
		}
		return n, err
	}
}

func (r *partReader) close() {
	if r.cur != nil {
		_ = r.cur.Close()
		r.cur = nil
	}
}
