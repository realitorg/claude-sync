package sync

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"path/filepath"
	"time"
)

// encodeTo writes src to w as the remote format: gzip, then age.
func (s *Syncer) encodeTo(w io.Writer, src io.Reader, transform func([]byte) []byte) error {
	aw, err := s.encryptor.EncryptWriter(w)
	if err != nil {
		return err
	}
	gz, err := gzip.NewWriterLevel(aw, gzip.BestSpeed)
	if err != nil {
		return err
	}
	if err := copyLines(gz, src, transform); err != nil {
		return err
	}
	if err := gz.Close(); err != nil {
		return err
	}
	return aw.Close()
}

// decodeFrom returns the plaintext of an object in the remote format. Objects
// written before compression was introduced are read as is.
func (s *Syncer) decodeFrom(r io.Reader) (io.Reader, func() error, error) {
	plain, err := s.encryptor.DecryptReader(r)
	if err != nil {
		return nil, nil, err
	}
	br := bufio.NewReader(plain)
	magic, _ := br.Peek(2)
	if len(magic) < 2 || magic[0] != 0x1f || magic[1] != 0x8b {
		return br, func() error { return nil }, nil
	}
	gz, err := gzip.NewReader(br)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to decompress: %w", err)
	}
	return &capReader{r: gz, left: maxDecompressedSize}, gz.Close, nil
}

