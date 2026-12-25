package rag

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/cloudwego/eino-ext/components/document/transformer/splitter/recursive"
	openaiemb "github.com/cloudwego/eino-ext/components/embedding/openai"
	openaichat "github.com/cloudwego/eino-ext/components/model/openai"
	"github.com/cloudwego/eino/components/document"
	"github.com/cloudwego/eino/components/embedding"
	einomodel "github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"github.com/kelvins-io/eino-repository-rag/internal/config"
	"github.com/kelvins-io/eino-repository-rag/internal/logger"
	"github.com/kelvins-io/eino-repository-rag/internal/memory"
	dbmodel "github.com/kelvins-io/eino-repository-rag/internal/model"
	"github.com/kelvins-io/eino-repository-rag/internal/ocr"
	"github.com/kelvins-io/eino-repository-rag/internal/rag/parser"
	"github.com/kelvins-io/eino-repository-rag/internal/repository"
	"github.com/kelvins-io/eino-repository-rag/internal/storage"
)

// Pipeline 基于 Eino 的企业知识库 RAG 流水线
type Pipeline struct {
	cfg        *config.Config
	embedder   embedding.Embedder
	chat       einomodel.BaseChatModel
	toolChat   einomodel.ToolCallingChatModel // Agent 用；OpenAI 兼容 ChatModel 实现此接口
	allow      chatAllowlist                  // 请求级 model 白名单；空模型仍用 chat
	chats      chatPool
	splitter   document.Transformer
	store      VectorStore
	blobs      storage.Store
	bm25       *redisBM25
	reranker   Reranker
	expander   QueryExpander
	decomposer QueryDecomposer
	router     QueryRouter
	hyde       HyDEGenerator
	docRepo    *repository.DocumentRepo
	mem        *memory.Manager
	retrieval  retrievalHitWriter
	indexQueue *IndexQueue
	remote     RemoteMaterializer
}

func NewPipeline(
	ctx context.Context,
	cfg *config.Config,
	rdb *redis.Client,
	docRepo *repository.DocumentRepo,
	mem *memory.Manager,
) (*Pipeline, error) {
	dim := cfg.Embedding.Dimensions
	embTimeout := time.Duration(cfg.Embedding.TimeoutSeconds) * time.Second
	if embTimeout <= 0 {
		embTimeout = 120 * time.Second
	}
	embCfg := &openaiemb.EmbeddingConfig{
		APIKey:  cfg.Embedding.APIKey,
		Model:   cfg.Embedding.Model,
		Timeout: embTimeout,
	}
	if cfg.Embedding.BaseURL != "" {
		embCfg.BaseURL = cfg.Embedding.BaseURL
	}
	if dim > 0 {
		embCfg.Dimensions = &dim
	}
	rawEmb, err := openaiemb.NewEmbedder(ctx, embCfg)
	if err != nil {
		return nil, fmt.Errorf("create embedder: %w", err)
	}
	emb := newResilientEmbedder(rawEmb, cfg.Embedding)

	chatTimeout := time.Duration(cfg.Chat.TimeoutSeconds) * time.Second
	if chatTimeout <= 0 {
		chatTimeout = 120 * time.Second
	}
	maxTokens := cfg.Chat.MaxTokens
	temperature := cfg.Chat.Temperature
	chat, err := openaichat.NewChatModel(ctx, &openaichat.ChatModelConfig{
		APIKey:      cfg.Chat.APIKey,
		Model:       cfg.Chat.Model,
		BaseURL:     cfg.Chat.BaseURL,
		MaxTokens:   &maxTokens,
		Temperature: &temperature,
		Timeout:     chatTimeout,
	})
	if err != nil {
		return nil, fmt.Errorf("create openai chat model: %w", err)
	}

	splitter, err := recursive.NewSplitter(ctx, &recursive.Config{
		ChunkSize:   cfg.RAG.ChunkSize,
		OverlapSize: cfg.RAG.OverlapSize,
	})
	if err != nil {
		return nil, fmt.Errorf("create splitter: %w", err)
	}

	store, err := newVectorStore(ctx, cfg, rdb, emb)
	if err != nil {
		return nil, fmt.Errorf("init vector store: %w", err)
	}

	blobs, err := storage.New(cfg.RAG)
	if err != nil {
		return nil, fmt.Errorf("init document storage: %w", err)
	}

	var bm25 *redisBM25
	if cfg.RAG.HybridEnabled {
		bm25, err = newRedisBM25(ctx, cfg, rdb)
		if err != nil {
			return nil, fmt.Errorf("init bm25 index: %w", err)
		}
	}

	var reranker Reranker
	if cfg.Rerank.Enabled {
		reranker = newHTTPReranker(cfg.Rerank)
	}

	var expander QueryExpander
	if cfg.RAG.QueryExpandEnabled {
		expander = newLLMQueryExpander(chat, cfg.RAG.QueryExpandTimeoutSeconds)
	}
	var decomposer QueryDecomposer
	if cfg.RAG.QueryDecomposeEnabled {
		decomposer = newLLMQueryDecomposer(chat, cfg.RAG.QueryDecomposeTimeoutSeconds)
	}
	var router QueryRouter
	if cfg.RAG.QueryRoutingEnabled {
		router = newLLMQueryRouter(chat, cfg.RAG.QueryRoutingTimeoutSeconds)
	}
	var hyde HyDEGenerator
	if cfg.RAG.HyDEEnabled {
		hyde = newLLMHyDE(chat, cfg.RAG.HyDETimeoutSeconds)
	}

	logger.S().Infof("[rag] vector_index.provider=%s doc_storage=%s hybrid=%v rerank=%v query_expand=%v(n=%d) decompose=%v(n=%d) routing=%v hyde=%v mmr=%v neighbor=%v(window=%d) multi_vector=%v recency=%v structure_split=%v citation_validate=%v agent=%v ocr=%v model=%s chat_timeout=%s embed_timeout=%s rerank_timeout=%ds ocr_timeout=%ds expand_timeout=%ds summary_timeout=%ds embed_batch=%d embed_retries=%d embed_concurrency=%d",
		cfg.VectorIndex.Provider, blobs.Provider(), cfg.RAG.HybridEnabled, cfg.Rerank.Enabled,
		cfg.RAG.QueryExpandEnabled, cfg.RAG.QueryExpandN,
		cfg.RAG.QueryDecomposeEnabled, cfg.RAG.QueryDecomposeN, cfg.RAG.QueryRoutingEnabled,
		cfg.RAG.HyDEEnabled, cfg.RAG.MMREnabled, cfg.RAG.NeighborExpandEnabled, cfg.RAG.NeighborWindow,
		cfg.RAG.MultiVectorEnabled, cfg.RAG.RecencyBoostEnabled,
		cfg.RAG.StructureSplitEnabled, cfg.RAG.CitationValidateEnabled, cfg.Agent.Enabled,
		cfg.RAG.OCR.Enabled, cfg.RAG.OCR.Model,
		chatTimeout, embTimeout, cfg.Rerank.TimeoutSeconds, cfg.RAG.OCR.TimeoutSeconds,
		cfg.RAG.QueryExpandTimeoutSeconds, cfg.Memory.SummaryTimeoutSeconds,
		cfg.Embedding.BatchSize, cfg.Embedding.MaxRetries, cfg.Embedding.MaxConcurrency)

	if cfg.Memory.SummaryEnabled {
		sumTimeout := time.Duration(cfg.Memory.SummaryTimeoutSeconds) * time.Second
		if sumTimeout <= 0 {
			sumTimeout = 30 * time.Second
		}
		mem.SetSummarizer(&llmSummarizer{chat: chat, timeout: sumTimeout})
	}

	p := &Pipeline{
		cfg:        cfg,
		embedder:   emb,
		chat:       chat,
		toolChat:   chat, // openai.ChatModel 实现 ToolCallingChatModel
		splitter:   splitter,
		store:      store,
		blobs:      blobs,
		bm25:       bm25,
		reranker:   reranker,
		expander:   expander,
		decomposer: decomposer,
		router:     router,
		hyde:       hyde,
		docRepo:    docRepo,
		mem:        mem,
	}
	p.indexQueue = NewIndexQueue(cfg, rdb, p, docRepo)
	return p, nil
}

