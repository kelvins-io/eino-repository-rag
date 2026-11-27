package rag

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"

	redisindexer "github.com/cloudwego/eino-ext/components/indexer/redis"
	redisretriever "github.com/cloudwego/eino-ext/components/retriever/redis"
	"github.com/cloudwego/eino/components/embedding"
	einoretriever "github.com/cloudwego/eino/components/retriever"
	"github.com/cloudwego/eino/schema"
	"github.com/redis/go-redis/v9"

	"github.com/kelvins-io/eino-repository-rag/internal/config"
	"github.com/kelvins-io/eino-repository-rag/internal/logger"
)

type redisVectorStore struct {
	cfg      *config.Config
	rdb      *redis.Client
	embedder embedding.Embedder
}

func newRedisVectorStore(ctx context.Context, cfg *config.Config, rdb *redis.Client, emb embedding.Embedder) (*redisVectorStore, error) {
	s := &redisVectorStore{cfg: cfg, rdb: rdb, embedder: emb}
	if err := s.ensureIndex(ctx); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *redisVectorStore) ensureIndex(ctx context.Context) error {
	exists, err := s.rdb.Do(ctx, "FT.INFO", s.cfg.Redis.IndexName).Result()
	if err == nil && exists != nil {
		logger.S().Infof("[rag] redis vector index %s already exists", s.cfg.Redis.IndexName)
		// 兼容旧索引：尝试补充分类字段
		_, _ = s.rdb.Do(ctx, "FT.ALTER", s.cfg.Redis.IndexName, "SCHEMA", "ADD", "kb_id", "TAG").Result()
		_, _ = s.rdb.Do(ctx, "FT.ALTER", s.cfg.Redis.IndexName, "SCHEMA", "ADD", "directory_id", "TAG").Result()
		_, _ = s.rdb.Do(ctx, "FT.ALTER", s.cfg.Redis.IndexName, "SCHEMA", "ADD", "source", "TEXT").Result()
		_, _ = s.rdb.Do(ctx, "FT.ALTER", s.cfg.Redis.IndexName, "SCHEMA", "ADD", "repr", "TAG").Result()
		_, _ = s.rdb.Do(ctx, "FT.ALTER", s.cfg.Redis.IndexName, "SCHEMA", "ADD", "body", "TEXT").Result()
		_, _ = s.rdb.Do(ctx, "FT.ALTER", s.cfg.Redis.IndexName, "SCHEMA", "ADD", "content_id", "TAG").Result()
		_, _ = s.rdb.Do(ctx, "FT.ALTER", s.cfg.Redis.IndexName, "SCHEMA", "ADD", "updated_at", "TAG").Result()
		_, _ = s.rdb.Do(ctx, "FT.ALTER", s.cfg.Redis.IndexName, "SCHEMA", "ADD", "indexed_at", "TAG").Result()
		return nil
	}

	_, err = s.rdb.Do(ctx,
		"FT.CREATE", s.cfg.Redis.IndexName,
		"ON", "HASH",
		"PREFIX", "1", s.cfg.Redis.KeyPrefix,
		"SCHEMA",
		"content", "TEXT",
		"body", "TEXT",
		"doc_id", "TAG",
		"tenant_id", "TAG",
		"user_id", "TAG",
		"kb_id", "TAG",
		"directory_id", "TAG",
		"title", "TEXT",
		"format", "TAG",
		"chunk_index", "TAG",
		"page", "TAG",
		"source", "TEXT",
		"repr", "TAG",
		"content_id", "TAG",
		"updated_at", "TAG",
		"indexed_at", "TAG",
		s.cfg.Redis.VectorField, "VECTOR", "HNSW", "6",
		"TYPE", "FLOAT32",
		"DIM", strconv.Itoa(s.cfg.Redis.VectorDim),
		"DISTANCE_METRIC", "COSINE",
	).Result()
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "index already exists") {
			// 兼容旧索引：尝试补充字段
			_ = s.rdb.Do(ctx, "FT.ALTER", s.cfg.Redis.IndexName, "SCHEMA", "ADD", "tenant_id", "TAG").Err()
			_ = s.rdb.Do(ctx, "FT.ALTER", s.cfg.Redis.IndexName, "SCHEMA", "ADD", "format", "TAG").Err()
			_ = s.rdb.Do(ctx, "FT.ALTER", s.cfg.Redis.IndexName, "SCHEMA", "ADD", "chunk_index", "TAG").Err()
			_ = s.rdb.Do(ctx, "FT.ALTER", s.cfg.Redis.IndexName, "SCHEMA", "ADD", "page", "TAG").Err()
			_ = s.rdb.Do(ctx, "FT.ALTER", s.cfg.Redis.IndexName, "SCHEMA", "ADD", "source", "TEXT").Err()
			_ = s.rdb.Do(ctx, "FT.ALTER", s.cfg.Redis.IndexName, "SCHEMA", "ADD", "repr", "TAG").Err()
			_ = s.rdb.Do(ctx, "FT.ALTER", s.cfg.Redis.IndexName, "SCHEMA", "ADD", "body", "TEXT").Err()
			_ = s.rdb.Do(ctx, "FT.ALTER", s.cfg.Redis.IndexName, "SCHEMA", "ADD", "content_id", "TAG").Err()
			_ = s.rdb.Do(ctx, "FT.ALTER", s.cfg.Redis.IndexName, "SCHEMA", "ADD", "updated_at", "TAG").Err()
			_ = s.rdb.Do(ctx, "FT.ALTER", s.cfg.Redis.IndexName, "SCHEMA", "ADD", "indexed_at", "TAG").Err()
			return nil
		}
		return fmt.Errorf("create redis vector index: %w", err)
	}
	logger.S().Infof("[rag] created redis vector index %s", s.cfg.Redis.IndexName)
	return nil
}

