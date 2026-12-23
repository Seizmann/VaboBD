// Package media implements the image upload pipeline (REQUIREMENT.md §8):
// every upload passes through the backend, is re-encoded to WebP (which strips
// EXIF/metadata by construction), and only processed variants are stored.
package media

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"

	"github.com/Seizmann/VaboBD/apps/main-backend/internal/config"
)

// Storage is the S3-compatible object storage abstraction. Provider is
// recorded per media row so providers can change by configuration.
type Storage interface {
	Provider() string // "r2" or "b2"
	Put(ctx context.Context, key string, data []byte, contentType string) error
	Delete(ctx context.Context, key string) error
	URL(key string) string
}

type s3Storage struct {
	client     *minio.Client
	bucket     string
	provider   string
	publicBase string
}

func (s *s3Storage) Provider() string { return s.provider }

func (s *s3Storage) Put(ctx context.Context, key string, data []byte, contentType string) error {
	_, err := s.client.PutObject(ctx, s.bucket, key, bytes.NewReader(data), int64(len(data)),
		minio.PutObjectOptions{ContentType: contentType, CacheControl: "public, max-age=31536000, immutable"})
	if err != nil {
		return fmt.Errorf("storage put failed")
	}
	return nil
}

func (s *s3Storage) Delete(ctx context.Context, key string) error {
	if err := s.client.RemoveObject(ctx, s.bucket, key, minio.RemoveObjectOptions{}); err != nil {
		return fmt.Errorf("storage delete failed")
	}
	return nil
}

func (s *s3Storage) URL(key string) string {
	if s.publicBase == "" {
		return ""
	}
	return s.publicBase + "/" + key
}

// NewStorage builds the configured storage: R2 first, else B2, else nil
// (uploads then return 503 media_not_configured).
func NewStorage(cfg config.Config) (Storage, error) {
	if cfg.R2Configured() {
		endpoint := cfg.R2AccountID + ".r2.cloudflarestorage.com"
		client, err := minio.New(endpoint, &minio.Options{
			Creds:  credentials.NewStaticV4(cfg.R2AccessKeyID, cfg.R2SecretAccessKey, ""),
			Secure: true,
			Region: "auto",
		})
		if err != nil {
			return nil, fmt.Errorf("r2 storage init failed")
		}
		return &s3Storage{client: client, bucket: cfg.R2Bucket, provider: "r2", publicBase: cfg.R2PublicBaseURL}, nil
	}
	if cfg.B2Configured() {
		endpoint := strings.TrimPrefix(strings.TrimPrefix(cfg.B2Endpoint, "https://"), "http://")
		client, err := minio.New(endpoint, &minio.Options{
			Creds:  credentials.NewStaticV4(cfg.B2KeyID, cfg.B2ApplicationKey, ""),
			Secure: true,
			Region: cfg.B2Region,
		})
		if err != nil {
			return nil, fmt.Errorf("b2 storage init failed")
		}
		return &s3Storage{client: client, bucket: cfg.B2Bucket, provider: "b2", publicBase: cfg.B2PublicBaseURL}, nil
	}
	return nil, nil
}

// FakeStorage is an in-memory Storage for tests.
type FakeStorage struct {
	mu      sync.Mutex
	Objects map[string][]byte
}

func NewFakeStorage() *FakeStorage { return &FakeStorage{Objects: map[string][]byte{}} }

func (f *FakeStorage) Provider() string { return "r2" }

func (f *FakeStorage) Put(_ context.Context, key string, data []byte, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Objects[key] = append([]byte(nil), data...)
	return nil
}

func (f *FakeStorage) Delete(_ context.Context, key string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.Objects, key)
	return nil
}

func (f *FakeStorage) URL(key string) string { return "https://media.example.test/" + key }

func (f *FakeStorage) Has(key string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, ok := f.Objects[key]
	return ok
}
