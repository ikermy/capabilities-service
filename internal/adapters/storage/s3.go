package storage

import (
	"bytes"
	"context"
	"fmt"
	"strings"

	"github.com/ikermy/capabilities-service/internal/config"
	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

// S3Storage реализация ImageStorage на основе minio-go.
type S3Storage struct {
	client *minio.Client
	config config.S3Config
}

func NewS3Storage(cfg config.S3Config) (*S3Storage, error) {
	// minio-go expects endpoint without scheme
	endpoint := strings.TrimPrefix(cfg.Endpoint, "http://")
	endpoint = strings.TrimPrefix(endpoint, "https://")

	useSSL := strings.HasPrefix(cfg.Endpoint, "https://")

	minioClient, err := minio.New(endpoint, &minio.Options{
		Creds:  credentials.NewStaticV4(cfg.AccessKey, cfg.SecretKey, ""),
		Secure: useSSL,
		Region: cfg.Region,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to init s3 client: %w", err)
	}

	return &S3Storage{
		client: minioClient,
		config: cfg,
	}, nil
}

func (s *S3Storage) Upload(ctx context.Context, filename string, data []byte, contentType string) (string, error) {
	reader := bytes.NewReader(data)
	_, err := s.client.PutObject(ctx, s.config.Bucket, filename, reader, int64(len(data)), minio.PutObjectOptions{
		ContentType: contentType,
		// Можно добавить метадату или Cache-Control для CDN.
	})
	if err != nil {
		return "", fmt.Errorf("failed to upload image to s3: %w", err)
	}

	return fmt.Sprintf("%s/%s", s.config.PublicURL, filename), nil
}

// ─── Заглушка ────────────────────────────────────────────────────────────────

type MockStorage struct {
	cfg config.S3Config
}

func NewMockStorage(cfg config.S3Config) *MockStorage {
	return &MockStorage{cfg: cfg}
}

func (m *MockStorage) Upload(_ context.Context, filename string, _ []byte, _ string) (string, error) {
	// Имитация успешной загрузки
	return fmt.Sprintf("%s/%s", m.cfg.PublicURL, filename), nil
}
