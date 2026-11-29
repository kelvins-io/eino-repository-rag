package rag

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/kelvins-io/eino-repository-rag/internal/config"
	"github.com/kelvins-io/eino-repository-rag/internal/storage"
)

func TestPipelineSaveUploadAndDeleteLocal(t *testing.T) {
	root := t.TempDir()
	blobs, err := storage.NewLocal(root)
	if err != nil {
		t.Fatal(err)
	}
	p := NewPipelineWithBlobStore(blobs)
	p.cfg = &config.Config{RAG: config.RAGConfig{UploadDir: root}}
	ref, err := p.SaveUpload(1, 9, "doc.md", []byte("hello"))
	if err != nil {
		t.Fatal(err)
	}
	if !p.UploadExists(context.Background(), ref) {
		t.Fatal("expected upload to exist")
	}
	if err := p.removeIndexedUpload(ref); err != nil {
		t.Fatal(err)
	}
	if p.UploadExists(context.Background(), ref) {
		t.Fatal("expected upload removed")
	}
	if _, err := os.Stat(filepath.Join(root, "1")); !os.IsNotExist(err) {
		t.Fatalf("empty tenant dir should be pruned: %v", err)
	}
}

func TestPipelineDeleteUploadMissingIsOK(t *testing.T) {
	root := t.TempDir()
	blobs, err := storage.NewLocal(root)
	if err != nil {
		t.Fatal(err)
	}
	p := NewPipelineWithBlobStore(blobs)
	missing := filepath.Join(root, "1", "gone.md")
	if err := p.DeleteUpload(context.Background(), missing); err != nil {
		t.Fatal(err)
	}
}
