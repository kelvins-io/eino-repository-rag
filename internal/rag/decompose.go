package rag

import (
	"context"
	"fmt"
	"strings"
	"time"

	einomodel "github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

// QueryDecomposer 将对比 / 多跳问题拆成可独立检索的子问题。
type QueryDecomposer interface {
	Decompose(ctx context.Context, query string, n int) ([]string, error)
}

type llmQueryDecomposer struct {
	chat    einomodel.BaseChatModel
	timeout time.Duration
}

func newLLMQueryDecomposer(chat einomodel.BaseChatModel, timeoutSec int) *llmQueryDecomposer {
	d := time.Duration(timeoutSec) * time.Second
	if d <= 0 {
		d = 20 * time.Second
	}
	return &llmQueryDecomposer{chat: chat, timeout: d}
}

func (d *llmQueryDecomposer) Decompose(ctx context.Context, query string, n int) ([]string, error) {
	query = strings.TrimSpace(query)
	if query == "" || n <= 0 {
		return nil, nil
	}
	if d.chat == nil {
		return nil, fmt.Errorf("query decomposer: chat model is nil")
	}
	ctx, cancel := context.WithTimeout(ctx, d.timeout)
	defer cancel()

	messages := []*schema.Message{
		{
			Role: schema.System,
			Content: `你是检索子问题分解助手。将用户问题拆成若干条可独立检索的子问题。
要求：
1. 适合对比题、多跳题、多实体题；每条只覆盖一个可检索焦点。
2. 子问题应自洽、简短，不要回答问题，不要与原问题完全相同。
3. 条数不超过 N；若原问题很简单无需分解，返回空数组 []。
4. 只输出 JSON 字符串数组，例如 ["子问题1","子问题2"]，不要 markdown、不要解释。`,
		},
		{
			Role:    schema.User,
			Content: fmt.Sprintf("N=%d\n原问题：%s", n, query),
		},
	}
	resp, err := d.chat.Generate(ctx, messages)
	if err != nil {
		return nil, fmt.Errorf("query decompose generate: %w", err)
	}
	return dedupeQueries(query, parseExpandJSON(resp.Content, n)), nil
}
