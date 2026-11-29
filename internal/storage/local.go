package storage

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Local 将文档落在 uploadDir 下的本地文件系统。
type Local struct {
	root string
}

func NewLocal(uploadDir string) (*Local, error) {
	uploadDir = strings.TrimSpace(uploadDir)
	if uploadDir == "" {
		uploadDir = "./storage/uploads"
	}
	abs, err := filepath.Abs(uploadDir)
	if err != nil {
		return nil, fmt.Errorf("resolve upload_dir: %w", err)
	}
	if err := os.MkdirAll(abs, 0o755); err != nil {
		return nil, fmt.Errorf("create upload_dir: %w", err)
	}
	return &Local{root: abs}, nil
}

func (l *Local) Provider() string { return ProviderLocal }

func (l *Local) Put(_ context.Context, key string, data []byte, _ string) (string, error) {
	key = strings.TrimSpace(strings.ReplaceAll(key, `\`, "/"))
	if key == "" || strings.Contains(key, "..") {
		return "", fmt.Errorf("invalid storage key")
	}
	path := filepath.Join(l.root, filepath.FromSlash(key))
	if _, _, ok := pathWithinDir(path, l.root); !ok {
		return "", fmt.Errorf("refusing to write outside upload_dir")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return "", err
	}
	return path, nil
}

func (l *Local) Exists(_ context.Context, ref string) (bool, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return false, nil
	}
	st, err := os.Stat(ref)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}
	return !st.IsDir(), nil
}

func (l *Local) Delete(_ context.Context, ref string) error {
	return removeIndexedUpload(l.root, ref)
}

func (l *Local) Materialize(_ context.Context, ref string) (string, func(), error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return "", noopCleanup, fmt.Errorf("empty file path")
	}
	st, err := os.Stat(ref)
	if err != nil {
		return "", noopCleanup, err
	}
	if st.IsDir() {
		return "", noopCleanup, fmt.Errorf("%s is a directory", ref)
	}
	return ref, noopCleanup, nil
}

func noopCleanup() {}

// removeIndexedUpload 索引构建成功后删除本地上传文件，并尽量清掉空的租户/知识库目录。
func removeIndexedUpload(uploadDir, filePath string) error {
	uploadDir = strings.TrimSpace(uploadDir)
	filePath = strings.TrimSpace(filePath)
	if uploadDir == "" || filePath == "" {
		return nil
	}
	absFile, absDir, ok := pathWithinDir(filePath, uploadDir)
	if !ok {
		return fmt.Errorf("refusing to delete %s: outside upload_dir", filePath)
	}
	if err := os.Remove(absFile); err != nil && !os.IsNotExist(err) {
		return err
	}
	pruneEmptyParents(absFile, absDir)
	return nil
}

func pathWithinDir(file, dir string) (absFile, absDir string, ok bool) {
	var err error
	absFile, err = filepath.Abs(file)
	if err != nil {
		return "", "", false
	}
	absDir, err = filepath.Abs(dir)
	if err != nil {
		return "", "", false
	}
	rel, err := filepath.Rel(absDir, absFile)
	if err != nil {
		return "", "", false
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return "", "", false
	}
	return absFile, absDir, true
}

func pruneEmptyParents(filePath, uploadDirAbs string) {
	dir := filepath.Dir(filePath)
	prefix := strings.TrimRight(uploadDirAbs, string(os.PathSeparator)) + string(os.PathSeparator)
	for {
		abs, err := filepath.Abs(dir)
		if err != nil || abs == uploadDirAbs {
			return
		}
		if !strings.HasPrefix(abs, prefix) {
			return
		}
		if err := os.Remove(abs); err != nil {
			return
		}
		dir = filepath.Dir(abs)
	}
}
