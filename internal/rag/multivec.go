package rag

import (
	"strings"
	"unicode/utf8"

	"github.com/cloudwego/eino/schema"
)

const (
	reprContent = "content"
	reprTitle   = "title"
)

// buildTitleCompanion 为正文 chunk 生成标题/摘要向量文档（同 doc_id+chunk_index，便于 RRF 合并）。
func buildTitleCompanion(contentDoc *schema.Document) *schema.Document {
	if contentDoc == nil {
		return nil
	}
	embedText := buildTitleEmbedText(
		metaString(contentDoc.MetaData, "title"),
		metaString(contentDoc.MetaData, "section"),
		contentDoc.Content,
	)
	if strings.TrimSpace(embedText) == "" {
		return nil
	}
	meta := map[string]any{}
	for k, v := range contentDoc.MetaData {
		meta[k] = v
	}
	meta["repr"] = reprTitle
	meta["content_id"] = contentDoc.ID
	meta["body"] = contentDoc.Content
	return &schema.Document{
		ID:       "t-" + contentDoc.ID,
		Content:  embedText,
		MetaData: meta,
	}
}

func buildTitleEmbedText(title, section, content string) string {
	title = strings.TrimSpace(title)
	section = strings.TrimSpace(section)
	summary := summarizeForEmbed(content, 120)
	parts := make([]string, 0, 3)
	if title != "" {
		parts = append(parts, title)
	}
	if section != "" && !strings.EqualFold(section, title) {
		parts = append(parts, section)
	}
	if summary != "" {
		parts = append(parts, summary)
	}
	return strings.Join(parts, "\n")
}

func summarizeForEmbed(content string, maxRunes int) string {
	content = strings.Join(strings.Fields(strings.TrimSpace(content)), " ")
	if content == "" {
		return ""
	}
	if maxRunes <= 0 {
		maxRunes = 120
	}
	if utf8.RuneCountInString(content) <= maxRunes {
		return content
	}
	runes := []rune(content)
	return string(runes[:maxRunes])
}

// normalizeTitleHits 将标题向量命中还原为正文 chunk（同 ID，便于与 content 路 RRF）。
func normalizeTitleHits(docs []*schema.Document) []*schema.Document {
	if len(docs) == 0 {
		return docs
	}
	out := make([]*schema.Document, 0, len(docs))
	for _, d := range docs {
		if d == nil {
			continue
		}
		cloned := cloneDoc(d)
		if id := metaString(cloned.MetaData, "content_id"); id != "" {
			cloned.ID = id
		}
		if body := metaString(cloned.MetaData, "body"); body != "" {
			cloned.Content = body
		}
		if cloned.MetaData == nil {
			cloned.MetaData = map[string]any{}
		}
		cloned.MetaData["repr"] = reprTitle
		cloned.MetaData["channel"] = "dense_title"
		out = append(out, cloned)
	}
	return out
}

func isTitleRepr(m map[string]any) bool {
	return strings.EqualFold(metaString(m, "repr"), reprTitle)
}
