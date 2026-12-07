package rag

import (
	"context"
	"testing"

	"github.com/kelvins-io/eino-repository-rag/internal/config"
)

type mapAllow map[string]struct{}

func (m mapAllow) Allows(id string) bool {
	_, ok := m[id]
	return ok
}

func TestChatBindingRejectsUnknownModel(t *testing.T) {
	p := &Pipeline{
		cfg:   &config.Config{Chat: config.ChatConfig{Model: "default-model", BaseURL: "https://example.invalid/v1"}},
		allow: mapAllow{"Qwen/Qwen3-8B": {}},
	}
	if _, err := p.chatBinding(context.Background(), "nope"); err == nil {
		t.Fatal("expected invalid model")
	}
	binding, err := p.chatBinding(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if binding.base != nil || binding.tool != nil {
		t.Fatal("empty model should use the unset default binding")
	}
	binding, err = p.chatBinding(context.Background(), "default-model")
	if err != nil {
		t.Fatal(err)
	}
	if binding.base != nil {
		t.Fatal("configured model should reuse the pipeline chat")
	}
	binding, err = p.chatBinding(context.Background(), "Qwen/Qwen3-8B")
	if err != nil {
		t.Fatal(err)
	}
	if binding.base == nil || binding.tool == nil {
		t.Fatal("allowed model should build a chat client")
	}
	again, err := p.chatBinding(context.Background(), "Qwen/Qwen3-8B")
	if err != nil {
		t.Fatal(err)
	}
	if again.base != binding.base {
		t.Fatal("chat client was not cached")
	}
}