// copyLines copies src to dst, line by line through transform when it is set.
// Session files are JSON lines: a path never spans two lines.
func copyLines(dst io.Writer, src io.Reader, transform func([]byte) []byte) error {
	if transform == nil {
		_, err := io.Copy(dst, src)
		return err
	}
	br := bufio.NewReaderSize(src, 1<<20)
	for {
		line, err := br.ReadBytes('\n')
		if len(line) > 0 {
			if _, werr := dst.Write(transform(line)); werr != nil {
				return werr
			}
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// capReader fails once more than left bytes are read.
type capReader struct {
	r    io.Reader
	left int64
}

func (c *capReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.left -= int64(n)
	if c.left < 0 {
		return n, fmt.Errorf("decompressed data exceeds %d MB", maxDecompressedSizeMB)
	}
	return n, err
}

// uploadFile streams a local file to storage. The state records the hash and
// size of exactly what was sent: a file still growing (a live session) is cut
// at the size it had when opened, and the rest goes with the next push.
func (s *Syncer) uploadFile(ctx context.Context, relativePath string) error {
	f, err := os.Open(filepath.Join(s.claudeDir, relativePath))
	if err != nil {
		return fmt.Errorf("failed to read file: %w", err)
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return fmt.Errorf("failed to read file: %w", err)
	}

	h := sha256.New()
	src := io.TeeReader(io.LimitReader(f, info.Size()), h)
	var transform func([]byte) []byte
	if IsPortableContentPath(relativePath) {
		transform = func(b []byte) []byte { return s.paths.NormalizeContent(relativePath, b) }
	}

	if err := s.uploadStream(ctx, s.remoteKey(relativePath), func(w io.Writer) error {
		return s.encodeTo(w, src, transform)
	}); err != nil {
		return err
	}

	s.state.UpdateFile(relativePath, info, hex.EncodeToString(h.Sum(nil)))
	s.state.MarkUploaded(relativePath)
	return nil
}

// uploadStream uploads what produce writes, without holding it in memory.
func (s *Syncer) uploadStream(ctx context.Context, key string, produce func(io.Writer) error) error {
	pr, pw := io.Pipe()
	done := make(chan error, 1)
	go func() {
		err := produce(pw)
		_ = pw.CloseWithError(err)
		done <- err
	}()
	uploadErr := s.storage.Upload(ctx, key, pr)
	_ = pr.CloseWithError(errors.New("upload ended"))
	produceErr := <-done
	if produceErr != nil && uploadErr == nil {
		return fmt.Errorf("failed to encode %s: %w", key, produceErr)
	}
	if uploadErr != nil {
		return fmt.Errorf("failed to upload: %w", uploadErr)
	}
	return nil
}

// downloadFile streams a remote file into place. It writes a temporary file
// next to the target and renames it, so an interrupted download never leaves a
// truncated file. If originalMtime is set, the file gets that modification time.
func (s *Syncer) downloadFile(ctx context.Context, relativePath, remoteKey string, originalMtime *time.Time) error {
	fullPath := filepath.Join(s.claudeDir, relativePath)
	if !isWithin(s.claudeDir, fullPath) || filepath.Clean(fullPath) == filepath.Clean(s.claudeDir) {
		return fmt.Errorf("refusing to write outside %s: %s", s.claudeDir, relativePath)
	}
	if err := os.MkdirAll(filepath.Dir(fullPath), 0700); err != nil {
		return fmt.Errorf("failed to create directory: %w", err)
	}

	rc, err := s.storage.Download(ctx, remoteKey)
	if err != nil {
		return fmt.Errorf("failed to download: %w", err)
	}
	defer func() { _ = rc.Close() }()
	plain, closePlain, err := s.decodeFrom(rc)
	if err != nil {
		return err
	}
	defer func() { _ = closePlain() }()

	var transform func([]byte) []byte
	if IsPortableContentPath(relativePath) {
		transform = func(b []byte) []byte { return s.paths.ResolveContent(relativePath, b) }
	}
	h := sha256.New()
	if err := writeAtomic(fullPath, plain, transform, h); err != nil {
		return err
	}

	if originalMtime != nil {
		if err := os.Chtimes(fullPath, *originalMtime, *originalMtime); err != nil {
			s.log("Warning: failed to restore mtime for %s: %v", relativePath, err)
		}
	}
	info, err := os.Stat(fullPath)
	if err != nil {
		return err
	}
	s.state.UpdateFile(relativePath, info, hex.EncodeToString(h.Sum(nil)))
	s.state.MarkUploaded(relativePath)
	return nil
}

// tempFilePrefix names download temp files; they are never synced.
const tempFilePrefix = ".claude-sync-"

// writeAtomic writes src to path through a temporary file in the same folder.
// Transcripts can contain secrets echoed by tools: new files are user-only, an
// existing file keeps its mode (an executable script stays executable).
func writeAtomic(path string, src io.Reader, transform func([]byte) []byte, h hash.Hash) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), tempFilePrefix+"*")
	if err != nil {
		return fmt.Errorf("failed to write file: %w", err)
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()

	if err := copyLines(io.MultiWriter(tmp, h), src, transform); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("failed to write file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("failed to write file: %w", err)
	}
	mode := os.FileMode(0600)
	if existing, err := os.Stat(path); err == nil {
		mode = existing.Mode().Perm()
	}
	if err := os.Chmod(tmpName, mode); err != nil {
		return fmt.Errorf("failed to write file: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("failed to write file: %w", err)
	}
	return nil
}

// putBlob uploads a small in-memory payload in the remote format.
func (s *Syncer) putBlob(ctx context.Context, key string, data []byte) error {
	return s.uploadStream(ctx, key, func(w io.Writer) error {
		return s.encodeTo(w, bytes.NewReader(data), nil)
	})
}

// getBlob downloads a small payload. found is false when the object cannot be
// fetched at all (usually: it does not exist).
func (s *Syncer) getBlob(ctx context.Context, key string) (data []byte, found bool, err error) {
	rc, err := s.storage.Download(ctx, key)
	if err != nil {
		return nil, false, nil
	}
	defer func() { _ = rc.Close() }()
	plain, closePlain, err := s.decodeFrom(rc)
	if err != nil {
		return nil, true, err
	}
	defer func() { _ = closePlain() }()
	data, err = io.ReadAll(plain)
	return data, true, err
}
