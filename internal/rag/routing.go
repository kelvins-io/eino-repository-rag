package rag

import (
	"context"
	"encoding/json"
	"strings"
	"time"
	"unicode"

	einomodel "github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

// RetrieveIntent 检索意图，用于控制 expand / decompose / hyde / hybrid。
type RetrieveIntent string

const (
	IntentSimple   RetrieveIntent = "simple"
	IntentMultiHop RetrieveIntent = "multi_hop"
	IntentKeyword  RetrieveIntent = "keyword"
	IntentBroad    RetrieveIntent = "broad"
)

// RetrievePlan 一次检索的执行计划（由 routing 或默认配置得出）。
type RetrievePlan struct {
	Intent       RetrieveIntent
	UseExpand    bool
	UseDecompose bool
	UseHyDE      bool
	UseHybrid    bool
}

// QueryRouter 按意图生成检索计划。
type QueryRouter interface {
	Route(ctx context.Context, query string, defaults RetrievePlan) (RetrievePlan, error)
}

type llmQueryRouter struct {
	chat    einomodel.BaseChatModel
	timeout time.Duration
}

func newLLMQueryRouter(chat einomodel.BaseChatModel, timeoutSec int) *llmQueryRouter {
	d := time.Duration(timeoutSec) * time.Second
	if d <= 0 {
		d = 10 * time.Second
	}
	return &llmQueryRouter{chat: chat, timeout: d}
}

type routeJSON struct {
	Intent string `json:"intent"`
}

func (r *llmQueryRouter) Route(ctx context.Context, query string, defaults RetrievePlan) (RetrievePlan, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return defaults, nil
	}
	// 先用启发式兜底；LLM 失败时仍可用
	plan := planFromIntent(heuristicIntent(query), defaults)
	if r.chat == nil {
		return plan, nil
	}

	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	messages := []*schema.Message{
		{
			Role: schema.System,
			Content: `你是检索意图分类器。根据用户问题选择唯一 intent：
- simple: 单实体/单事实短问，追求低延迟
- multi_hop: 对比、因果链、多实体、需要拆子问题
- keyword: 术语/型号/错误码/专有名词检索，偏关键词
- broad: 开放探索、概述、如何做，适合同义改写扩召回
只输出 JSON：{"intent":"simple|multi_hop|keyword|broad"}，不要解释。`,
		},
		{Role: schema.User, Content: query},
	}
	resp, err := r.chat.Generate(ctx, messages)
	if err != nil {
		return plan, err
	}
	intent := parseRouteIntent(resp.Content)
	if intent == "" {
		return plan, nil
	}
	return planFromIntent(intent, defaults), nil
}

func parseRouteIntent(raw string) RetrieveIntent {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if i := strings.Index(s, "```"); i >= 0 {
		s = s[i+3:]
		s = strings.TrimPrefix(s, "json")
		s = strings.TrimSpace(s)
		if j := strings.Index(s, "```"); j >= 0 {
			s = strings.TrimSpace(s[:j])
		}
	}
	if start := strings.Index(s, "{"); start >= 0 {
		if end := strings.LastIndex(s, "}"); end > start {
			s = s[start : end+1]
		}
	}
	var obj routeJSON
	if err := json.Unmarshal([]byte(s), &obj); err != nil {
		lower := strings.ToLower(s)
		switch {
		case strings.Contains(lower, "multi_hop") || strings.Contains(lower, "multi-hop"):
			return IntentMultiHop
		case strings.Contains(lower, "keyword"):
			return IntentKeyword
		case strings.Contains(lower, "broad"):
			return IntentBroad
		case strings.Contains(lower, "simple"):
			return IntentSimple
		default:
			return ""
		}
	}
	switch strings.ToLower(strings.TrimSpace(obj.Intent)) {
	case "simple":
		return IntentSimple
	case "multi_hop", "multihop", "multi-hop":
		return IntentMultiHop
	case "keyword":
		return IntentKeyword
	case "broad":
		return IntentBroad
	default:
		return ""
	}
}