// NewPipelineWithBlobStore 仅用于单元测试：注入文档存储后端。
func NewPipelineWithBlobStore(blobs storage.Store) *Pipeline {
	return &Pipeline{blobs: blobs}
}

// ListDocumentChunks 返回文档已索引的全部分块，按标号升序。
func (p *Pipeline) ListDocumentChunks(ctx context.Context, docID uint) ([]IndexedChunk, error) {
	if p == nil || p.store == nil || docID == 0 {
		return []IndexedChunk{}, nil
	}
	list, err := p.store.ListChunks(ctx, strconv.FormatUint(uint64(docID), 10))
	if err != nil {
		return nil, err
	}
	if list == nil {
		return []IndexedChunk{}, nil
	}
	return list, nil
}

// IndexDocument 对已落库文档进行切分、向量化并写入向量索引；成功后删除上传文件（本地或 OSS）。
func (p *Pipeline) IndexDocument(ctx context.Context, docID uint) error {
	doc, err := p.docRepo.GetByID(docID)
	if err != nil {
		return err
	}
	doc, err = p.ensureLocalDocument(ctx, doc)
	if err != nil {
		if isPermanentErr(err) {
			p.failDocument(ctx, docID, err.Error())
		}
		return err
	}

	if err := p.docRepo.BeginIndexBuild(doc); err != nil {
		logger.S().Errorf("[rag] begin index build doc_id=%d err=%v", docID, err)
	}
	_ = p.docRepo.UpdateStatus(docID, dbmodel.DocumentStatusIndexing, 0, "")

	localPath, cleanup, err := p.materializeUpload(ctx, doc.FilePath)
	if err != nil {
		p.failDocument(ctx, docID, err.Error())
		return fmt.Errorf("materialize upload: %w", err)
	}
	defer cleanup()

	parsed, err := parser.ExtractFile(localPath, doc.ContentType,
		parser.WithContext(ctx),
		parser.WithOCR(ocrFromConfig(p.cfg.RAG.OCR)),
	)
	if err != nil {
		p.failDocument(ctx, docID, err.Error())
		return fmt.Errorf("parse file: %w", err)
	}
	if strings.TrimSpace(parsed.Text) == "" {
		errMsg := "parsed text is empty"
		p.failDocument(ctx, docID, errMsg)
		return fmt.Errorf("parse file: %s", errMsg)
	}

	chunks, err := splitDocument(ctx, p.splitter, parsed.Text, parsed.Format, p.cfg.RAG.ChunkSize, p.cfg.RAG.StructureSplitEnabled)
	if err != nil {
		p.failDocument(ctx, docID, err.Error())
		return fmt.Errorf("split document: %w", err)
	}
	if len(chunks) == 0 {
		errMsg := "split produced no chunks"
		p.failDocument(ctx, docID, errMsg)
		return fmt.Errorf("split document: %s", errMsg)
	}

	indexedAt := strconv.FormatInt(time.Now().Unix(), 10)
	updatedAt := indexedAt
	if !doc.UpdatedAt.IsZero() {
		updatedAt = strconv.FormatInt(doc.UpdatedAt.Unix(), 10)
	}
	storeDocs := make([]*schema.Document, 0, len(chunks)*2)
	for i, chunk := range chunks {
		chunk.ID = fmt.Sprintf("%d-%d-%s", doc.ID, i, uuid.NewString()[:8])
		if chunk.MetaData == nil {
			chunk.MetaData = map[string]any{}
		}
		chunk.MetaData["doc_id"] = strconv.FormatUint(uint64(doc.ID), 10)
		chunk.MetaData["tenant_id"] = uintToMeta(doc.TenantID)
		chunk.MetaData["user_id"] = doc.UserID
		chunk.MetaData["kb_id"] = uintToMeta(doc.KnowledgeBaseID)
		chunk.MetaData["directory_id"] = ptrUintToMeta(doc.DirectoryID)
		chunk.MetaData["title"] = doc.Title
		chunk.MetaData["format"] = parsed.Format
		chunk.MetaData["repr"] = reprContent
		chunk.MetaData["updated_at"] = updatedAt
		chunk.MetaData["indexed_at"] = indexedAt
		if src := strings.TrimSpace(doc.Source); src != "" {
			chunk.MetaData["source"] = src
		}
		chunk.MetaData["chunk_index"] = i
		if page := metaInt(chunk.MetaData, "page"); page <= 0 {
			if page = inferPageFromContent(chunk.Content); page > 0 {
				chunk.MetaData["page"] = page
			}
		}
		storeDocs = append(storeDocs, chunk)
		if p.cfg.RAG.MultiVectorEnabled {
			if titleDoc := buildTitleCompanion(chunk); titleDoc != nil {
				storeDocs = append(storeDocs, titleDoc)
			}
		}
	}

	// 写入前先清掉旧向量，避免 reindex 残留污染检索。租约已失效则停手，留给持有者或过期回灌。
	if err := p.guardIndexLease(ctx, docID); err != nil {
		return err
	}
	docIDStr := strconv.FormatUint(uint64(doc.ID), 10)
	if err := p.store.DeleteByDocID(ctx, docIDStr); err != nil {
		p.failDocument(ctx, docID, err.Error())
		return fmt.Errorf("delete old vectors: %w", err)
	}
	if p.bm25 != nil {
		if err := p.bm25.DeleteByDocID(ctx, docIDStr); err != nil {
			p.failDocument(ctx, docID, err.Error())
			return fmt.Errorf("delete old bm25: %w", err)
		}
	}

	if err := p.guardIndexLease(ctx, docID); err != nil {
		return err
	}
	logger.S().Infof("[rag] indexing document id=%d format=%s chunks=%d store_docs=%d multi_vector=%v",
		docID, parsed.Format, len(chunks), len(storeDocs), p.cfg.RAG.MultiVectorEnabled)
	if err := p.store.Store(ctx, storeDocs); err != nil {
		p.failDocument(ctx, docID, err.Error())
		return err
	}
	if p.bm25 != nil {
		// BM25 只索引正文，避免标题伴生向量重复占分
		if err := p.bm25.Upsert(ctx, chunks); err != nil {
			p.failDocument(ctx, docID, err.Error())
			return fmt.Errorf("bm25 upsert: %w", err)
		}
	}

	if err := p.docRepo.UpdateStatus(docID, dbmodel.DocumentStatusReady, len(chunks), ""); err != nil {
		return err
	}
	if err := p.removeIndexedUpload(doc.FilePath); err != nil {
		logger.S().Warnf("[rag] indexed document id=%d but failed to remove upload %s: %v", docID, doc.FilePath, err)
	} else if err := p.docRepo.ClearFilePath(docID); err != nil {
		logger.S().Warnf("[rag] indexed document id=%d but failed to clear file_path: %v", docID, err)
	}
	logger.S().Infof("[rag] indexed document id=%d format=%s chunks=%d provider=%s",
		docID, parsed.Format, len(chunks), p.cfg.VectorIndex.Provider)
	return nil
}

