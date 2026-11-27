package rag

import (
	"context"
	"testing"

	"github.com/cloudwego/eino/components/embedding"
	"github.com/cloudwego/eino/schema"
)

type mmrMapEmbedder struct {
	vecs map[string][]float64
}

func (s *mmrMapEmbedder) EmbedStrings(_ context.Context, texts []string, _ ...embedding.Option) ([][]float64, error) {
	out := make([][]float64, len(texts))
	for i, t := range texts {
		if v, ok := s.vecs[t]; ok {
			out[i] = v
			continue
		}
		out[i] = []float64{float64(len(t)), 1, 0}
	}
	return out, nil
}

func TestSelectMMRPrefersDiversity(t *testing.T) {
	emb := &mmrMapEmbedder{vecs: map[string][]float64{
		"q":  {1, 0, 0},
		"a1": {1, 0, 0}, // 与 query 同向，彼此完全重合
		"a2": {1, 0, 0},
		"b":  {0, 1, 0}, // 与 a 正交
	}}
	docs := []*schema.Document{
		{ID: "a1", Content: "a1"},
		{ID: "a2", Content: "a2"},
		{ID: "b", Content: "b"},
	}
	docs[0].WithScore(1.0)
	docs[1].WithScore(0.99)
	docs[2].WithScore(0.5)

	got, err := selectMMR(context.Background(), emb, "q", docs, 2, 0.5)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("len=%d", len(got))
	}
	// 第一名应是相关最高的 a1；第二名在多样性下倾向 b 而非近重复 a2
	if got[0].ID != "a1" {
		t.Fatalf("first=%s", got[0].ID)
	}
	if got[1].ID != "b" {
		t.Fatalf("second=%s want b (diversity)", got[1].ID)
	}
}

func TestSelectMMRShortCircuit(t *testing.T) {
	docs := []*schema.Document{{ID: "1", Content: "x"}, {ID: "2", Content: "y"}}
	got, err := selectMMR(context.Background(), nil, "q", docs, 5, 0.5)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("len=%d", len(got))
	}
}
