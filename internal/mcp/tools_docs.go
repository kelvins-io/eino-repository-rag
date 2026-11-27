package mcp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"mime/multipart"
	"strings"

	mcpsdk "github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/kelvins-io/eino-repository-rag/internal/repository"
	"github.com/kelvins-io/eino-repository-rag/internal/service"
)

func (h *handlers) registerDocs(s *server.MCPServer) {
	s.AddTool(mcpsdk.NewTool("list_documents",
		mcpsdk.WithDescription("列出文档（可按知识库/目录/状态筛选）"),
		mcpsdk.WithNumber("knowledge_base_id", mcpsdk.Description("知识库 ID")),
		mcpsdk.WithNumber("directory_id", mcpsdk.Description("目录 ID")),
		mcpsdk.WithString("status", mcpsdk.Description("文档状态：pending/indexing/ready/failed 等")),
		mcpsdk.WithNumber("page", mcpsdk.Description("页码，从 1 开始")),
		mcpsdk.WithNumber("page_size", mcpsdk.Description("每页条数，默认 20")),
	), h.listDocuments)

	s.AddTool(mcpsdk.NewTool("get_document",
		mcpsdk.WithDescription("获取文档详情"),
		mcpsdk.WithNumber("id", mcpsdk.Required(), mcpsdk.Description("文档 ID")),
	), h.getDocument)

	s.AddTool(mcpsdk.NewTool("list_document_chunks",
		mcpsdk.WithDescription("列出文档已索引分块"),
		mcpsdk.WithNumber("id", mcpsdk.Required(), mcpsdk.Description("文档 ID")),
	), h.listDocumentChunks)

	s.AddTool(mcpsdk.NewTool("list_index_builds",
		mcpsdk.WithDescription("列出文档索引构建历史"),
		mcpsdk.WithNumber("id", mcpsdk.Required(), mcpsdk.Description("文档 ID")),
	), h.listIndexBuilds)

	s.AddTool(mcpsdk.NewTool("document_recall",
		mcpsdk.WithDescription("查看文档在已标注问题上的召回率"),
		mcpsdk.WithNumber("id", mcpsdk.Required(), mcpsdk.Description("文档 ID")),
		mcpsdk.WithNumber("k", mcpsdk.Description("Hit@K；0 表示使用服务默认 top_k")),
	), h.documentRecall)

	s.AddTool(mcpsdk.NewTool("import_links",
		mcpsdk.WithDescription("通过 URL 导入文档（异步下载并建索引）。items 为 [{url,title?}, ...]"),
		mcpsdk.WithNumber("knowledge_base_id", mcpsdk.Description("知识库 ID；0 或不传则用默认库")),
		mcpsdk.WithNumber("directory_id", mcpsdk.Description("目录 ID")),
		mcpsdk.WithString("items_json", mcpsdk.Required(), mcpsdk.Description(`JSON 数组，如 [{"url":"https://...","title":"可选"}]`)),
	), h.importLinks)

	s.AddTool(mcpsdk.NewTool("import_document",
		mcpsdk.WithDescription("导入本地文件或 base64 内容。stdio 优先用 file_path；远程可用 content_base64+filename"),
		mcpsdk.WithNumber("knowledge_base_id", mcpsdk.Description("知识库 ID")),
		mcpsdk.WithNumber("directory_id", mcpsdk.Description("目录 ID")),
		mcpsdk.WithString("file_path", mcpsdk.Description("本地文件路径")),
		mcpsdk.WithString("content_base64", mcpsdk.Description("文件内容 base64")),
		mcpsdk.WithString("filename", mcpsdk.Description("配合 content_base64 的文件名")),
		mcpsdk.WithString("title", mcpsdk.Description("可选标题")),
		mcpsdk.WithString("source", mcpsdk.Description("可选来源 URL")),
	), h.importDocument)

	s.AddTool(mcpsdk.NewTool("reindex_documents",
		mcpsdk.WithDescription("重新索引文档"),
		mcpsdk.WithArray("ids", mcpsdk.Required(), mcpsdk.Description("文档 ID 列表"), mcpsdk.WithNumberItems()),
	), h.reindexDocuments)

	s.AddTool(mcpsdk.NewTool("sync_documents",
		mcpsdk.WithDescription("手动同步链接文档（条件拉取）"),
		mcpsdk.WithArray("ids", mcpsdk.Required(), mcpsdk.Description("文档 ID 列表"), mcpsdk.WithNumberItems()),
	), h.syncDocuments)

	s.AddTool(mcpsdk.NewTool("set_document_sync_enabled",
		mcpsdk.WithDescription("开关文档增量同步"),
		mcpsdk.WithNumber("id", mcpsdk.Required(), mcpsdk.Description("文档 ID")),
		mcpsdk.WithBoolean("enabled", mcpsdk.Required(), mcpsdk.Description("是否启用同步")),
	), h.setDocumentSyncEnabled)

	s.AddTool(mcpsdk.NewTool("delete_documents",
		mcpsdk.WithDescription("批量删除文档（仅上传者）"),
		mcpsdk.WithArray("ids", mcpsdk.Required(), mcpsdk.Description("文档 ID 列表"), mcpsdk.WithNumberItems()),
	), h.deleteDocuments)
}