// guardIndexLease 在删旧向量和写入前核对租约。对不上按取消处理，不把文档标成失败。
func (p *Pipeline) guardIndexLease(ctx context.Context, docID uint) error {
	if err := ensureIndexLease(ctx); err != nil {
		if !errors.Is(err, errLeaseLost) && !errors.Is(err, context.Canceled) {
			p.failDocument(ctx, docID, err.Error())
		}
		return err
	}
	return nil
}

// failDocument 将文档标为失败。关停取消（Canceled）时跳过，避免把可回灌的在途任务写成 Failed。
func (p *Pipeline) failDocument(ctx context.Context, docID uint, errMsg string) {
	if errors.Is(ctx.Err(), context.Canceled) {
		return
	}
	_ = p.docRepo.UpdateStatus(docID, dbmodel.DocumentStatusFailed, 0, errMsg)
}

// DeleteDocument 级联删除：向量索引 → 上传文件（本地/OSS）→ 数据库记录
func (p *Pipeline) DeleteDocument(ctx context.Context, docID uint) error {
	doc, err := p.docRepo.GetByID(docID)
	if err != nil {
		return err
	}
	if doc.Status == dbmodel.DocumentStatusIndexing {
		return fmt.Errorf("文档正在索引中，请稍后再删除")
	}

	docIDStr := strconv.FormatUint(uint64(doc.ID), 10)
	if err := p.store.DeleteByDocID(ctx, docIDStr); err != nil {
		return fmt.Errorf("delete vectors: %w", err)
	}
	if p.bm25 != nil {
		if err := p.bm25.DeleteByDocID(ctx, docIDStr); err != nil {
			return fmt.Errorf("delete bm25: %w", err)
		}
	}

	if path := strings.TrimSpace(doc.FilePath); path != "" {
		if err := p.DeleteUpload(ctx, path); err != nil {
			return fmt.Errorf("delete upload %s: %w", path, err)
		}
	}

	if err := p.docRepo.Delete(docID); err != nil {
		return fmt.Errorf("delete document record: %w", err)
	}
	logger.S().Infof("[rag] deleted document id=%d (vectors+file+db)", docID)
	return nil
}

