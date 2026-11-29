package rag

import (
	"context"
	"fmt"
	"strings"
	"time"

	einomodel "github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"

	"github.com/kelvins-io/eino-repository-rag/internal/memory"
)

// llmSummarizer 使用聊天模型生成滚动历史摘要、跨会话合并与用户画像。
type llmSummarizer struct {
	chat    einomodel.BaseChatModel
	timeout time.Duration
}

func (s *llmSummarizer) withTimeout(ctx context.Context) (context.Context, context.CancelFunc) {
	if s.timeout <= 0 {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, s.timeout)
}

func (s *llmSummarizer) Summarize(ctx context.Context, previousSummary string, turns []memory.ChatTurn) (string, error) {
	if len(turns) == 0 {
		return previousSummary, nil
	}
	ctx, cancel := s.withTimeout(ctx)
	defer cancel()

	var b strings.Builder
	if previousSummary != "" {
		b.WriteString("已有摘要:\n")
		b.WriteString(previousSummary)
		b.WriteString("\n\n")
	}
	b.WriteString("待合并的对话:\n")
	for _, t := range turns {
		fmt.Fprintf(&b, "%s: %s\n", t.Role, t.Content)
	}

	messages := []*schema.Message{
		{
			Role: schema.System,
			Content: `你是对话记忆压缩助手。请将「已有摘要」与「待合并的对话」合并为一份简洁中文摘要。
保留：用户意图、关键实体、已确认结论、未解决问题。
不要编造，不要逐句复述。输出纯摘要正文，不要标题或列表前缀。`,
		},
		{
			Role:    schema.User,
			Content: b.String(),
		},
	}

	resp, err := s.chat.Generate(ctx, messages)
	if err != nil {
		return "", err
	}
	summary := strings.TrimSpace(resp.Content)
	if summary == "" {
		return previousSummary, nil
	}
	return summary, nil
}

func (s *llmSummarizer) MergeCrossSession(ctx context.Context, previousCross, sessionSummary string) (string, error) {
	sessionSummary = strings.TrimSpace(sessionSummary)
	if sessionSummary == "" {
		return previousCross, nil
	}
	ctx, cancel := s.withTimeout(ctx)
	defer cancel()

	var b strings.Builder
	if strings.TrimSpace(previousCross) != "" {
		b.WriteString("已有跨会话摘要:\n")
		b.WriteString(strings.TrimSpace(previousCross))
		b.WriteString("\n\n")
	}
	b.WriteString("本会话新摘要:\n")
	b.WriteString(sessionSummary)

	messages := []*schema.Message{
		{
			Role: schema.System,
			Content: `你是跨会话记忆合并助手。请将「已有跨会话摘要」与「本会话新摘要」合并为一份简洁中文跨会话摘要。
保留：跨多轮会话仍有效的用户意图、关键实体、已确认结论、未解决问题；淡化一次性寒暄与占位内容。
不要编造。输出纯摘要正文，不要标题或列表前缀。`,
		},
		{Role: schema.User, Content: b.String()},
	}
	resp, err := s.chat.Generate(ctx, messages)
	if err != nil {
		return "", err
	}
	out := strings.TrimSpace(resp.Content)
	if out == "" {
		if previousCross != "" {
			return previousCross, nil
		}
		return sessionSummary, nil
	}
	return out, nil
}

func (s *llmSummarizer) UpdateProfile(ctx context.Context, previousProfile, crossOrSessionSummary string) (string, error) {
	crossOrSessionSummary = strings.TrimSpace(crossOrSessionSummary)
	if crossOrSessionSummary == "" {
		return previousProfile, nil
	}
	ctx, cancel := s.withTimeout(ctx)
	defer cancel()

	var b strings.Builder
	if strings.TrimSpace(previousProfile) != "" {
		b.WriteString("已有用户画像:\n")
		b.WriteString(strings.TrimSpace(previousProfile))
		b.WriteString("\n\n")
	}
	b.WriteString("新的摘要材料:\n")
	b.WriteString(crossOrSessionSummary)

	messages := []*schema.Message{
		{
			Role: schema.System,
			Content: `你是用户长期画像助手。请根据「已有用户画像」与「新的摘要材料」更新一份简洁中文用户画像。
只保留稳定信息：偏好、角色/职责、关键实体、已确认结论、长期未决问题。
丢弃一次性问题、临时上下文与噪声。不要编造。输出纯画像正文，不要标题或列表前缀。`,
		},
		{Role: schema.User, Content: b.String()},
	}
	resp, err := s.chat.Generate(ctx, messages)
	if err != nil {
		return "", err
	}
	out := strings.TrimSpace(resp.Content)
	if out == "" {
		return previousProfile, nil
	}
	return out, nil
}
