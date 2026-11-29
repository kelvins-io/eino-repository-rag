package storage

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestLocalPutExistsDelete(t *testing.T) {
	root := t.TempDir()
	store, err := NewLocal(root)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	ref, err := store.Put(ctx, "1/9/doc.md", []byte("hello"), "text/markdown")
	if err != nil {
		t.Fatal(err)
	}
	ok, err := store.Exists(ctx, ref)
	if err != nil || !ok {
		t.Fatalf("exists=%v err=%v", ok, err)
	}
	path, cleanup, err := store.Materialize(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	if path != ref {
		t.Fatalf("materialize path=%q ref=%q", path, ref)
	}
	if err := store.Delete(ctx, ref); err != nil {
		t.Fatal(err)
	}
	ok, err = store.Exists(ctx, ref)
	if err != nil || ok {
		t.Fatalf("after delete exists=%v err=%v", ok, err)
	}
	if _, err := os.Stat(filepath.Join(root, "1")); !os.IsNotExist(err) {
		t.Fatalf("empty parents should be pruned, err=%v", err)
	}
}

func TestLocalDeleteRefusesOutside(t *testing.T) {
	root := t.TempDir()
	store, err := NewLocal(root)
	if err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(outside, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := store.Delete(context.Background(), outside); err == nil {
		t.Fatal("expected refusal")
	}
	if _, err := os.Stat(outside); err != nil {
		t.Fatalf("outside file should remain: %v", err)
	}
}

func TestRemoveIndexedUploadKeepsSibling(t *testing.T) {
	root := t.TempDir()
	kbDir := filepath.Join(root, "1", "9")
	if err := os.MkdirAll(kbDir, 0o755); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(kbDir, "a.md")
	keep := filepath.Join(kbDir, "b.md")
	_ = os.WriteFile(target, []byte("a"), 0o644)
	_ = os.WriteFile(keep, []byte("b"), 0o644)
	if err := removeIndexedUpload(root, target); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(keep); err != nil {
		t.Fatal(err)
	}
}

func TestPathWithinDir(t *testing.T) {
	root := t.TempDir()
	inside := filepath.Join(root, "1", "a.md")
	if _, _, ok := pathWithinDir(inside, root); !ok {
		t.Fatal("expected inside")
	}
	if _, _, ok := pathWithinDir(filepath.Join(root, "..", "x"), root); ok {
		t.Fatal("expected outside")
	}
}
