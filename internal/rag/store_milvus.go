package rag

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	milvusindexer "github.com/cloudwego/eino-ext/components/indexer/milvus2"
	milvusretriever "github.com/cloudwego/eino-ext/components/retriever/milvus2"
	"github.com/cloudwego/eino-ext/components/retriever/milvus2/search_mode"
	"github.com/cloudwego/eino/components/embedding"
	einoretriever "github.com/cloudwego/eino/components/retriever"
	"github.com/cloudwego/eino/schema"
	"github.com/milvus-io/milvus/client/v2/milvusclient"

	"github.com/kelvins-io/eino-repository-rag/internal/config"
	"github.com/kelvins-io/eino-repository-rag/internal/logger"
)

type milvusVectorStore struct {
	cfg       *config.Config
	client    *milvusclient.Client
	indexer   *milvusindexer.Indexer
	retriever *milvusretriever.Retriever
}

func newMilvusLiteVectorStore(ctx context.Context, cfg *config.Config, emb embedding.Embedder) (*milvusVectorStore, error) {
	dim := cfg.Milvus.Dimension
	if dim <= 0 {
		dim = cfg.Embedding.Dimensions
	}
	if dim <= 0 {
		return nil, fmt.Errorf("milvus dimension is required (set milvus.dimension or embedding.dimensions)")
	}

	clientCfg := &milvusclient.ClientConfig{
		Address:  cfg.Milvus.Address,
		Username: cfg.Milvus.Username,
		Password: cfg.Milvus.Password,
	}
	dialCtx, cancel := context.WithTimeout(ctx, cfg.Milvus.ConnectTimeout())
	client, err := milvusclient.New(dialCtx, clientCfg)
	cancel()
	if err != nil {
		return nil, fmt.Errorf("connect milvus lite: %w", err)
	}

	idxMetric := parseIndexerMetric(cfg.Milvus.MetricType)
	retMetric := parseRetrieverMetric(cfg.Milvus.MetricType)

	// NewIndexer / NewRetriever 会 LoadCollection.Await；对象存储损坏时可能一直等，必须带超时。
	initTimeout := cfg.Milvus.InitTimeout()
	initCtx, initCancel := context.WithTimeout(ctx, initTimeout)
	defer initCancel()

	logger.S().Infof("[rag] milvus_lite init start address=%s collection=%s dim=%d init_timeout=%s",
		cfg.Milvus.Address, cfg.Milvus.Collection, dim, initTimeout)

	idx, err := milvusindexer.NewIndexer(initCtx, &milvusindexer.IndexerConfig{
		Client:     client,
		Collection: cfg.Milvus.Collection,
		Embedding:  emb,
		Vector: &milvusindexer.VectorConfig{
			Dimension:    int64(dim),
			MetricType:   idxMetric,
			IndexBuilder: milvusindexer.NewHNSWIndexBuilder().WithM(16).WithEfConstruction(200),
			VectorField:  "vector",
		},
		EnableDynamicSchema: true,
	})
	if err != nil {
		_ = client.Close(ctx)
		if initCtx.Err() != nil {
			return nil, fmt.Errorf("create milvus indexer timed out after %s (check milvus load / minio objects): %w", initTimeout, err)
		}
		return nil, fmt.Errorf("create milvus indexer: %w", err)
	}

	ret, err := milvusretriever.NewRetriever(initCtx, &milvusretriever.RetrieverConfig{
		Client:       client,
		Collection:   cfg.Milvus.Collection,
		TopK:         cfg.RAG.TopK,
		VectorField:  "vector",
		OutputFields: []string{"id", "content", "metadata"},
		SearchMode:   search_mode.NewApproximate(retMetric),
		Embedding:    emb,
	})
	if err != nil {
		_ = client.Close(ctx)
		if initCtx.Err() != nil {
			return nil, fmt.Errorf("create milvus retriever timed out after %s (check milvus load / minio objects): %w", initTimeout, err)
		}
		return nil, fmt.Errorf("create milvus retriever: %w", err)
	}

	logger.S().Infof("[rag] milvus_lite vector store ready address=%s collection=%s dim=%d metric=%s connect_timeout=%s init_timeout=%s",
		cfg.Milvus.Address, cfg.Milvus.Collection, dim, cfg.Milvus.MetricType, cfg.Milvus.ConnectTimeout(), initTimeout)

	return &milvusVectorStore{
		cfg:       cfg,
		client:    client,
		indexer:   idx,
		retriever: ret,
	}, nil
}

