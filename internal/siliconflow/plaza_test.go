package siliconflow

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestParseQAModelsFiltersFreeToolChat(t *testing.T) {
	page := plazaPage(t, []map[string]any{
		plazaItem("Qwen/Qwen2.5-7B-Instruct", "Qwen2.5-7B-Instruct", "chat", "normal", true, "0", nil, 30),
		plazaItem("XingChenAGI/Xing4.1-Preview", "Xing4.1-Preview", "chat", "normal", true, "0", []string{"New | 限时免费"}, 10),
		plazaItem("deepseek-ai/DeepSeek-V4-Flash", "DeepSeek-V4-Flash", "chat", "normal", true, "3", nil, 1),
		plazaItem("deepseek-ai/DeepSeek-OCR", "DeepSeek-OCR", "chat", "normal", false, "0", []string{"限免"}, 2),
		plazaItem("Qwen/Qwen3-8B", "Qwen3-8B", "chat", "disable", true, "0", nil, 3),
		plazaItem("BAAI/bge-m3", "bge-m3", "embedding", "normal", true, "0", nil, 4),
		mixedPriceItem(),
	})

	got, err := ParseQAModels(page)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("models=%d %#v", len(got), got)
	}
	if got[0].ID != "XingChenAGI/Xing4.1-Preview" || got[0].FreeKind != FreeKindLimited {
		t.Fatalf("first=%+v", got[0])
	}
	if got[1].ID != "Qwen/Qwen2.5-7B-Instruct" || got[1].FreeKind != FreeKindFree {
		t.Fatalf("second=%+v", got[1])
	}
	if got[1].sort != 0 {
		t.Fatalf("sort leaked: %+v", got[1])
	}
}

func TestParseQAModelsAcceptsZeroNumericPrice(t *testing.T) {
	body := `{"models":[{"modelName":"Qwen/Qwen3-8B","DisplayName":"Qwen3-8B","type":"text","subType":"chat","status":"normal","functionCallSupport":true,"price":0,"inputPrice":0,"outputPrice":0,"pricing":[{"price":"0.00","specification":"prompt"},{"price":0,"specification":"completion"}],"contextLen":131072,"sort":1,"desc":"免费对话"}]}`
	got, err := ParseQAModels(body)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != "Qwen/Qwen3-8B" || got[0].ContextLen != 131072 {
		t.Fatalf("%+v", got)
	}
}

func TestCatalogRefreshKeepsLastGoodList(t *testing.T) {
	var fail bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") == "" {
			t.Errorf("missing user agent")
		}
		if fail {
			http.Error(w, "down", http.StatusBadGateway)
			return
		}
		_, _ = w.Write([]byte(plazaPage(t, []map[string]any{
			plazaItem("Qwen/Qwen3-8B", "Qwen3-8B", "chat", "normal", true, "0", nil, 1),
		})))
	}))
	defer srv.Close()

	cat := NewCatalog(srv.URL, time.Second)
	if err := cat.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !cat.Allows("Qwen/Qwen3-8B") {
		t.Fatal("expected allow")
	}
	if cat.Allows("deepseek-ai/DeepSeek-V4-Flash") {
		t.Fatal("paid model must be rejected")
	}
	if err := cat.Check(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	if err := cat.Check(context.Background(), "nope"); err == nil {
		t.Fatal("expected invalid model")
	}

	fail = true
	if err := cat.Refresh(context.Background()); err == nil {
		t.Fatal("expected refresh error")
	}
	if !cat.Allows("Qwen/Qwen3-8B") {
		t.Fatal("stale list dropped")
	}
	snap := cat.Snapshot()
	if len(snap.Models) != 1 || snap.FetchedAt == "" {
		t.Fatalf("%+v", snap)
	}
}

func TestCatalogCheckUnavailable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "down", http.StatusBadGateway)
	}))
	defer srv.Close()
	cat := NewCatalog(srv.URL, time.Second)
	err := cat.Check(context.Background(), "Qwen/Qwen3-8B")
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestNextMidnight(t *testing.T) {
	loc := time.FixedZone("CST", 8*60*60)
	now := time.Date(2026, 12, 7, 21, 56, 0, 0, loc)
	next := nextMidnight(now, loc)
	want := time.Date(2026, 12, 8, 0, 0, 0, 0, loc)
	if !next.Equal(want) {
		t.Fatalf("next=%s want=%s", next, want)
	}
	atMidnight := time.Date(2026, 12, 8, 0, 0, 0, 0, loc)
	if !nextMidnight(atMidnight, loc).Equal(atMidnight.Add(24 * time.Hour)) {
		t.Fatal("midnight should wait until the next day")
	}
}

func plazaPage(t *testing.T, models []map[string]any) string {
	t.Helper()
	payload, err := json.Marshal(map[string]any{"models": models})
	if err != nil {
		t.Fatal(err)
	}
	quoted, err := json.Marshal(string(payload))
	if err != nil {
		t.Fatal(err)
	}
	return `<script>self.__next_f.push([1,` + string(quoted) + `])</script>`
}

func plazaItem(id, name, subType, status string, functionCall bool, price string, labels []string, sort int) map[string]any {
	if labels == nil {
		labels = []string{}
	}
	return map[string]any{
		"modelName":           id,
		"DisplayName":         name,
		"type":                "text",
		"subType":             subType,
		"status":              status,
		"functionCallSupport": functionCall,
		"price":               price,
		"inputPrice":          0,
		"outputPrice":         0,
		"pricing": []map[string]any{
			{"price": price, "specification": "prompt"},
			{"price": price, "specification": "completion"},
		},
		"operationLabel": labels,
		"sort":           sort,
		"contextLen":     32768,
		"desc":           name,
	}
}

func mixedPriceItem() map[string]any {
	item := plazaItem("Qwen/Qwen3.5-4B", "Qwen3.5-4B", "chat", "normal", true, "0", nil, 5)
	item["inputPrice"] = 0.4
	return item
}
