package rag

import (
	"testing"
)

func TestHeuristicIntent(t *testing.T) {
	cases := []struct {
		q    string
		want RetrieveIntent
	}{
		{"A 和 B 的区别是什么", IntentMultiHop},
		{"对比 Redis 与 Memcached", IntentMultiHop},
		{"ECONNREFUSED", IntentKeyword},
		{"error code 500", IntentKeyword},
		{"请详细介绍一下知识库检索的整体流程与最佳实践", IntentBroad},
		{"如何配置 OCR", IntentBroad},
		{"上班时间", IntentSimple},
		{"什么是RAG", IntentSimple},
	}
	for _, tc := range cases {
		got := heuristicIntent(tc.q)
		if got != tc.want {
			t.Fatalf("q=%q got=%s want=%s", tc.q, got, tc.want)
		}
	}
}

func TestPlanFromIntentRespectsDefaults(t *testing.T) {
	defaults := defaultRetrievePlan(true, true, true, true)
	simple := planFromIntent(IntentSimple, defaults)
	if simple.UseExpand || simple.UseDecompose || simple.UseHyDE {
		t.Fatalf("simple should disable expand/decompose/hyde: %+v", simple)
	}
	off := defaultRetrievePlan(false, false, false, false)
	broad := planFromIntent(IntentBroad, off)
	if broad.UseExpand || broad.UseDecompose || broad.UseHyDE || broad.UseHybrid {
		t.Fatalf("disabled defaults must stay off: %+v", broad)
	}
	kw := planFromIntent(IntentKeyword, defaults)
	if !kw.UseHybrid || kw.UseExpand || kw.UseHyDE {
		t.Fatalf("keyword plan=%+v", kw)
	}
}

func TestParseRouteIntent(t *testing.T) {
	if got := parseRouteIntent(`{"intent":"multi_hop"}`); got != IntentMultiHop {
		t.Fatalf("got %s", got)
	}
	if got := parseRouteIntent("```json\n{\"intent\":\"keyword\"}\n```"); got != IntentKeyword {
		t.Fatalf("got %s", got)
	}
}