func planFromIntent(intent RetrieveIntent, defaults RetrievePlan) RetrievePlan {
	plan := defaults
	plan.Intent = intent
	switch intent {
	case IntentSimple:
		plan.UseExpand = false
		plan.UseDecompose = false
		plan.UseHyDE = false
		// hybrid 保持默认：短问也常受益于 BM25
	case IntentMultiHop:
		plan.UseDecompose = defaults.UseDecompose || true
		plan.UseExpand = false
		plan.UseHyDE = false
	case IntentKeyword:
		plan.UseExpand = false
		plan.UseDecompose = false
		plan.UseHyDE = false
		plan.UseHybrid = true
	case IntentBroad:
		plan.UseExpand = defaults.UseExpand || true
		plan.UseDecompose = false
		// HyDE 保持配置默认
	default:
		plan.Intent = IntentBroad
	}
	// 配置总开关为 false 时不允许打开
	if !defaults.UseExpand {
		plan.UseExpand = false
	}
	if !defaults.UseDecompose {
		plan.UseDecompose = false
	}
	if !defaults.UseHyDE {
		plan.UseHyDE = false
	}
	if !defaults.UseHybrid {
		plan.UseHybrid = false
	}
	return plan
}

func heuristicIntent(query string) RetrieveIntent {
	q := strings.TrimSpace(query)
	lower := strings.ToLower(q)
	runes := []rune(q)

	multiHints := []string{"对比", "比较", "区别", "差异", "以及", "和", "与", "分别", "哪些", "怎么从", "如何从", "先", "然后", "vs", "versus"}
	for _, h := range multiHints {
		if strings.Contains(lower, h) || strings.Contains(q, h) {
			// 「和/与」太宽，要求同时像对比句
			if h == "和" || h == "与" {
				if strings.Contains(q, "区别") || strings.Contains(q, "对比") || strings.Contains(q, "比较") ||
					strings.Contains(q, "差异") || strings.Contains(lower, " vs ") {
					return IntentMultiHop
				}
				continue
			}
			return IntentMultiHop
		}
	}

	// 错误码 / 纯 ASCII 术语短串
	letterDigit := 0
	for _, r := range runes {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			letterDigit++
		}
	}
	if len(runes) > 0 && letterDigit*10 >= len(runes)*8 && len(runes) <= 48 {
		if looksLikeKeyword(q) {
			return IntentKeyword
		}
	}
	if strings.ContainsAny(q, "0123456789") && (strings.Contains(lower, "error") || strings.Contains(q, "错误") ||
		strings.Contains(lower, "code") || strings.Contains(q, "报错")) {
		return IntentKeyword
	}

	broadHints := []string{"如何", "怎么", "怎样", "概述", "介绍", "有哪些", "为什么", "what", "how", "why"}
	for _, h := range broadHints {
		if strings.Contains(lower, h) || strings.Contains(q, h) {
			return IntentBroad
		}
	}
	if len(runes) <= 16 && !strings.ContainsAny(q, "？?") {
		return IntentSimple
	}
	if len(runes) <= 24 {
		return IntentSimple
	}
	return IntentBroad
}

func looksLikeKeyword(q string) bool {
	q = strings.TrimSpace(q)
	if q == "" {
		return false
	}
	hasSpace := strings.ContainsAny(q, " \t")
	hasCJK := false
	for _, r := range q {
		if r >= 0x4e00 && r <= 0x9fff {
			hasCJK = true
			break
		}
	}
	if !hasSpace && !hasCJK {
		return true
	}
	if strings.Count(q, "-") >= 1 && !hasCJK {
		return true
	}
	return false
}

func defaultRetrievePlan(expand, decompose, hyde, hybrid bool) RetrievePlan {
	return RetrievePlan{
		Intent:       IntentBroad,
		UseExpand:    expand,
		UseDecompose: decompose,
		UseHyDE:      hyde,
		UseHybrid:    hybrid,
	}
}