func (s *redisVectorStore) Store(ctx context.Context, docs []*schema.Document) error {
	indexer, err := redisindexer.NewIndexer(ctx, &redisindexer.IndexerConfig{
		Client:    s.rdb,
		KeyPrefix: s.cfg.Redis.KeyPrefix,
		BatchSize: 10,
		Embedding: s.embedder,
		DocumentToHashes: func(ctx context.Context, d *schema.Document) (*redisindexer.Hashes, error) {
			return &redisindexer.Hashes{
				Key: d.ID,
				Field2Value: map[string]redisindexer.FieldValue{
					"content": {
						Value:    d.Content,
						EmbedKey: s.cfg.Redis.VectorField,
					},
					"body":         {Value: metaString(d.MetaData, "body")},
					"doc_id":       {Value: metaString(d.MetaData, "doc_id")},
					"tenant_id":    {Value: metaString(d.MetaData, "tenant_id")},
					"user_id":      {Value: metaString(d.MetaData, "user_id")},
					"kb_id":        {Value: metaString(d.MetaData, "kb_id")},
					"directory_id": {Value: metaString(d.MetaData, "directory_id")},
					"title":        {Value: metaString(d.MetaData, "title")},
					"format":       {Value: metaString(d.MetaData, "format")},
					"chunk_index":  {Value: metaString(d.MetaData, "chunk_index")},
					"page":         {Value: metaString(d.MetaData, "page")},
					"source":       {Value: metaString(d.MetaData, "source")},
					"repr":         {Value: metaString(d.MetaData, "repr")},
					"content_id":   {Value: metaString(d.MetaData, "content_id")},
					"updated_at":   {Value: metaString(d.MetaData, "updated_at")},
					"indexed_at":   {Value: metaString(d.MetaData, "indexed_at")},
				},
			}, nil
		},
	})
	if err != nil {
		return fmt.Errorf("create redis indexer: %w", err)
	}
	if _, err := indexer.Store(ctx, docs); err != nil {
		return fmt.Errorf("redis store vectors: %w", err)
	}
	return nil
}