func (h *handlers) listDocuments(ctx context.Context, req mcpsdk.CallToolRequest) (*mcpsdk.CallToolResult, error) {
	p, err := requirePrincipal(ctx)
	if err != nil {
		return toolError(err)
	}
	filter := repository.DocumentListFilter{
		UserID:          p.UserID,
		TenantID:        p.TenantID,
		KnowledgeBaseID: uintArg(req, "knowledge_base_id", 0),
		Status:          strings.TrimSpace(req.GetString("status", "")),
	}
	dirID, err := optionalUint(req, "directory_id")
	if err != nil {
		return toolError(err)
	}
	filter.DirectoryID = dirID
	page := req.GetInt("page", 1)
	pageSize := req.GetInt("page_size", 20)
	list, total, err := h.deps.Knowledge.ListDocuments(filter, page, pageSize)
	if err != nil {
		return toolError(err)
	}
	return jsonResult(map[string]any{"items": list, "total": total, "page": page, "page_size": pageSize})
}

func (h *handlers) getDocument(ctx context.Context, req mcpsdk.CallToolRequest) (*mcpsdk.CallToolResult, error) {
	p, err := requirePrincipal(ctx)
	if err != nil {
		return toolError(err)
	}
	id, err := requireUint(req, "id")
	if err != nil {
		return toolError(err)
	}
	doc, err := h.deps.Knowledge.GetDocument(id, p.UserID, p.TenantID)
	if err != nil {
		return toolError(err)
	}
	return jsonResult(doc)
}

func (h *handlers) listDocumentChunks(ctx context.Context, req mcpsdk.CallToolRequest) (*mcpsdk.CallToolResult, error) {
	p, err := requirePrincipal(ctx)
	if err != nil {
		return toolError(err)
	}
	id, err := requireUint(req, "id")
	if err != nil {
		return toolError(err)
	}
	chunks, err := h.deps.Knowledge.ListDocumentChunks(ctx, id, p.UserID, p.TenantID)
	if err != nil {
		return toolError(err)
	}
	return jsonResult(chunks)
}

func (h *handlers) listIndexBuilds(ctx context.Context, req mcpsdk.CallToolRequest) (*mcpsdk.CallToolResult, error) {
	p, err := requirePrincipal(ctx)
	if err != nil {
		return toolError(err)
	}
	id, err := requireUint(req, "id")
	if err != nil {
		return toolError(err)
	}
	builds, err := h.deps.Knowledge.ListIndexBuilds(id, p.UserID, p.TenantID)
	if err != nil {
		return toolError(err)
	}
	return jsonResult(builds)
}

func (h *handlers) documentRecall(ctx context.Context, req mcpsdk.CallToolRequest) (*mcpsdk.CallToolResult, error) {
	p, err := requirePrincipal(ctx)
	if err != nil {
		return toolError(err)
	}
	id, err := requireUint(req, "id")
	if err != nil {
		return toolError(err)
	}
	res, err := h.deps.Knowledge.DocumentRecall(p.UserID, p.TenantID, id, req.GetInt("k", 0))
	if err != nil {
		return toolError(err)
	}
	return jsonResult(res)
}

func (h *handlers) importLinks(ctx context.Context, req mcpsdk.CallToolRequest) (*mcpsdk.CallToolResult, error) {
	p, err := requirePrincipal(ctx)
	if err != nil {
		return toolError(err)
	}
	raw, err := req.RequireString("items_json")
	if err != nil {
		return toolError(err)
	}
	var items []service.LinkDocumentItem
	if err := json.Unmarshal([]byte(raw), &items); err != nil {
		return toolErrorf("items_json 解析失败: %v", err)
	}
	dirID, err := optionalUint(req, "directory_id")
	if err != nil {
		return toolError(err)
	}
	maxPer := h.deps.MaxUploadFiles
	if maxPer <= 0 {
		maxPer = 20
	}
	result, err := h.deps.Knowledge.ImportDocumentLinks(ctx, service.ImportLinksOptions{
		UserID:          p.UserID,
		TenantID:        p.TenantID,
		KnowledgeBaseID: uintArg(req, "knowledge_base_id", 0),
		DirectoryID:     dirID,
		Items:           items,
		MaxPerRequest:   maxPer,
	})
	if err != nil {
		return toolError(err)
	}
	return jsonResult(result)
}

