package mcp

import (
	"testing"

	mcpsdk "github.com/mark3labs/mcp-go/mcp"
)

func TestAskQueryValidation(t *testing.T) {
	h := &handlers{deps: Deps{}}
	ctx := WithPrincipal(t.Context(), Principal{UserID: "1", TenantID: 1, Username: "u", TenantCode: "t"})

	req := mcpsdk.CallToolRequest{}
	req.Params.Name = "ask"
	req.Params.Arguments = map[string]any{"query": "   "}
	if _, err := h.buildQueryRequest(ctx, req); err == nil {
		t.Fatal("expected empty query error")
	}

	req.Params.Arguments = map[string]any{
		"query":              "什么是合规？",
		"knowledge_base_id":  5.0,
		"knowledge_base_ids": []any{1.0, 2.0},
		"directory_id":       9.0,
		"formats":            []any{"pdf", "md"},
		"session_id":         "ses-1",
	}
	q, err := h.buildQueryRequest(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if q.Query != "什么是合规？" || q.KnowledgeBaseID != 5 || q.SessionID != "ses-1" {
		t.Fatalf("unexpected query: %+v", q)
	}
	if len(q.KnowledgeBaseIDs) != 2 || q.KnowledgeBaseIDs[0] != 1 || q.KnowledgeBaseIDs[1] != 2 {
		t.Fatalf("kb ids=%v", q.KnowledgeBaseIDs)
	}
	if q.DirectoryID == nil || *q.DirectoryID != 9 {
		t.Fatalf("directory=%v", q.DirectoryID)
	}
	if len(q.Formats) != 2 {
		t.Fatalf("formats=%v", q.Formats)
	}
}

func TestToUint(t *testing.T) {
	n, err := toUint(float64(12))
	if err != nil || n != 12 {
		t.Fatalf("got %d %v", n, err)
	}
	if _, err := toUint(float64(-1)); err == nil {
		t.Fatal("expected error")
	}
	if _, err := toUint("x"); err == nil {
		t.Fatal("expected error")
	}
}

func TestNewServerRegistersTools(t *testing.T) {
	s := NewServer(Deps{})
	if s == nil {
		t.Fatal("nil server")
	}
}