// DeleteByDocID 通过 RediSearch TAG 查找并删除该文档的全部向量 hash
func (s *redisVectorStore) DeleteByDocID(ctx context.Context, docID string) error {
	docID = strings.TrimSpace(docID)
	if docID == "" {
		return fmt.Errorf("doc_id is required")
	}

	filter := fmt.Sprintf("@doc_id:{%s}", escapeRedisTag(docID))
	const pageSize = 1000
	// 删除后结果集会收缩，始终从 offset=0 拉取，直到清空
	for {
		raw, err := s.rdb.Do(ctx,
			"FT.SEARCH", s.cfg.Redis.IndexName,
			filter,
			"NOCONTENT",
			"LIMIT", 0, pageSize,
		).Result()
		if err != nil {
			// 索引不存在时视为无需清理
			if strings.Contains(strings.ToLower(err.Error()), "unknown index name") ||
				strings.Contains(strings.ToLower(err.Error()), "no such index") {
				return nil
			}
			return fmt.Errorf("redis search vectors by doc_id=%s: %w", docID, err)
		}

		keys, _, err := parseFTSearchKeys(raw)
		if err != nil {
			return fmt.Errorf("parse redis search result: %w", err)
		}
		if len(keys) == 0 {
			return nil
		}

		if err := s.rdb.Del(ctx, keys...).Err(); err != nil {
			return fmt.Errorf("redis delete vectors doc_id=%s: %w", docID, err)
		}
	}
}

// ListChunks 按 doc_id 读出已索引分块。
func (s *redisVectorStore) ListChunks(ctx context.Context, docID string) ([]IndexedChunk, error) {
	docID = strings.TrimSpace(docID)
	if docID == "" {
		return nil, fmt.Errorf("doc_id is required")
	}
	// 排除标题/摘要伴生向量，避免 chunk 列表重复
	filter := fmt.Sprintf("@doc_id:{%s} -@repr:{%s}", escapeRedisTag(docID), escapeRedisTag(reprTitle))
	raw, err := s.rdb.Do(ctx,
		"FT.SEARCH", s.cfg.Redis.IndexName,
		filter,
		"RETURN", 2, "content", "chunk_index",
		"LIMIT", 0, maxListedChunks,
	).Result()
	if err != nil {
		msg := strings.ToLower(err.Error())
		if strings.Contains(msg, "unknown index name") || strings.Contains(msg, "no such index") {
			return []IndexedChunk{}, nil
		}
		return nil, fmt.Errorf("redis list chunks doc_id=%s: %w", docID, err)
	}
	rows, err := parseFTSearchFieldRows(raw)
	if err != nil {
		return nil, err
	}
	out := make([]IndexedChunk, 0, len(rows))
	for _, fields := range rows {
		idx, _ := strconv.Atoi(strings.TrimSpace(fields["chunk_index"]))
		out = append(out, IndexedChunk{ChunkIndex: idx, Content: fields["content"]})
	}
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].ChunkIndex < out[j].ChunkIndex
	})
	return out, nil
}

func parseFTSearchFieldRows(raw any) ([]map[string]string, error) {
	arr, ok := raw.([]any)
	if !ok || len(arr) == 0 {
		return nil, fmt.Errorf("unexpected FT.SEARCH result type %T", raw)
	}
	rows := make([]map[string]string, 0)
	for i := 1; i < len(arr); i++ {
		if _, isFields := arr[i].([]any); isFields {
			continue
		}
		if i+1 >= len(arr) {
			break
		}
		fieldArr, ok := arr[i+1].([]any)
		if !ok {
			continue
		}
		fields := map[string]string{}
		for j := 0; j+1 < len(fieldArr); j += 2 {
			fk, _ := anyToString(fieldArr[j])
			fv, _ := anyToString(fieldArr[j+1])
			fields[fk] = fv
		}
		rows = append(rows, fields)
		i++
	}
	return rows, nil
}

