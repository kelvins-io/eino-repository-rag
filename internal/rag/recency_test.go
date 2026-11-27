package rag

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/cloudwego/eino/schema"
)

func TestApplyRecencyBoost(t *testing.T) {
	now := time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)
	fresh := &schema.Document{
		ID:       "a",
		Content:  "fresh",
		MetaData: map[string]any{"updated_at": strconv.FormatInt(now.Add(-24*time.Hour).Unix(), 10)},
	}
	fresh.WithScore(1.0)
	stale := &schema.Document{
		ID:       "b",
		Content:  "stale",
		MetaData: map[string]any{"updated_at": strconv.FormatInt(now.Add(-180*24*time.Hour).Unix(), 10)},
	}
	stale.WithScore(1.0)

	out := applyRecencyBoost([]*schema.Document{stale, fresh}, 0.5, 30, now)
	if len(out) != 2 {
		t.Fatalf("len=%d", len(out))
	}
	if out[0].ID != "a" {
		t.Fatalf("expected fresh first, got %s scores fresh=%v stale=%v", out[0].ID, out[0].Score(), out[1].Score())
	}
	if out[0].Score() <= out[1].Score() {
		t.Fatalf("fresh score=%v stale=%v", out[0].Score(), out[1].Score())
	}
}

func TestBuildTitleEmbedText(t *testing.T) {
	got := buildTitleEmbedText("手册", "第 1 章", "这是一段用于摘要的正文内容，应当被截断到合理长度。")
	if got == "" || !strings.Contains(got, "手册") || !strings.Contains(got, "第 1 章") {
		t.Fatalf("got %q", got)
	}
	comp := buildTitleCompanion(&schema.Document{
		ID:      "1-0-abcd",
		Content: "正文段落",
		MetaData: map[string]any{
			"title":       "文档",
			"doc_id":      "1",
			"chunk_index": 0,
		},
	})
	if comp == nil || comp.ID != "t-1-0-abcd" {
		t.Fatalf("companion=%+v", comp)
	}
	if metaString(comp.MetaData, "repr") != reprTitle || metaString(comp.MetaData, "body") != "正文段落" {
		t.Fatalf("meta=%v", comp.MetaData)
	}
	norm := normalizeTitleHits([]*schema.Document{comp})
	if len(norm) != 1 || norm[0].ID != "1-0-abcd" || norm[0].Content != "正文段落" {
		t.Fatalf("norm=%+v", norm[0])
	}
}
