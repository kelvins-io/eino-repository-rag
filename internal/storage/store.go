package storage

import (
	"context"
	"fmt"
	"strings"

	"github.com/kelvins-io/eino-repository-rag/internal/config"
)

const (
	ProviderLocal = "local"
	ProviderOSS   = "oss"
)

// Store 文档原始文件存储（本地目录或 S3 兼容 OSS）。
type Store interface {
	Provider() string
	// Put 写入对象；返回写入 DB file_path 的引用（本地绝对路径或 OSS object key）。
	Put(ctx context.Context, key string, data []byte, contentType string) (ref string, err error)
	Exists(ctx context.Context, ref string) (bool, error)
	Delete(ctx context.Context, ref string) error
	// Materialize 得到可供 parser.ExtractFile 使用的本地路径；cleanup 必须调用（可 no-op）。
	Materialize(ctx context.Context, ref string) (localPath string, cleanup func(), err error)
}

// New 按 rag.storage.provider 创建存储后端。
func New(cfg config.RAGConfig) (Store, error) {
	provider := strings.ToLower(strings.TrimSpace(cfg.Storage.Provider))
	if provider == "" {
		provider = ProviderLocal
	}
	switch provider {
	case ProviderLocal:
		return NewLocal(cfg.UploadDir)
	case ProviderOSS, "s3", "minio":
		return NewOSS(cfg.Storage)
	default:
		return nil, fmt.Errorf("unsupported rag.storage.provider %q (want local|oss)", cfg.Storage.Provider)
	}
}

// ObjectKey 生成对象 key / 相对路径：{tenant}/{kb}/{nano}_{basename}
func ObjectKey(tenantID, knowledgeBaseID uint, safeBaseName string) string {
	return fmt.Sprintf("%d/%d/%s", tenantID, knowledgeBaseID, safeBaseName)
}