// parseFTSearchKeys 解析 FT.SEARCH NOCONTENT 返回值：[total, key1, key2, ...]
func parseFTSearchKeys(raw any) ([]string, int, error) {
	arr, ok := raw.([]any)
	if !ok || len(arr) == 0 {
		return nil, 0, fmt.Errorf("unexpected FT.SEARCH result type %T", raw)
	}
	total, err := toInt(arr[0])
	if err != nil {
		return nil, 0, err
	}
	keys := make([]string, 0, len(arr)-1)
	for _, item := range arr[1:] {
		switch v := item.(type) {
		case string:
			if v != "" {
				keys = append(keys, v)
			}
		case []byte:
			if len(v) > 0 {
				keys = append(keys, string(v))
			}
		}
	}
	return keys, total, nil
}

func toInt(v any) (int, error) {
	switch t := v.(type) {
	case int64:
		return int(t), nil
	case int:
		return t, nil
	case uint64:
		return int(t), nil
	case string:
		n, err := strconv.Atoi(t)
		return n, err
	case []byte:
		n, err := strconv.Atoi(string(t))
		return n, err
	default:
		return 0, fmt.Errorf("cannot convert %T to int", v)
	}
}

func (s *redisVectorStore) Retrieve(ctx context.Context, query string, filter *RetrieveFilter, topK int) ([]*schema.Document, error) {
	if topK <= 0 {
		topK = s.cfg.RAG.TopK
	}
	retriever, err := redisretriever.NewRetriever(ctx, &redisretriever.RetrieverConfig{
		Client:       s.rdb,
		Index:        s.cfg.Redis.IndexName,
		VectorField:  s.cfg.Redis.VectorField,
		TopK:         topK,
		Embedding:    s.embedder,
		ReturnFields: []string{"content", "body", "doc_id", "tenant_id", "user_id", "kb_id", "directory_id", "title", "format", "chunk_index", "page", "source", "repr", "content_id", "updated_at", "indexed_at", s.cfg.Redis.VectorField},
		DocumentConverter: func(ctx context.Context, doc redis.Document) (*schema.Document, error) {
			content := doc.Fields["content"]
			if body := strings.TrimSpace(doc.Fields["body"]); body != "" && strings.EqualFold(doc.Fields["repr"], reprTitle) {
				content = body
			}
			return &schema.Document{
				ID:      doc.ID,
				Content: content,
				MetaData: map[string]any{
					"doc_id":       doc.Fields["doc_id"],
					"tenant_id":    doc.Fields["tenant_id"],
					"user_id":      doc.Fields["user_id"],
					"kb_id":        doc.Fields["kb_id"],
					"directory_id": doc.Fields["directory_id"],
					"title":        doc.Fields["title"],
					"format":       doc.Fields["format"],
					"chunk_index":  doc.Fields["chunk_index"],
					"page":         doc.Fields["page"],
					"source":       doc.Fields["source"],
					"repr":         doc.Fields["repr"],
					"content_id":   doc.Fields["content_id"],
					"body":         doc.Fields["body"],
					"updated_at":   doc.Fields["updated_at"],
					"indexed_at":   doc.Fields["indexed_at"],
					"channel":      "dense",
				},
			}, nil
		},
	})
	if err != nil {
		return nil, fmt.Errorf("create redis retriever: %w", err)
	}

	filterQuery := buildRedisFilter(filter)
	opts := []einoretriever.Option{einoretriever.WithTopK(topK)}
	if filterQuery != "" {
		opts = append(opts, redisretriever.WithFilterQuery(filterQuery))
	}
	docs, err := retriever.Retrieve(ctx, query, opts...)
	if err != nil {
		return nil, fmt.Errorf("redis retrieve: %w", err)
	}
	return docs, nil
}

