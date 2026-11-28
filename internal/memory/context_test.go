package memory

import (
	"encoding/json"
	"testing"
	"time"
)

func TestFilterTurnsAfter(t *testing.T) {
	base := time.Unix(1_700_000_000, 0)
	turns := []ChatTurn{
		{Content: "a", Timestamp: base.Unix()},
		{Content: "b", Timestamp: base.Add(time.Minute).Unix()},
		{Content: "c", Timestamp: base.Add(2 * time.Minute).Unix()},
	}

	if got := filterTurnsAfter(turns, time.Time{}); len(got) != 3 {
		t.Fatalf("zero after should keep all, got %d", len(got))
	}

	got := filterTurnsAfter(turns, base)
	if len(got) != 2 || got[0].Content != "b" || got[1].Content != "c" {
		t.Fatalf("expected b,c after base, got %+v", got)
	}

	got = filterTurnsAfter(turns, base.Add(2*time.Minute))
	if len(got) != 0 {
		t.Fatalf("expected empty when after is last ts, got %+v", got)
	}
}

func TestRollingSummaryJSONRoundTrip(t *testing.T) {
	at := time.Unix(1_700_000_100, 0).UTC()
	payload := rollingSummary{
		Content:      "用户询问保证金",
		SummarizedAt: at.Unix(),
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	var back rollingSummary
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	if back.Content != payload.Content {
		t.Fatalf("content=%q", back.Content)
	}
	if back.SummarizedAt != payload.SummarizedAt {
		t.Fatalf("summarized_at=%d want %d", back.SummarizedAt, payload.SummarizedAt)
	}
}
