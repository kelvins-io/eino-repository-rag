package rag

import (
	"strings"
	"testing"
)

func TestJoinNeighborChunks(t *testing.T) {
	chunks := []IndexedChunk{
		{ChunkIndex: 0, Content: "A"},
		{ChunkIndex: 1, Content: "B"},
		{ChunkIndex: 2, Content: "C"},
		{ChunkIndex: 3, Content: "D"},
	}
	got := joinNeighborChunks(chunks, 1, 1)
	if got != "A\n\nB\n\nC" {
		t.Fatalf("got %q", got)
	}
	got = joinNeighborChunks(chunks, 0, 1)
	if got != "A\n\nB" {
		t.Fatalf("edge got %q", got)
	}
	got = joinNeighborChunks(chunks, 3, 2)
	if got != "B\n\nC\n\nD" {
		t.Fatalf("end got %q", got)
	}
}

func TestBuildRedisFilterFormats(t *testing.T) {
	f := buildRedisFilter(&RetrieveFilter{
		TenantID: "1",
		Formats:  []string{"PDF", ".md", "docx"},
	})
	want := "@format:{pdf|markdown|docx}"
	if !strings.Contains(f, want) {
		t.Fatalf("filter=%q want substring %q", f, want)
	}
	mf := buildMilvusFilter(&RetrieveFilter{Formats: []string{"pdf", "md"}})
	if !strings.Contains(mf, `metadata["format"] == "pdf"`) || !strings.Contains(mf, `metadata["format"] == "markdown"`) {
		t.Fatalf("milvus filter=%q", mf)
	}
}
