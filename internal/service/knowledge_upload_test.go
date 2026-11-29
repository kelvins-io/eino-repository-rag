package service

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/kelvins-io/eino-repository-rag/internal/model"
	"github.com/kelvins-io/eino-repository-rag/internal/rag"
	"github.com/kelvins-io/eino-repository-rag/internal/storage"
)

func TestNormalizeImportSources(t *testing.T) {
	long := strings.Repeat("a", 1100)
	tests := []struct {
		name string
		raw  []string
		n    int
		want []string
	}{
		{"empty", nil, 3, []string{"", "", ""}},
		{"broadcast", []string{" https://a "}, 3, []string{"https://a", "https://a", "https://a"}},
		{"aligned", []string{"u1", "u2", "u3"}, 3, []string{"u1", "u2", "u3"}},
		{"partial", []string{"u1", "u2"}, 3, []string{"u1", "u2", ""}},
		{"truncate", []string{long}, 1, []string{long[:1024]}},
		{"zero files", []string{"u1"}, 0, []string{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := normalizeImportSources(tt.raw, tt.n)
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %#v want %#v", got, tt.want)
			}
		})
	}
}

func TestNormalizeImportTitles(t *testing.T) {
	long := strings.Repeat("t", 300)
	tests := []struct {
		name string
		raw  []string
		n    int
		want []string
	}{
		{"empty", nil, 2, []string{"", ""}},
		{"no broadcast", []string{" 仅首个 "}, 3, []string{"仅首个", "", ""}},
		{"aligned", []string{"a", "b"}, 2, []string{"a", "b"}},
		{"truncate", []string{long}, 1, []string{long[:256]}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := normalizeImportTitles(tt.raw, tt.n)
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %#v want %#v", got, tt.want)
			}
		})
	}
}

func TestSourceUploadExists(t *testing.T) {
	root := t.TempDir()
	blobs, err := storage.NewLocal(root)
	if err != nil {
		t.Fatal(err)
	}
	svc := &KnowledgeService{rag: rag.NewPipelineWithBlobStore(blobs)}

	if svc.uploadExists("") || svc.uploadExists("   ") {
		t.Fatal("empty path should be missing")
	}
	if svc.uploadExists(root) {
		t.Fatal("directory should not count as upload file")
	}
	file := filepath.Join(root, "a.md")
	if svc.uploadExists(file) {
		t.Fatal("missing file")
	}
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !svc.uploadExists(file) {
		t.Fatal("expected existing file")
	}

	docs := []*model.Document{
		{FilePath: file},
		{FilePath: filepath.Join(root, "missing.md")},
		{FilePath: ""},
		nil,
	}
	svc.attachSourceAvailable(docs)
	if !docs[0].SourceAvailable {
		t.Fatal("existing file should be available")
	}
	if docs[1].SourceAvailable || docs[2].SourceAvailable {
		t.Fatal("missing or empty path should not be available")
	}
}
