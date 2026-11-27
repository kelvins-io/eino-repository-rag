package rag

import (
	"context"
	"fmt"
	"strings"
	"time"

	einomodel "github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

// HyDEGenerator 生成假想答案文档，供 dense/hybrid 检索使用。
type HyDEGenerator interface {
	Generate(ctx context.Context, query string) (string, error)
}

type llmHyDE struct {
	chat    einomodel.BaseChatModel
	timeout time.Duration
}

func newLLMHyDE(chat einomodel.BaseChatModel, timeoutSec int) *llmHyDE {
	d := time.Duration(timeoutSec) * time.Second
	if d <= 0 {
		d = 20 * time.Second
	}
	return &llmHyDE{chat: chat, timeout: d}
}

func (h *llmHyDE) Generate(ctx context.Context, query string) (string, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return "", nil
	}
	if h.chat == nil {
		return "", fmt.Errorf("hyde: chat model is nil")
	}
	ctx, cancel := context.WithTimeout(ctx, h.timeout)
	defer cancel()

	messages := []*schema.Message{
		{
			Role: schema.System,
			Content: `你是检索增强助手。请针对用户问题写一段「假想的知识库答案段落」，用于向量检索。
要求：
1. 用陈述句直接写可能出现在文档中的内容，不要问答格式，不要说「根据…」「无法确定」。
2. 包含关键实体、术语与数字占位，篇幅约 80–200 字。
3. 只输出正文，不要 markdown、标题或解释。`,
		},
		{Role: schema.User, Content: query},
	}
	resp, err := h.chat.Generate(ctx, messages)
	if err != nil {
		return "", fmt.Errorf("hyde generate: %w", err)
	}
	out := strings.TrimSpace(resp.Content)
	out = strings.Trim(out, "`\"'")
	return out, nil
}