// IndexDocumentAsync 将文档加入 Redis 索引队列（异步构建）
func (p *Pipeline) IndexDocumentAsync(docID uint) {
	if p.indexQueue == nil {
		logger.S().Warnf("[rag] index queue not ready, skip doc_id=%d", docID)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := p.indexQueue.Enqueue(ctx, docID); err != nil {
		logger.S().Errorf("[rag] index enqueue failed doc_id=%d err=%v", docID, err)
	}
}

// StartIndexQueue 启动索引队列 worker（含崩溃回灌）
func (p *Pipeline) StartIndexQueue(ctx context.Context) error {
	if p.indexQueue == nil {
		return nil
	}
	return p.indexQueue.Start(ctx)
}

// StopIndexQueue 停止索引队列 worker
func (p *Pipeline) StopIndexQueue() {
	if p.indexQueue != nil {
		p.indexQueue.Stop()
	}
}

// QueryRequest RAG 问答请求
type QueryRequest struct {
	UserID          string `json:"user_id"`
	TenantID        uint   `json:"-"` // 由 handler 从 JWT 注入
	SessionID       string `json:"session_id"`
	Query           string `json:"query"`
	KnowledgeBaseID uint   `json:"knowledge_base_id"`
	// KnowledgeBaseIDs 跨 KB 融合；与 knowledge_base_id 合并去重后各路召回再 RRF
	KnowledgeBaseIDs []uint `json:"knowledge_base_ids,omitempty"`
	DirectoryID      *uint  `json:"directory_id"`
	// Formats 可选文档格式 facet（pdf/docx/md/…）；空表示不过滤
	Formats []string `json:"formats,omitempty"`
	// Model 本次问答使用的对话模型。空则使用配置中的 chat.model。
	// 非空时必须来自硅基流动免费（含限时免费）且支持标准 RAG 与 Agent 的模型列表。
	Model string `json:"model,omitempty"`
	// Filter 由 service 层组装（含目录子孙展开），handler 可不传
	Filter *RetrieveFilter `json:"-"`
}

// QueryResponse RAG 问答响应
type QueryResponse struct {
	Answer          string           `json:"answer"`
	SessionID       string           `json:"session_id"`
	KnowledgeBaseID uint             `json:"knowledge_base_id,omitempty"`
	DirectoryID     *uint            `json:"directory_id,omitempty"`
	Sources         []SourceDocument `json:"sources"`
}

type SourceDocument struct {
	ID         string  `json:"id"`
	DocID      string  `json:"doc_id,omitempty"`
	ChunkIndex int     `json:"chunk_index"`
	Page       int     `json:"page,omitempty"` // PDF/PPTX 页码；0 表示未知
	Title      string  `json:"title,omitempty"`
	Section    string  `json:"section,omitempty"` // 结构切分得到的章节/页/工作表名
	Format     string  `json:"format,omitempty"`
	Source     string  `json:"source,omitempty"` // 文档来源链接（导入时可选填写）
	Content    string  `json:"content"`
	Score      float64 `json:"score,omitempty"`
}

// StreamEventType SSE 事件类型
const (
	StreamEventMeta       = "meta"
	StreamEventDelta      = "delta"
	StreamEventDone       = "done"
	StreamEventError      = "error"
	StreamEventStep       = "step"
	StreamEventToolStart  = "tool_start"
	StreamEventToolResult = "tool_result"
)

// StreamEvent chat/query / chat/agent 流式事件
type StreamEvent struct {
	Type            string           `json:"type"`
	Content         string           `json:"content,omitempty"`
	Answer          string           `json:"answer,omitempty"`
	SessionID       string           `json:"session_id,omitempty"`
	KnowledgeBaseID uint             `json:"knowledge_base_id,omitempty"`
	DirectoryID     *uint            `json:"directory_id,omitempty"`
	Sources         []SourceDocument `json:"sources,omitempty"`
	MessageID       uint             `json:"message_id,omitempty"`
	UserMessageID   uint             `json:"user_message_id,omitempty"`
	Message         string           `json:"message,omitempty"`
	Step            int              `json:"step,omitempty"`
	Tool            string           `json:"tool,omitempty"`
	ToolQuery       string           `json:"tool_query,omitempty"`
	ToolCount       int              `json:"tool_count,omitempty"`
}

// StreamHandler 流式事件回调；返回 error 时中止生成（如客户端断开）
type StreamHandler func(event StreamEvent) error

// Query 带记忆机制的检索增强生成（聚合完整回答，便于非流式调用）
func (p *Pipeline) Query(ctx context.Context, req QueryRequest) (*QueryResponse, error) {
	var resp *QueryResponse
	err := p.QueryStream(ctx, req, func(evt StreamEvent) error {
		switch evt.Type {
		case StreamEventDone:
			resp = &QueryResponse{
				Answer:          evt.Answer,
				SessionID:       evt.SessionID,
				KnowledgeBaseID: evt.KnowledgeBaseID,
				DirectoryID:     evt.DirectoryID,
				Sources:         evt.Sources,
			}
		case StreamEventError:
			return fmt.Errorf("%s", evt.Message)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if resp == nil {
		return nil, fmt.Errorf("empty stream response")
	}
	return resp, nil
}

// QueryStream 流式问答：先推送 meta（session/sources），再推送 delta，最后 done
func (p *Pipeline) QueryStream(ctx context.Context, req QueryRequest, onEvent StreamHandler) error {
	if onEvent == nil {
		return fmt.Errorf("stream handler is required")
	}
	if req.SessionID == "" {
		req.SessionID = uuid.NewString()
	}
	if req.UserID == "" {
		req.UserID = "anonymous"
	}
	// 强制租户过滤；共享知识库检索按 tenant_id，不按上传者 user_id 收窄
	tenantMeta := uintToMeta(req.TenantID)
	if req.Filter == nil {
		req.Filter = &RetrieveFilter{TenantID: tenantMeta}
	} else if req.Filter.TenantID == "" {
		req.Filter.TenantID = tenantMeta
	}

	binding, err := p.chatBinding(ctx, req.Model)
	if err != nil {
		return err
	}
	p.logAnswerModel(req.Model)

	docs, err := p.retrieve(ctx, req.Query, req.Filter, binding.base)
	if err != nil {
		return err
	}

	history, err := p.mem.BuildContextForPrompt(ctx, req.SessionID, memory.MemoryScope{
		TenantID:        req.TenantID,
		UserID:          req.UserID,
		KnowledgeBaseID: req.KnowledgeBaseID,
	})
	if err != nil {
		return fmt.Errorf("load memory: %w", err)
	}

	sources := make([]SourceDocument, 0, len(docs))
	for _, d := range docs {
		sources = append(sources, buildSourceDocument(d))
	}
	p.attachDocumentSources(sources)

	if err := onEvent(StreamEvent{
		Type:            StreamEventMeta,
		SessionID:       req.SessionID,
		KnowledgeBaseID: req.KnowledgeBaseID,
		DirectoryID:     req.DirectoryID,
		Sources:         sources,
	}); err != nil {
		return err
	}

	answer, err := p.generateStream(ctx, binding.base, req.Query, docs, history, func(delta string) error {
		return onEvent(StreamEvent{Type: StreamEventDelta, Content: delta})
	})
	if err != nil {
		return err
	}

	finalSources := sources
	check := validateCitations(answer, len(sources))
	if p.cfg.RAG.CitationValidateEnabled && check.Changed {
		logger.S().Infof("[rag] citation validate removed=%v kept=%v", check.Removed, check.ValidCited)
		answer = check.Answer
		if p.cfg.RAG.CitationFilterSources {
			finalSources = filterSourcesByCited(sources, check.ValidCited)
		}
	}

	userMsg, err := p.mem.Append(ctx, req.TenantID, req.UserID, req.SessionID, dbmodel.RoleUser, req.Query, req.KnowledgeBaseID, req.DirectoryID)
	if err != nil {
		logger.S().Errorf("[rag] append user memory failed: %v", err)
	}
	assistantMsg, err := p.mem.Append(ctx, req.TenantID, req.UserID, req.SessionID, dbmodel.RoleAssistant, answer, req.KnowledgeBaseID, req.DirectoryID)
	if err != nil {
		logger.S().Errorf("[rag] append assistant memory failed: %v", err)
	}
	p.persistRetrievalHits(req, userMsg, assistantMsg, LinearRetrievalHits(sources, check.ValidCited))

	return onEvent(StreamEvent{
		Type:            StreamEventDone,
		Answer:          answer,
		SessionID:       req.SessionID,
		KnowledgeBaseID: req.KnowledgeBaseID,
		DirectoryID:     req.DirectoryID,
		Sources:         finalSources,
		MessageID:       messageRowID(assistantMsg),
		UserMessageID:   messageRowID(userMsg),
	})
}

func messageRowID(msg *dbmodel.Message) uint {
	if msg == nil {
		return 0
	}
	return msg.ID
}

// Retrieve 仅检索不生成（供评测 / 调试）；走完整 expand → hybrid → rerank 路径。
func (p *Pipeline) Retrieve(ctx context.Context, query string, filter *RetrieveFilter) ([]*schema.Document, error) {
	return p.retrieve(ctx, query, filter, retrieveLLMFromCtx(ctx))
}

// retrieve 可选 Routing → Expand/Decompose/HyDE 多路 →（跨 KB）Dense(+标题向量/BM25/RRF) → 跨路 RRF → 时效 → MMR → Rerank → TopK → 邻域。
// llm 非空且不是默认对话模型时，路由 / 改写 / 分解 / HyDE 改用该模型。
func (p *Pipeline) retrieve(ctx context.Context, query string, filter *RetrieveFilter, llm einomodel.BaseChatModel) ([]*schema.Document, error) {
	router, expander, decomposer, hyde := p.retrievalLLMs(llm)
	topK := p.cfg.RAG.TopK
	if topK <= 0 {
		topK = 5
	}
	plan := defaultRetrievePlan(
		p.cfg.RAG.QueryExpandEnabled,
		p.cfg.RAG.QueryDecomposeEnabled,
		p.cfg.RAG.HyDEEnabled,
		p.cfg.RAG.HybridEnabled,
	)
	if p.cfg.RAG.QueryRoutingEnabled {
		if router != nil {
			routed, rerr := router.Route(ctx, query, plan)
			if rerr != nil {
				logger.S().Warnf("[rag] query routing failed, use heuristic: %v", rerr)
				plan = planFromIntent(heuristicIntent(query), plan)
			} else {
				plan = routed
			}
		} else {
			plan = planFromIntent(heuristicIntent(query), plan)
		}
		logger.S().Infof("[rag] query routing intent=%s expand=%v decompose=%v hyde=%v hybrid=%v",
			plan.Intent, plan.UseExpand, plan.UseDecompose, plan.UseHyDE, plan.UseHybrid)
	}

	needPool := plan.UseHybrid || p.cfg.Rerank.Enabled || plan.UseExpand || plan.UseDecompose ||
		plan.UseHyDE || p.cfg.RAG.MMREnabled || p.cfg.RAG.MultiVectorEnabled ||
		len(collectKnowledgeBaseIDs(filter)) > 1
	poolK := topK
	if needPool {
		poolK = candidateK(topK, p.cfg.RAG.CandidateK)
	}

	queries := []string{strings.TrimSpace(query)}
	if plan.UseExpand && expander != nil {
		n := p.cfg.RAG.QueryExpandN
		if n <= 0 {
			n = 2
		}
		variants, err := expander.Expand(ctx, query, n)
		if err != nil {
			logger.S().Warnf("[rag] query expand failed, fallback single query: %v", err)
		} else if len(variants) > 0 {
			queries = buildExpandQueries(query, variants)
			logger.S().Infof("[rag] query expand original=%q variants=%v", query, variants)
		}
	}
	if plan.UseDecompose && decomposer != nil {
		n := p.cfg.RAG.QueryDecomposeN
		if n <= 0 {
			n = 3
		}
		subs, derr := decomposer.Decompose(ctx, query, n)
		if derr != nil {
			logger.S().Warnf("[rag] query decompose failed, skip: %v", derr)
		} else if len(subs) > 0 {
			queries = dedupeQueries("", append(queries, subs...))
			logger.S().Infof("[rag] query decompose subquestions=%v", subs)
		}
	}
	if plan.UseHyDE && hyde != nil {
		hypo, herr := hyde.Generate(ctx, query)
		if herr != nil {
			logger.S().Warnf("[rag] hyde failed, skip: %v", herr)
		} else if strings.TrimSpace(hypo) != "" {
			queries = dedupeQueries("", append(queries, hypo))
			logger.S().Infof("[rag] hyde appended chars=%d", len(hypo))
		}
	}

	kbTargets := collectKnowledgeBaseIDs(filter)
	kbPathN := len(kbTargets)
	if kbPathN < 1 {
		kbPathN = 1
	}
	lists := make([][]*schema.Document, 0, len(queries)*kbPathN)
	for _, q := range queries {
		if len(kbTargets) <= 1 {
			docs, err := p.retrieveOne(ctx, q, filter, poolK, plan.UseHybrid)
			if err != nil {
				return nil, err
			}
			if len(docs) > 0 {
				lists = append(lists, docs)
			}
			continue
		}
		// 跨 KB：各 kb 独立召回再 RRF
		for _, kb := range kbTargets {
			f := cloneRetrieveFilter(filter)
			f.KnowledgeBaseID = kb
			f.KnowledgeBaseIDs = nil
			docs, err := p.retrieveOne(ctx, q, f, poolK, plan.UseHybrid)
			if err != nil {
				return nil, err
			}
			if len(docs) > 0 {
				lists = append(lists, docs)
			}
		}
	}
	if len(lists) == 0 {
		return nil, nil
	}

	fused := lists[0]
	if len(lists) > 1 {
		fused = fuseRRF(lists, p.cfg.RAG.RRFK)
		logger.S().Infof("[rag] multi-query fuse paths=%d fused=%d kb_targets=%d", len(lists), len(fused), len(kbTargets))
	}

	if p.cfg.RAG.RecencyBoostEnabled && len(fused) > 0 {
		before := len(fused)
		fused = applyRecencyBoost(fused, p.cfg.RAG.RecencyWeight, p.cfg.RAG.RecencyHalfLifeDays, time.Now())
		logger.S().Infof("[rag] recency boost docs=%d weight=%.2f half_life=%.0fd", before, p.cfg.RAG.RecencyWeight, p.cfg.RAG.RecencyHalfLifeDays)
	}

	candidates := truncateDocs(fused, poolK)

	if p.cfg.RAG.MMREnabled && len(candidates) > 0 {
		mmrK := topK
		if p.cfg.Rerank.Enabled && p.reranker != nil {
			mmrK = poolK
		}
		mmrDocs, merr := selectMMR(ctx, p.embedder, query, candidates, mmrK, p.cfg.RAG.MMRLambda)
		if merr != nil {
			logger.S().Warnf("[rag] mmr failed, skip: %v", merr)
		} else if len(mmrDocs) > 0 {
			logger.S().Infof("[rag] mmr candidates=%d -> %d lambda=%.2f", len(candidates), len(mmrDocs), p.cfg.RAG.MMRLambda)
			candidates = mmrDocs
		}
	}

	var result []*schema.Document
	if p.cfg.Rerank.Enabled && p.reranker != nil && len(candidates) > 0 {
		rerankTopN := p.cfg.Rerank.TopN
		if rerankTopN <= 0 {
			rerankTopN = topK
		}
		// 重排始终用原始用户问题，避免改写/HyDE/分解偏移意图
		reranked, rerr := p.reranker.Rerank(ctx, query, candidates, rerankTopN)
		if rerr != nil {
			logger.S().Warnf("[rag] rerank failed, fallback fused top_k: %v", rerr)
			result = truncateDocs(candidates, topK)
		} else {
			logger.S().Infof("[rag] reranked candidates=%d -> %d", len(candidates), len(reranked))
			result = reranked
		}
	} else {
		result = truncateDocs(candidates, topK)
	}

	if p.cfg.RAG.NeighborExpandEnabled && len(result) > 0 {
		before := len(result)
		result = p.expandNeighborContext(ctx, result, p.cfg.RAG.NeighborWindow)
		logger.S().Infof("[rag] neighbor expand docs=%d window=%d", before, p.cfg.RAG.NeighborWindow)
	}
	return result, nil
}

func cloneRetrieveFilter(f *RetrieveFilter) *RetrieveFilter {
	if f == nil {
		return &RetrieveFilter{}
	}
	out := *f
	if f.KnowledgeBaseIDs != nil {
		out.KnowledgeBaseIDs = append([]string(nil), f.KnowledgeBaseIDs...)
	}
	if f.DirectoryIDs != nil {
		out.DirectoryIDs = append([]string(nil), f.DirectoryIDs...)
	}
	if f.Formats != nil {
		out.Formats = append([]string(nil), f.Formats...)
	}
	return &out
}

// retrieveOne 单路：稠密（可选标题多向量）→（可选）BM25 + RRF
func (p *Pipeline) retrieveOne(ctx context.Context, query string, filter *RetrieveFilter, poolK int, useHybrid bool) ([]*schema.Document, error) {
	contentFilter := cloneRetrieveFilter(filter)
	if p.cfg.RAG.MultiVectorEnabled {
		contentFilter.ExcludeRepr = reprTitle
		contentFilter.Repr = ""
	}
	dense, err := p.store.Retrieve(ctx, query, contentFilter, poolK)
	if err != nil {
		return nil, err
	}

	lists := make([][]*schema.Document, 0, 3)
	if len(dense) > 0 {
		lists = append(lists, dense)
	}

	if p.cfg.RAG.MultiVectorEnabled {
		titleFilter := cloneRetrieveFilter(filter)
		titleFilter.Repr = reprTitle
		titleFilter.ExcludeRepr = ""
		titleHits, terr := p.store.Retrieve(ctx, query, titleFilter, poolK)
		if terr != nil {
			logger.S().Warnf("[rag] title-vector retrieve failed, skip: %v", terr)
		} else if len(titleHits) > 0 {
			normalized := normalizeTitleHits(titleHits)
			lists = append(lists, normalized)
			logger.S().Infof("[rag] multi-vector title hits=%d", len(normalized))
		}
	}

	fused := dense
	if len(lists) > 1 {
		fused = fuseRRF(lists, p.cfg.RAG.RRFK)
	} else if len(lists) == 1 {
		fused = lists[0]
	}

	if useHybrid && p.bm25 != nil {
		sparseFilter := cloneRetrieveFilter(filter)
		sparseFilter.Repr = ""
		sparseFilter.ExcludeRepr = ""
		sparse, serr := p.bm25.Search(ctx, query, sparseFilter, poolK)
		if serr != nil {
			logger.S().Warnf("[rag] bm25 search failed, fallback dense-only: %v", serr)
		} else if len(sparse) > 0 {
			fused = fuseRRF([][]*schema.Document{fused, sparse}, p.cfg.RAG.RRFK)
			logger.S().Infof("[rag] hybrid fuse dense=%d bm25=%d fused=%d", len(dense), len(sparse), len(fused))
		}
	}
	return fused, nil
}

func (p *Pipeline) buildMessages(
	query string,
	docs []*schema.Document,
	history *memory.ContextPack,
) []*schema.Message {
	var ctxBuilder strings.Builder
	if len(docs) == 0 {
		ctxBuilder.WriteString("（未检索到相关知识库片段）")
	} else {
		for i, d := range docs {
			page := metaInt(d.MetaData, "page")
			if page <= 0 {
				page = inferPageFromContent(d.Content)
			}
			loc := fmt.Sprintf("doc_id=%s", metaString(d.MetaData, "doc_id"))
			if page > 0 {
				loc += fmt.Sprintf(" page=%d", page)
			}
			if sec := metaString(d.MetaData, "section"); sec != "" {
				loc += fmt.Sprintf(" section=%s", sec)
			}
			fmt.Fprintf(&ctxBuilder, "[%d] 标题:%s (%s)\n%s\n\n",
				i+1, metaString(d.MetaData, "title"), loc, d.Content)
		}
	}

	messages := []*schema.Message{
		{
			Role: schema.System,
			Content: `你是企业知识库助手。请仅依据提供的「知识库上下文」与「历史对话」回答用户问题。
用户画像与跨会话摘要仅作背景参考，仍以本会话内容与知识库上下文为准；勿编造未出现的信息。
若上下文不足以回答，请明确说明「根据现有知识库无法确定」，不要编造。
回答使用简洁中文。引用时只能使用上下文中已有的片段编号，格式为 [1]、[2]……；禁止引用不存在的编号，禁止编造来源。`,
		},
	}

	if history != nil && history.Profile != "" {
		messages = append(messages, &schema.Message{
			Role:    schema.System,
			Content: "用户画像:\n" + history.Profile,
		})
	}
	if history != nil && history.CrossSessionSummary != "" {
		messages = append(messages, &schema.Message{
			Role:    schema.System,
			Content: "跨会话摘要:\n" + history.CrossSessionSummary,
		})
	}
	if history != nil && history.Summary != "" {
		messages = append(messages, &schema.Message{
			Role:    schema.System,
			Content: "历史对话摘要:\n" + history.Summary,
		})
	}

	var turns []memory.ChatTurn
	if history != nil {
		turns = history.Turns
	}
	for _, turn := range turns {
		role := schema.User
		switch turn.Role {
		case dbmodel.RoleAssistant:
			role = schema.Assistant
		case dbmodel.RoleSystem:
			role = schema.System
		}
		messages = append(messages, &schema.Message{Role: role, Content: turn.Content})
	}

	messages = append(messages, &schema.Message{
		Role:    schema.User,
		Content: fmt.Sprintf("知识库上下文:\n%s\n\n用户问题: %s", ctxBuilder.String(), query),
	})
	return messages
}

func (p *Pipeline) generate(
	ctx context.Context,
	query string,
	docs []*schema.Document,
	history *memory.ContextPack,
) (string, error) {
	resp, err := p.chat.Generate(ctx, p.buildMessages(query, docs, history))
	if err != nil {
		return "", fmt.Errorf("chat generate: %w", err)
	}
	return resp.Content, nil
}

func (p *Pipeline) generateStream(
	ctx context.Context,
	chat einomodel.BaseChatModel,
	query string,
	docs []*schema.Document,
	history *memory.ContextPack,
	onDelta func(string) error,
) (string, error) {
	if chat == nil {
		chat = p.chat
	}
	reader, err := chat.Stream(ctx, p.buildMessages(query, docs, history))
	if err != nil {
		return "", fmt.Errorf("chat stream: %w", err)
	}
	defer reader.Close()

	var full strings.Builder
	for {
		chunk, err := reader.Recv()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return full.String(), fmt.Errorf("chat stream recv: %w", err)
		}
		if chunk == nil || chunk.Content == "" {
			continue
		}
		full.WriteString(chunk.Content)
		if onDelta != nil {
			if err := onDelta(chunk.Content); err != nil {
				return full.String(), err
			}
		}
	}
	return full.String(), nil
}

// SaveUpload 将上传文件持久化：local → {upload_dir}/…；oss → object key {tenant}/{kb}/{nano}_{name}
func (p *Pipeline) SaveUpload(tenantID, knowledgeBaseID uint, fileName string, data []byte) (string, error) {
	if p == nil || p.blobs == nil {
		return "", fmt.Errorf("document storage is not configured")
	}
	safeName := fmt.Sprintf("%d_%s", time.Now().UnixNano(), filepath.Base(fileName))
	key := storage.ObjectKey(tenantID, knowledgeBaseID, safeName)
	return p.blobs.Put(context.Background(), key, data, "")
}

// UploadExists 判断上传源（本地路径或 OSS key）是否仍可读取。
func (p *Pipeline) UploadExists(ctx context.Context, ref string) bool {
	if p == nil || p.blobs == nil {
		return false
	}
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return false
	}
	ok, err := p.blobs.Exists(ctx, ref)
	return err == nil && ok
}

// DeleteUpload 删除上传源文件/对象。
func (p *Pipeline) DeleteUpload(ctx context.Context, ref string) error {
	if p == nil || p.blobs == nil {
		return nil
	}
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil
	}
	return p.blobs.Delete(ctx, ref)
}

func (p *Pipeline) materializeUpload(ctx context.Context, ref string) (string, func(), error) {
	if p == nil || p.blobs == nil {
		return "", func() {}, fmt.Errorf("document storage is not configured")
	}
	return p.blobs.Materialize(ctx, ref)
}

// removeIndexedUpload 索引构建成功后删除上传文件（本地或 OSS）。
func (p *Pipeline) removeIndexedUpload(filePath string) error {
	if p == nil {
		return nil
	}
	return p.DeleteUpload(context.Background(), filePath)
}

// attachDocumentSources 按 doc_id 从文档表回填来源链接；向量元数据缺失时仍可展示。
func (p *Pipeline) attachDocumentSources(sources []SourceDocument) {
	if p == nil || p.docRepo == nil || len(sources) == 0 {
		return
	}
	seen := make(map[uint]struct{}, len(sources))
	ids := make([]uint, 0, len(sources))
	for _, s := range sources {
		if s.Source != "" {
			continue
		}
		id, err := strconv.ParseUint(strings.TrimSpace(s.DocID), 10, 64)
		if err != nil || id == 0 {
			continue
		}
		uid := uint(id)
		if _, ok := seen[uid]; ok {
			continue
		}
		seen[uid] = struct{}{}
		ids = append(ids, uid)
	}
	if len(ids) == 0 {
		return
	}
	docs, err := p.docRepo.GetByIDs(ids)
	if err != nil {
		logger.S().Warnf("[rag] attach document sources: %v", err)
		return
	}
	byID := make(map[string]string, len(docs))
	for i := range docs {
		if src := strings.TrimSpace(docs[i].Source); src != "" {
			byID[strconv.FormatUint(uint64(docs[i].ID), 10)] = src
		}
	}
	if len(byID) == 0 {
		return
	}
	for i := range sources {
		if sources[i].Source != "" {
			continue
		}
		if src := byID[sources[i].DocID]; src != "" {
			sources[i].Source = src
		}
	}
}

func metaString(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	v, ok := m[key]
	if !ok || v == nil {
		return ""
	}
	switch t := v.(type) {
	case string:
		return t
	default:
		return fmt.Sprintf("%v", t)
	}
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "..."
}

func ocrFromConfig(cfg config.OCRConfig) parser.OCR {
	return parser.OCR{
		Enabled:       cfg.Enabled,
		Config:        cfg,
		RenderPDFPage: ocr.RenderPDFPageToPNG,
	}
}