func (h *handlers) importDocument(ctx context.Context, req mcpsdk.CallToolRequest) (*mcpsdk.CallToolResult, error) {
	p, err := requirePrincipal(ctx)
	if err != nil {
		return toolError(err)
	}
	filePath := strings.TrimSpace(req.GetString("file_path", ""))
	b64 := strings.TrimSpace(req.GetString("content_base64", ""))
	filename := strings.TrimSpace(req.GetString("filename", ""))

	var headers []*multipart.FileHeader
	switch {
	case filePath != "":
		header, _, err := fileHeaderFromPath(filePath)
		if err != nil {
			return toolError(err)
		}
		headers = []*multipart.FileHeader{header}
	case b64 != "":
		data, err := base64.StdEncoding.DecodeString(b64)
		if err != nil {
			data, err = base64.RawStdEncoding.DecodeString(b64)
			if err != nil {
				return toolErrorf("content_base64 解码失败: %v", err)
			}
		}
		if filename == "" {
			return toolErrorf("使用 content_base64 时必须提供 filename")
		}
		header, err := fileHeaderFromBytes(filename, data)
		if err != nil {
			return toolError(err)
		}
		headers = []*multipart.FileHeader{header}
	default:
		return toolErrorf("请提供 file_path 或 content_base64+filename")
	}

	dirID, err := optionalUint(req, "directory_id")
	if err != nil {
		return toolError(err)
	}
	opts := service.ImportOptions{
		UserID:          p.UserID,
		TenantID:        p.TenantID,
		KnowledgeBaseID: uintArg(req, "knowledge_base_id", 0),
		DirectoryID:     dirID,
	}
	if title := strings.TrimSpace(req.GetString("title", "")); title != "" {
		opts.Titles = []string{title}
	}
	if source := strings.TrimSpace(req.GetString("source", "")); source != "" {
		opts.Sources = []string{source}
	}

	result, err := h.deps.Knowledge.ImportDocuments(ctx, opts, headers)
	if err != nil {
		return toolError(err)
	}
	return jsonResult(result)
}

func (h *handlers) reindexDocuments(ctx context.Context, req mcpsdk.CallToolRequest) (*mcpsdk.CallToolResult, error) {
	p, err := requirePrincipal(ctx)
	if err != nil {
		return toolError(err)
	}
	ids, err := uintSliceArg(req, "ids")
	if err != nil {
		return toolError(err)
	}
	if len(ids) == 0 {
		return toolErrorf("ids 不能为空")
	}
	result, err := h.deps.Knowledge.ReindexDocuments(ids, p.UserID, p.TenantID)
	if err != nil {
		return toolError(err)
	}
	return jsonResult(result)
}

func (h *handlers) syncDocuments(ctx context.Context, req mcpsdk.CallToolRequest) (*mcpsdk.CallToolResult, error) {
	p, err := requirePrincipal(ctx)
	if err != nil {
		return toolError(err)
	}
	ids, err := uintSliceArg(req, "ids")
	if err != nil {
		return toolError(err)
	}
	if len(ids) == 0 {
		return toolErrorf("ids 不能为空")
	}
	result, err := h.deps.Knowledge.SyncDocuments(ctx, ids, p.UserID, p.TenantID)
	if err != nil {
		return toolError(err)
	}
	return jsonResult(result)
}

func (h *handlers) setDocumentSyncEnabled(ctx context.Context, req mcpsdk.CallToolRequest) (*mcpsdk.CallToolResult, error) {
	p, err := requirePrincipal(ctx)
	if err != nil {
		return toolError(err)
	}
	id, err := requireUint(req, "id")
	if err != nil {
		return toolError(err)
	}
	enabled, err := req.RequireBool("enabled")
	if err != nil {
		return toolError(err)
	}
	doc, err := h.deps.Knowledge.SetDocumentSyncEnabled(id, enabled, p.UserID, p.TenantID)
	if err != nil {
		return toolError(err)
	}
	return jsonResult(doc)
}

func (h *handlers) deleteDocuments(ctx context.Context, req mcpsdk.CallToolRequest) (*mcpsdk.CallToolResult, error) {
	p, err := requirePrincipal(ctx)
	if err != nil {
		return toolError(err)
	}
	ids, err := uintSliceArg(req, "ids")
	if err != nil {
		return toolError(err)
	}
	if len(ids) == 0 {
		return toolErrorf("ids 不能为空")
	}
	result, err := h.deps.Knowledge.DeleteDocuments(ctx, ids, p.UserID, p.TenantID)
	if err != nil {
		return toolError(err)
	}
	return jsonResult(result)
}