func (s *milvusVectorStore) Store(ctx context.Context, docs []*schema.Document) error {
	if _, err := s.indexer.Store(ctx, docs); err != nil {
		return fmt.Errorf("milvus store vectors: %w", err)
	}
	return nil
}

// DeleteByDocID 按 metadata.doc_id 表达式删除该文档全部向量
func (s *milvusVectorStore) DeleteByDocID(ctx context.Context, docID string) error {
	docID = strings.TrimSpace(docID)
	if docID == "" {
		return fmt.Errorf("doc_id is required")
	}
	expr := fmt.Sprintf(`metadata["doc_id"] == %q`, docID)
	_, err := s.client.Delete(ctx, milvusclient.NewDeleteOption(s.cfg.Milvus.Collection).WithExpr(expr))
	if err != nil {
		return fmt.Errorf("milvus delete vectors doc_id=%s: %w", docID, err)
	}
	return nil
}

// ListChunks 用标量查询读出该文档全部分块，不走向量检索。
func (s *milvusVectorStore) ListChunks(ctx context.Context, docID string) ([]IndexedChunk, error) {
	docID = strings.TrimSpace(docID)
	if docID == "" {
		return nil, fmt.Errorf("doc_id is required")
	}
	expr := fmt.Sprintf(`metadata["doc_id"] == %q`, docID)
	result, err := s.client.Query(ctx, milvusclient.NewQueryOption(s.cfg.Milvus.Collection).
		WithFilter(expr).
		WithOutputFields("content", "metadata").
		WithLimit(maxListedChunks))
	if err != nil {
		return nil, fmt.Errorf("milvus list chunks doc_id=%s: %w", docID, err)
	}
	n := result.Len()
	if n == 0 && len(result.Fields) > 0 {
		n = result.Fields[0].Len()
	}
	contentCol := result.GetColumn("content")
	metaCol := result.GetColumn("metadata")
	out := make([]IndexedChunk, 0, n)
	for i := 0; i < n; i++ {
		content := columnString(contentCol, i)
		meta := map[string]any{}
		if raw := columnBytes(metaCol, i); len(raw) > 0 {
			_ = json.Unmarshal(raw, &meta)
		}
		if isTitleRepr(meta) {
			continue
		}
		if body := metaString(meta, "body"); body != "" && content == "" {
			content = body
		}
		out = append(out, IndexedChunk{
			ChunkIndex: metaInt(meta, "chunk_index"),
			Content:    content,
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].ChunkIndex < out[j].ChunkIndex
	})
	return out, nil
}

func columnString(col interface {
	Get(int) (any, error)
	GetAsString(int) (string, error)
}, i int) string {
	if col == nil {
		return ""
	}
	if s, err := col.GetAsString(i); err == nil {
		return s
	}
	v, err := col.Get(i)
	if err != nil || v == nil {
		return ""
	}
	switch t := v.(type) {
	case string:
		return t
	case []byte:
		return string(t)
	default:
		return fmt.Sprint(t)
	}
}

func columnBytes(col interface{ Get(int) (any, error) }, i int) []byte {
	if col == nil {
		return nil
	}
	v, err := col.Get(i)
	if err != nil || v == nil {
		return nil
	}
	switch t := v.(type) {
	case []byte:
		return t
	case string:
		return []byte(t)
	default:
		return nil
	}
}

