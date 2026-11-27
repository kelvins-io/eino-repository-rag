package rag

import (
	"context"
	"fmt"
	"math"

	"github.com/cloudwego/eino/components/embedding"
	"github.com/cloudwego/eino/schema"
)

// selectMMR 用 Maximal Marginal Relevance 从候选中选出 k 条：
// score = λ * sim(query, d) − (1−λ) * max_{s∈S} sim(d, s)
// 相关性优先用文档已有 Score（归一化），否则用 query-doc 余弦；多样性用内容 embedding 余弦。
func selectMMR(
	ctx context.Context,
	emb embedding.Embedder,
	query string,
	docs []*schema.Document,
	k int,
	lambda float64,
) ([]*schema.Document, error) {
	if k <= 0 || len(docs) == 0 {
		return nil, nil
	}
	if len(docs) <= k {
		return docs, nil
	}
	if lambda <= 0 || lambda > 1 {
		lambda = 0.5
	}
	if emb == nil {
		return truncateDocs(docs, k), nil
	}

	texts := make([]string, 0, 1+len(docs))
	texts = append(texts, query)
	for _, d := range docs {
		if d == nil {
			texts = append(texts, "")
			continue
		}
		texts = append(texts, d.Content)
	}
	vecs, err := emb.EmbedStrings(ctx, texts)
	if err != nil {
		return nil, fmt.Errorf("mmr embed: %w", err)
	}
	if len(vecs) != len(texts) {
		return nil, fmt.Errorf("mmr embed length mismatch")
	}
	qVec := vecs[0]
	docVecs := vecs[1:]

	rel := make([]float64, len(docs))
	hasScore := false
	maxScore, minScore := math.Inf(-1), math.Inf(1)
	for _, d := range docs {
		if d == nil {
			continue
		}
		s := d.Score()
		if s != 0 {
			hasScore = true
		}
		if s > maxScore {
			maxScore = s
		}
		if s < minScore {
			minScore = s
		}
	}
	for i, d := range docs {
		if d == nil {
			continue
		}
		if hasScore && maxScore > minScore {
			rel[i] = (d.Score() - minScore) / (maxScore - minScore)
		} else if hasScore {
			rel[i] = 1
		} else {
			rel[i] = cosineSim(qVec, docVecs[i])
		}
	}

	selected := make([]int, 0, k)
	used := make([]bool, len(docs))
	for len(selected) < k {
		bestI := -1
		bestScore := math.Inf(-1)
		for i := range docs {
			if used[i] || docs[i] == nil {
				continue
			}
			div := 0.0
			if len(selected) > 0 {
				maxSim := math.Inf(-1)
				for _, j := range selected {
					sim := cosineSim(docVecs[i], docVecs[j])
					if sim > maxSim {
						maxSim = sim
					}
				}
				div = maxSim
			}
			score := lambda*rel[i] - (1-lambda)*div
			if score > bestScore {
				bestScore = score
				bestI = i
			}
		}
		if bestI < 0 {
			break
		}
		used[bestI] = true
		selected = append(selected, bestI)
	}

	out := make([]*schema.Document, 0, len(selected))
	for _, i := range selected {
		out = append(out, docs[i])
	}
	return out, nil
}

func cosineSim(a, b []float64) float64 {
	if len(a) == 0 || len(b) == 0 || len(a) != len(b) {
		return 0
	}
	var dot, na, nb float64
	for i := range a {
		dot += a[i] * b[i]
		na += a[i] * a[i]
		nb += b[i] * b[i]
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return dot / (math.Sqrt(na) * math.Sqrt(nb))
}
