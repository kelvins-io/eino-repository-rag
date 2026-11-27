package rag

import (
	"context"
	"strings"

	"github.com/cloudwego/eino/schema"

	"github.com/kelvins-io/eino-repository-rag/internal/logger"
)

// expandNeighborContext 对检索命中的 chunk 按同文档 chunk_index 左右扩窗，拼成更长上下文。
// 保留原命中 ID/分数/meta（引用仍指向命中块）；Content 替换为邻域拼接。
func (p *Pipeline) expandNeighborContext(ctx context.Context, docs []*schema.Document, window int) []*schema.Document {
	if p == nil || p.store == nil || len(docs) == 0 {
		return docs
	}
	if window <= 0 {
		window = 1
	}

	cache := make(map[string][]IndexedChunk)
	out := make([]*schema.Document, 0, len(docs))
	for _, d := range docs {
		if d == nil {
			continue
		}
		cloned := cloneDoc(d)
		cloned.WithScore(d.Score())

		docID := metaString(d.MetaData, "doc_id")
		idx := metaInt(d.MetaData, "chunk_index")
		if docID == "" {
			out = append(out, cloned)
			continue
		}
		chunks, ok := cache[docID]
		if !ok {
			list, err := p.store.ListChunks(ctx, docID)
			if err != nil {
				logger.S().Warnf("[rag] neighbor list chunks doc=%s: %v", docID, err)
				cache[docID] = nil
				out = append(out, cloned)
				continue
			}
			cache[docID] = list
			chunks = list
		}
		if len(chunks) == 0 {
			out = append(out, cloned)
			continue
		}

		expanded := joinNeighborChunks(chunks, idx, window)
		if expanded != "" && expanded != cloned.Content {
			cloned.Content = expanded
			if cloned.MetaData == nil {
				cloned.MetaData = map[string]any{}
			}
			cloned.MetaData["neighbor_expanded"] = true
			cloned.MetaData["neighbor_window"] = window
		}
		out = append(out, cloned)
	}
	return out
}

func joinNeighborChunks(chunks []IndexedChunk, hitIndex, window int) string {
	if len(chunks) == 0 {
		return ""
	}
	// chunks 已按 chunk_index 升序；用索引位置而非假设连续无洞
	pos := -1
	for i, c := range chunks {
		if c.ChunkIndex == hitIndex {
			pos = i
			break
		}
	}
	if pos < 0 {
		// 回退：按数值窗口扫
		var parts []string
		for _, c := range chunks {
			if c.ChunkIndex >= hitIndex-window && c.ChunkIndex <= hitIndex+window {
				if t := strings.TrimSpace(c.Content); t != "" {
					parts = append(parts, t)
				}
			}
		}
		return strings.Join(parts, "\n\n")
	}
	start := pos - window
	if start < 0 {
		start = 0
	}
	end := pos + window
	if end >= len(chunks) {
		end = len(chunks) - 1
	}
	parts := make([]string, 0, end-start+1)
	for i := start; i <= end; i++ {
		if t := strings.TrimSpace(chunks[i].Content); t != "" {
			parts = append(parts, t)
		}
	}
	return strings.Join(parts, "\n\n")
}
