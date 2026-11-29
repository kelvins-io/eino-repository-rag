package storage

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"

	"github.com/kelvins-io/eino-repository-rag/internal/config"
)

// OSS 使用 S3 兼容对象存储（MinIO / 阿里云 OSS 等）。
type OSS struct {
	client *minio.Client
	bucket string
}

func NewOSS(cfg config.StorageConfig) (*OSS, error) {
	endpoint := strings.TrimSpace(cfg.Endpoint)
	accessKey := strings.TrimSpace(cfg.AccessKey)
	secretKey := strings.TrimSpace(cfg.SecretKey)
	bucket := strings.TrimSpace(cfg.Bucket)
	if endpoint == "" || accessKey == "" || secretKey == "" || bucket == "" {
		return nil, fmt.Errorf("oss storage requires endpoint, access_key, secret_key and bucket")
	}
	endpoint = strings.TrimPrefix(endpoint, "https://")
	endpoint = strings.TrimPrefix(endpoint, "http://")
	endpoint = strings.TrimSuffix(endpoint, "/")

	client, err := minio.New(endpoint, &minio.Options{
		Creds:  credentials.NewStaticV4(accessKey, secretKey, ""),
		Secure: cfg.UseSSL,
		Region: strings.TrimSpace(cfg.Region),
	})
	if err != nil {
		return nil, fmt.Errorf("create minio client: %w", err)
	}
	// force_path_style：MinIO 需要；minio-go 对非 AWS 主机默认 path-style
	_ = cfg.ForcePathStyle

	s := &OSS{client: client, bucket: bucket}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := s.ensureBucket(ctx); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *OSS) ensureBucket(ctx context.Context) error {
	exists, err := s.client.BucketExists(ctx, s.bucket)
	if err != nil {
		return fmt.Errorf("check bucket %s: %w", s.bucket, err)
	}
	if exists {
		return nil
	}
	if err := s.client.MakeBucket(ctx, s.bucket, minio.MakeBucketOptions{}); err != nil {
		resp := minio.ToErrorResponse(err)
		if resp.Code == "BucketAlreadyOwnedByYou" || resp.Code == "BucketAlreadyExists" {
			return nil
		}
		// 两个实例同时建桶时，后到的请求可能在错误码之外看到桶已存在。
		exists, checkErr := s.client.BucketExists(ctx, s.bucket)
		if checkErr == nil && exists {
			return nil
		}
		return fmt.Errorf("create bucket %s: %w", s.bucket, err)
	}
	return nil
}

func (s *OSS) Provider() string { return ProviderOSS }

func (s *OSS) Put(ctx context.Context, key string, data []byte, contentType string) (string, error) {
	key = normalizeObjectKey(key)
	if key == "" {
		return "", fmt.Errorf("invalid object key")
	}
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	_, err := s.client.PutObject(ctx, s.bucket, key, bytes.NewReader(data), int64(len(data)), minio.PutObjectOptions{
		ContentType: contentType,
	})
	if err != nil {
		return "", fmt.Errorf("put object %s: %w", key, err)
	}
	return key, nil
}

func (s *OSS) Exists(ctx context.Context, ref string) (bool, error) {
	ref = normalizeObjectKey(ref)
	if ref == "" {
		return false, nil
	}
	_, err := s.client.StatObject(ctx, s.bucket, ref, minio.StatObjectOptions{})
	if err != nil {
		errResp := minio.ToErrorResponse(err)
		if errResp.Code == "NoSuchKey" || errResp.StatusCode == http.StatusNotFound {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

func (s *OSS) Delete(ctx context.Context, ref string) error {
	ref = normalizeObjectKey(ref)
	if ref == "" {
		return nil
	}
	err := s.client.RemoveObject(ctx, s.bucket, ref, minio.RemoveObjectOptions{})
	if err != nil {
		errResp := minio.ToErrorResponse(err)
		if errResp.Code == "NoSuchKey" || errResp.StatusCode == http.StatusNotFound {
			return nil
		}
		return fmt.Errorf("delete object %s: %w", ref, err)
	}
	return nil
}

func (s *OSS) Materialize(ctx context.Context, ref string) (string, func(), error) {
	ref = normalizeObjectKey(ref)
	if ref == "" {
		return "", noopCleanup, fmt.Errorf("empty object key")
	}
	obj, err := s.client.GetObject(ctx, s.bucket, ref, minio.GetObjectOptions{})
	if err != nil {
		return "", noopCleanup, fmt.Errorf("get object %s: %w", ref, err)
	}
	defer obj.Close()

	base := filepath.Base(ref)
	if base == "." || base == "/" || base == "" {
		base = "upload.bin"
	}
	tmp, err := os.CreateTemp("", "eino-rag-oss-*_"+base)
	if err != nil {
		return "", noopCleanup, err
	}
	tmpPath := tmp.Name()
	cleanup := func() {
		_ = os.Remove(tmpPath)
	}
	if _, err := io.Copy(tmp, obj); err != nil {
		_ = tmp.Close()
		cleanup()
		return "", noopCleanup, fmt.Errorf("download object %s: %w", ref, err)
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return "", noopCleanup, err
	}
	return tmpPath, cleanup, nil
}

func normalizeObjectKey(key string) string {
	key = strings.TrimSpace(key)
	key = strings.ReplaceAll(key, `\`, "/")
	key = strings.TrimPrefix(key, "/")
	if key == "" || strings.Contains(key, "..") {
		return ""
	}
	return key
}