func (s *milvusVectorStore) Retrieve(ctx context.Context, query string, filter *RetrieveFilter, topK int) ([]*schema.Document, error) {
	if topK <= 0 {
		topK = s.cfg.RAG.TopK
	}
	expr := buildMilvusFilter(filter)
	opts := []einoretriever.Option{einoretriever.WithTopK(topK)}
	if expr != "" {
		opts = append(opts, milvusretriever.WithFilter(expr))
	}
	docs, err := s.retriever.Retrieve(ctx, query, opts...)
	if err != nil {
		return nil, fmt.Errorf("milvus retrieve: %w", err)
	}
	for _, d := range docs {
		if d.MetaData == nil {
			d.MetaData = map[string]any{}
		}
		d.MetaData["channel"] = "dense"
	}
	return docs, nil
}

func buildMilvusFilter(filter *RetrieveFilter) string {
	if filter == nil {
		return ""
	}
	var parts []string
	if filter.TenantID != "" {
		parts = append(parts, fmt.Sprintf(`metadata["tenant_id"] == %q`, filter.TenantID))
	}
	if filter.UserID != "" {
		parts = append(parts, fmt.Sprintf(`metadata["user_id"] == %q`, filter.UserID))
	}
	if kbFilter := milvusKBFilter(filter); kbFilter != "" {
		parts = append(parts, kbFilter)
	}
	if len(filter.DirectoryIDs) == 1 {
		parts = append(parts, fmt.Sprintf(`metadata["directory_id"] == %q`, filter.DirectoryIDs[0]))
	} else if len(filter.DirectoryIDs) > 1 {
		ors := make([]string, 0, len(filter.DirectoryIDs))
		for _, id := range filter.DirectoryIDs {
			ors = append(ors, fmt.Sprintf(`metadata["directory_id"] == %q`, id))
		}
		parts = append(parts, "("+strings.Join(ors, " or ")+")")
	}
	formats := make([]string, 0, len(filter.Formats))
	for _, f := range filter.Formats {
		f = normalizeFormatFacet(f)
		if f != "" {
			formats = append(formats, f)
		}
	}
	if len(formats) == 1 {
		parts = append(parts, fmt.Sprintf(`metadata["format"] == %q`, formats[0]))
	} else if len(formats) > 1 {
		ors := make([]string, 0, len(formats))
		for _, f := range formats {
			ors = append(ors, fmt.Sprintf(`metadata["format"] == %q`, f))
		}
		parts = append(parts, "("+strings.Join(ors, " or ")+")")
	}
	if r := strings.TrimSpace(filter.Repr); r != "" {
		parts = append(parts, fmt.Sprintf(`metadata["repr"] == %q`, r))
	}
	if x := strings.TrimSpace(filter.ExcludeRepr); x != "" {
		parts = append(parts, fmt.Sprintf(`metadata["repr"] != %q`, x))
	}
	return strings.Join(parts, " and ")
}

func milvusKBFilter(filter *RetrieveFilter) string {
	ids := collectKnowledgeBaseIDs(filter)
	if len(ids) == 0 {
		return ""
	}
	if len(ids) == 1 {
		return fmt.Sprintf(`metadata["kb_id"] == %q`, ids[0])
	}
	ors := make([]string, 0, len(ids))
	for _, id := range ids {
		ors = append(ors, fmt.Sprintf(`metadata["kb_id"] == %q`, id))
	}
	return "(" + strings.Join(ors, " or ") + ")"
}

func (s *milvusVectorStore) Close(ctx context.Context) error {
	if s.client == nil {
		return nil
	}
	return s.client.Close(ctx)
}

func parseIndexerMetric(v string) milvusindexer.MetricType {
	switch strings.ToUpper(strings.TrimSpace(v)) {
	case "L2":
		return milvusindexer.L2
	case "IP":
		return milvusindexer.IP
	default:
		return milvusindexer.COSINE
	}
}

func parseRetrieverMetric(v string) milvusretriever.MetricType {
	switch strings.ToUpper(strings.TrimSpace(v)) {
	case "L2":
		return milvusretriever.L2
	case "IP":
		return milvusretriever.IP
	default:
		return milvusretriever.COSINE
	}
}
