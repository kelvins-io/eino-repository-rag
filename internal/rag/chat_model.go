package rag

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	openaichat "github.com/cloudwego/eino-ext/components/model/openai"
	einomodel "github.com/cloudwego/eino/components/model"

	"github.com/kelvins-io/eino-repository-rag/internal/logger"
)

// chatAllowlist 限制请求可选的对话模型。空模型表示使用配置里的默认模型。
type chatAllowlist interface {
	Allows(model string) bool
}

type chatBinding struct {
	base einomodel.BaseChatModel
	tool einomodel.ToolCallingChatModel
}

type chatPool struct {
	mu    sync.Mutex
	cache map[string]chatBinding
}

// SetChatAllowlist 注入可选模型名单。问答请求里的 model 必须命中该名单。
func (p *Pipeline) SetChatAllowlist(list chatAllowlist) {
	if p == nil {
		return
	}
	p.allow = list
}

func (p *Pipeline) chatBinding(ctx context.Context, modelName string) (chatBinding, error) {
	modelName = strings.TrimSpace(modelName)
	if p == nil {
		return chatBinding{}, fmt.Errorf("rag pipeline is nil")
	}
	if modelName == "" || modelName == p.configuredChatModel() {
		return chatBinding{base: p.chat, tool: p.toolChat}, nil
	}
	if p.allow == nil || !p.allow.Allows(modelName) {
		return chatBinding{}, fmt.Errorf("无效的对话模型")
	}
	p.chats.mu.Lock()
	defer p.chats.mu.Unlock()
	if p.chats.cache == nil {
		p.chats.cache = map[string]chatBinding{}
	}
	if binding, ok := p.chats.cache[modelName]; ok {
		return binding, nil
	}
	if p.cfg == nil {
		return chatBinding{}, fmt.Errorf("chat config is nil")
	}
	maxTokens := p.cfg.Chat.MaxTokens
	temperature := p.cfg.Chat.Temperature
	timeout := time.Duration(p.cfg.Chat.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 120 * time.Second
	}
	chat, err := openaichat.NewChatModel(ctx, &openaichat.ChatModelConfig{
		APIKey:      p.cfg.Chat.APIKey,
		Model:       modelName,
		BaseURL:     p.cfg.Chat.BaseURL,
		MaxTokens:   &maxTokens,
		Temperature: &temperature,
		Timeout:     timeout,
	})
	if err != nil {
		return chatBinding{}, fmt.Errorf("create openai chat model: %w", err)
	}
	binding := chatBinding{base: chat, tool: chat}
	p.chats.cache[modelName] = binding
	return binding, nil
}

func (p *Pipeline) configuredChatModel() string {
	if p == nil || p.cfg == nil {
		return ""
	}
	return strings.TrimSpace(p.cfg.Chat.Model)
}

func (p *Pipeline) logAnswerModel(modelName string) {
	modelName = strings.TrimSpace(modelName)
	if modelName == "" {
		modelName = p.configuredChatModel()
	}
	logger.S().Infof("[rag] answer model=%s", modelName)
}

// retrievalLLMs 在请求指定了另一只对话模型时，用它完成路由、改写、分解和 HyDE。
func (p *Pipeline) retrievalLLMs(chat einomodel.BaseChatModel) (QueryRouter, QueryExpander, QueryDecomposer, HyDEGenerator) {
	if p == nil {
		return nil, nil, nil, nil
	}
	router, expander, decomposer, hyde := p.router, p.expander, p.decomposer, p.hyde
	if chat == nil || chat == p.chat || p.cfg == nil {
		return router, expander, decomposer, hyde
	}
	if p.cfg.RAG.QueryRoutingEnabled {
		router = newLLMQueryRouter(chat, p.cfg.RAG.QueryRoutingTimeoutSeconds)
	}
	if p.cfg.RAG.QueryExpandEnabled {
		expander = newLLMQueryExpander(chat, p.cfg.RAG.QueryExpandTimeoutSeconds)
	}
	if p.cfg.RAG.QueryDecomposeEnabled {
		decomposer = newLLMQueryDecomposer(chat, p.cfg.RAG.QueryDecomposeTimeoutSeconds)
	}
	if p.cfg.RAG.HyDEEnabled {
		hyde = newLLMHyDE(chat, p.cfg.RAG.HyDETimeoutSeconds)
	}
	return router, expander, decomposer, hyde
}
