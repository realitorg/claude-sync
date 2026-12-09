package storage

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/aws/ratelimit"
	"github.com/aws/aws-sdk-go-v2/aws/retry"
)

// Provider represents a storage provider type
type Provider string

const (
	ProviderR2     Provider = "r2"
	ProviderS3     Provider = "s3"
	ProviderGCS    Provider = "gcs"
	ProviderWebDAV Provider = "webdav"
)

// MaxDownloadSizeMB caps a single downloaded object, in MB.
const MaxDownloadSizeMB = 1024

// MaxDownloadSize is MaxDownloadSizeMB in bytes.
// This prevents memory exhaustion from oversized or malicious remote files.
const MaxDownloadSize = MaxDownloadSizeMB << 20

// ObjectInfo contains metadata about a stored object
type ObjectInfo struct {
	Key          string
	Size         int64
	LastModified time.Time
	ETag         string
}

// Storage defines the interface for cloud storage operations
type Storage interface {
	// Upload streams r to the given key
	Upload(ctx context.Context, key string, r io.Reader) error

	// Download streams the object; the caller closes it. Reading more than
	// MaxDownloadSize fails.
	Download(ctx context.Context, key string) (io.ReadCloser, error)

	// Delete removes the object with the given key
	Delete(ctx context.Context, key string) error

	// DeleteBatch removes multiple objects in a single operation
	DeleteBatch(ctx context.Context, keys []string) error

	// List returns all objects with the given prefix
	List(ctx context.Context, prefix string) ([]ObjectInfo, error)

	// Head returns metadata for the given key without downloading content
	Head(ctx context.Context, key string) (*ObjectInfo, error)

	// BucketExists checks if the configured bucket exists
	BucketExists(ctx context.Context) (bool, error)
}

// New creates a new Storage instance based on the provided configuration
func New(cfg *StorageConfig) (Storage, error) {
	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("invalid storage config: %w", err)
	}

	switch cfg.Provider {
	case ProviderR2:
		return NewR2(cfg)
	case ProviderS3:
		return NewS3(cfg)
	case ProviderGCS:
		return NewGCS(cfg)
	case ProviderWebDAV:
		return NewWebDAV(cfg)
	default:
		return nil, fmt.Errorf("unsupported storage provider: %s", cfg.Provider)
	}
}

// NewR2 creates a new R2 storage adapter (implemented in r2/r2.go)
var NewR2 func(cfg *StorageConfig) (Storage, error)

// NewS3 creates a new S3 storage adapter (implemented in s3/s3.go)
var NewS3 func(cfg *StorageConfig) (Storage, error)

// NewGCS creates a new GCS storage adapter (implemented in gcs/gcs.go)
var NewGCS func(cfg *StorageConfig) (Storage, error)

// NewWebDAV creates a new WebDAV storage adapter (implemented in webdav/webdav.go)
var NewWebDAV func(cfg *StorageConfig) (Storage, error)

// LimitedReadCloser stops with an error once more than limit bytes are read,
// instead of silently truncating like io.LimitReader.
func LimitedReadCloser(rc io.ReadCloser, key string, limit int64) io.ReadCloser {
	return &limitedReadCloser{rc: rc, key: key, left: limit}
}

type limitedReadCloser struct {
	rc   io.ReadCloser
	key  string
	left int64
}

func (l *limitedReadCloser) Read(p []byte) (int, error) {
	n, err := l.rc.Read(p)
	l.left -= int64(n)
	if l.left < 0 {
		return n, fmt.Errorf("%s exceeds the maximum download size of %d MB", l.key, MaxDownloadSizeMB)
	}
	return n, err
}

func (l *limitedReadCloser) Close() error { return l.rc.Close() }

// NewRetryer retries a request up to 10 times, without the SDK's retry quota:
// a network drop (sleep, Wi-Fi change) must not fail a long backup.
func NewRetryer() aws.Retryer {
	return retry.NewStandard(func(o *retry.StandardOptions) {
		o.MaxAttempts = 10
		o.MaxBackoff = 30 * time.Second
		o.RateLimiter = ratelimit.None
	})
}