func buildRedisFilter(filter *RetrieveFilter) string {
	if filter == nil {
		return ""
	}
	var parts []string
	if filter.TenantID != "" {
		parts = append(parts, fmt.Sprintf("@tenant_id:{%s}", escapeRedisTag(filter.TenantID)))
	}
	if filter.UserID != "" {
		parts = append(parts, fmt.Sprintf("@user_id:{%s}", escapeRedisTag(filter.UserID)))
	}
	if kbFilter := redisKBFilter(filter); kbFilter != "" {
		parts = append(parts, kbFilter)
	}
	if len(filter.DirectoryIDs) > 0 {
		escaped := make([]string, 0, len(filter.DirectoryIDs))
		for _, id := range filter.DirectoryIDs {
			if id == "" {
				continue
			}
			escaped = append(escaped, escapeRedisTag(id))
		}
		if len(escaped) == 1 {
			parts = append(parts, fmt.Sprintf("@directory_id:{%s}", escaped[0]))
		} else if len(escaped) > 1 {
			parts = append(parts, fmt.Sprintf("@directory_id:{%s}", strings.Join(escaped, "|")))
		}
	}
	if len(filter.Formats) > 0 {
		escaped := make([]string, 0, len(filter.Formats))
		for _, f := range filter.Formats {
			f = normalizeFormatFacet(f)
			if f == "" {
				continue
			}
			escaped = append(escaped, escapeRedisTag(f))
		}
		if len(escaped) == 1 {
			parts = append(parts, fmt.Sprintf("@format:{%s}", escaped[0]))
		} else if len(escaped) > 1 {
			parts = append(parts, fmt.Sprintf("@format:{%s}", strings.Join(escaped, "|")))
		}
	}
	if r := strings.TrimSpace(filter.Repr); r != "" {
		parts = append(parts, fmt.Sprintf("@repr:{%s}", escapeRedisTag(r)))
	}
	if x := strings.TrimSpace(filter.ExcludeRepr); x != "" {
		parts = append(parts, fmt.Sprintf("-@repr:{%s}", escapeRedisTag(x)))
	}
	return strings.Join(parts, " ")
}

func redisKBFilter(filter *RetrieveFilter) string {
	ids := collectKnowledgeBaseIDs(filter)
	if len(ids) == 0 {
		return ""
	}
	escaped := make([]string, 0, len(ids))
	for _, id := range ids {
		escaped = append(escaped, escapeRedisTag(id))
	}
	if len(escaped) == 1 {
		return fmt.Sprintf("@kb_id:{%s}", escaped[0])
	}
	return fmt.Sprintf("@kb_id:{%s}", strings.Join(escaped, "|"))
}

func collectKnowledgeBaseIDs(filter *RetrieveFilter) []string {
	if filter == nil {
		return nil
	}
	seen := map[string]struct{}{}
	out := make([]string, 0, 1+len(filter.KnowledgeBaseIDs))
	add := func(id string) {
		id = strings.TrimSpace(id)
		if id == "" {
			return
		}
		if _, ok := seen[id]; ok {
			return
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	add(filter.KnowledgeBaseID)
	for _, id := range filter.KnowledgeBaseIDs {
		add(id)
	}
	return out
}

func normalizeFormatFacet(v string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	v = strings.TrimPrefix(v, ".")
	switch v {
	case "md", "markdown":
		return "markdown"
	case "htm", "html":
		return "html"
	case "jpg", "jpeg":
		return "image"
	case "png", "webp", "gif", "bmp", "tif", "tiff", "image":
		return "image"
	default:
		return v
	}
}

func escapeRedisTag(v string) string {
	specials := []string{",", ".", "<", ">", "{", "}", "[", "]", `"`, "'", ":", ";", "!", "@", "#", "$", "%", "^", "&", "*", "(", ")", "-", "+", "=", "~"}
	for _, s := range specials {
		v = strings.ReplaceAll(v, s, "\\"+s)
	}
	return v
}
