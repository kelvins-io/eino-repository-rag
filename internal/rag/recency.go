package rag

import (
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/cloudwego/eino/schema"
)

// applyRecencyBoost 按文档 updated_at（优先）或 indexed_at 对分数做指数衰减加权。
// score' = score * (1 + weight * exp(-ageDays / halfLifeDays))
func applyRecencyBoost(docs []*schema.Document, weight, halfLifeDays float64, now time.Time) []*schema.Document {
	if len(docs) == 0 || weight <= 0 {
		return docs
	}
	if halfLifeDays <= 0 {
		halfLifeDays = 30
	}
	if now.IsZero() {
		now = time.Now()
	}
	out := make([]*schema.Document, len(docs))
	for i, d := range docs {
		if d == nil {
			continue
		}
		cloned := cloneDoc(d)
		base := d.Score()
		ts := metaUnix(d.MetaData, "updated_at")
		if ts == 0 {
			ts = metaUnix(d.MetaData, "indexed_at")
		}
		factor := 1.0
		if ts > 0 {
			ageDays := now.Sub(time.Unix(ts, 0)).Hours() / 24
			if ageDays < 0 {
				ageDays = 0
			}
			decay := math.Exp(-ageDays / halfLifeDays)
			factor = 1 + weight*decay
			if cloned.MetaData == nil {
				cloned.MetaData = map[string]any{}
			}
			cloned.MetaData["recency_factor"] = factor
		}
		cloned.WithScore(base * factor)
		out[i] = cloned
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i] == nil {
			return false
		}
		if out[j] == nil {
			return true
		}
		return out[i].Score() > out[j].Score()
	})
	return out
}

func metaUnix(m map[string]any, key string) int64 {
	s := strings.TrimSpace(metaString(m, key))
	if s == "" {
		return 0
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n <= 0 {
		return 0
	}
	return n
}
