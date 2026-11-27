package mcp

import (
	"context"
	"strings"

	mcpsdk "github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/kelvins-io/eino-repository-rag/internal/service"
)

func (h *handlers) registerKB(s *server.MCPServer) {
	s.AddTool(mcpsdk.NewTool("list_knowledge_bases",
		mcpsdk.WithDescription("列出当前租户的知识库（分页）"),
		mcpsdk.WithNumber("page", mcpsdk.Description("页码，从 1 开始")),
		mcpsdk.WithNumber("page_size", mcpsdk.Description("每页条数，默认 20")),
	), h.listKnowledgeBases)

	s.AddTool(mcpsdk.NewTool("get_knowledge_base",
		mcpsdk.WithDescription("获取知识库详情"),
		mcpsdk.WithNumber("id", mcpsdk.Required(), mcpsdk.Description("知识库 ID")),
	), h.getKnowledgeBase)

	s.AddTool(mcpsdk.NewTool("create_knowledge_base",
		mcpsdk.WithDescription("创建知识库"),
		mcpsdk.WithString("name", mcpsdk.Required(), mcpsdk.Description("名称")),
		mcpsdk.WithString("description", mcpsdk.Description("描述")),
	), h.createKnowledgeBase)

	s.AddTool(mcpsdk.NewTool("update_knowledge_base",
		mcpsdk.WithDescription("更新知识库（仅创建者）"),
		mcpsdk.WithNumber("id", mcpsdk.Required(), mcpsdk.Description("知识库 ID")),
		mcpsdk.WithString("name", mcpsdk.Required(), mcpsdk.Description("名称")),
		mcpsdk.WithString("description", mcpsdk.Description("描述")),
	), h.updateKnowledgeBase)

	s.AddTool(mcpsdk.NewTool("delete_knowledge_base",
		mcpsdk.WithDescription("删除知识库（仅创建者）"),
		mcpsdk.WithNumber("id", mcpsdk.Required(), mcpsdk.Description("知识库 ID")),
	), h.deleteKnowledgeBase)

	s.AddTool(mcpsdk.NewTool("list_directory_tree",
		mcpsdk.WithDescription("列出知识库目录树"),
		mcpsdk.WithNumber("knowledge_base_id", mcpsdk.Required(), mcpsdk.Description("知识库 ID")),
	), h.listDirectoryTree)

	s.AddTool(mcpsdk.NewTool("create_directory",
		mcpsdk.WithDescription("在知识库下创建目录"),
		mcpsdk.WithNumber("knowledge_base_id", mcpsdk.Required(), mcpsdk.Description("知识库 ID")),
		mcpsdk.WithString("name", mcpsdk.Required(), mcpsdk.Description("目录名")),
		mcpsdk.WithString("description", mcpsdk.Description("描述")),
		mcpsdk.WithNumber("parent_id", mcpsdk.Description("父目录 ID，省略表示根目录")),
		mcpsdk.WithNumber("sort_order", mcpsdk.Description("排序值")),
	), h.createDirectory)

	s.AddTool(mcpsdk.NewTool("update_directory",
		mcpsdk.WithDescription("更新目录（仅创建者）"),
		mcpsdk.WithNumber("id", mcpsdk.Required(), mcpsdk.Description("目录 ID")),
		mcpsdk.WithString("name", mcpsdk.Required(), mcpsdk.Description("目录名")),
		mcpsdk.WithString("description", mcpsdk.Description("描述")),
		mcpsdk.WithNumber("parent_id", mcpsdk.Description("新的父目录 ID")),
		mcpsdk.WithNumber("sort_order", mcpsdk.Description("排序值")),
	), h.updateDirectory)

	s.AddTool(mcpsdk.NewTool("delete_directory",
		mcpsdk.WithDescription("删除目录（仅创建者；需无文档与子目录）"),
		mcpsdk.WithNumber("id", mcpsdk.Required(), mcpsdk.Description("目录 ID")),
	), h.deleteDirectory)
}

func (h *handlers) listKnowledgeBases(ctx context.Context, req mcpsdk.CallToolRequest) (*mcpsdk.CallToolResult, error) {
	p, err := requirePrincipal(ctx)
	if err != nil {
		return toolError(err)
	}
	page := req.GetInt("page", 1)
	pageSize := req.GetInt("page_size", 20)
	list, total, err := h.deps.Knowledge.ListKnowledgeBases(p.UserID, p.TenantID, page, pageSize)
	if err != nil {
		return toolError(err)
	}
	return jsonResult(map[string]any{"items": list, "total": total, "page": page, "page_size": pageSize})
}

func (h *handlers) getKnowledgeBase(ctx context.Context, req mcpsdk.CallToolRequest) (*mcpsdk.CallToolResult, error) {
	p, err := requirePrincipal(ctx)
	if err != nil {
		return toolError(err)
	}
	id, err := requireUint(req, "id")
	if err != nil {
		return toolError(err)
	}
	kb, err := h.deps.Knowledge.GetKnowledgeBase(id, p.UserID, p.TenantID)
	if err != nil {
		return toolError(err)
	}
	return jsonResult(kb)
}

func (h *handlers) createKnowledgeBase(ctx context.Context, req mcpsdk.CallToolRequest) (*mcpsdk.CallToolResult, error) {
	p, err := requirePrincipal(ctx)
	if err != nil {
		return toolError(err)
	}
	name, err := req.RequireString("name")
	if err != nil {
		return toolError(err)
	}
	kb, err := h.deps.Knowledge.CreateKnowledgeBase(p.UserID, p.TenantID, strings.TrimSpace(name), req.GetString("description", ""))
	if err != nil {
		return toolError(err)
	}
	return jsonResult(kb)
}

func (h *handlers) updateKnowledgeBase(ctx context.Context, req mcpsdk.CallToolRequest) (*mcpsdk.CallToolResult, error) {
	p, err := requirePrincipal(ctx)
	if err != nil {
		return toolError(err)
	}
	id, err := requireUint(req, "id")
	if err != nil {
		return toolError(err)
	}
	name, err := req.RequireString("name")
	if err != nil {
		return toolError(err)
	}
	kb, err := h.deps.Knowledge.UpdateKnowledgeBase(id, p.UserID, p.TenantID, strings.TrimSpace(name), req.GetString("description", ""))
	if err != nil {
		return toolError(err)
	}
	return jsonResult(kb)
}

func (h *handlers) deleteKnowledgeBase(ctx context.Context, req mcpsdk.CallToolRequest) (*mcpsdk.CallToolResult, error) {
	p, err := requirePrincipal(ctx)
	if err != nil {
		return toolError(err)
	}
	id, err := requireUint(req, "id")
	if err != nil {
		return toolError(err)
	}
	if err := h.deps.Knowledge.DeleteKnowledgeBase(id, p.UserID, p.TenantID); err != nil {
		return toolError(err)
	}
	return jsonResult(map[string]any{"ok": true, "id": id})
}

func (h *handlers) listDirectoryTree(ctx context.Context, req mcpsdk.CallToolRequest) (*mcpsdk.CallToolResult, error) {
	p, err := requirePrincipal(ctx)
	if err != nil {
		return toolError(err)
	}
	kbID, err := requireUint(req, "knowledge_base_id")
	if err != nil {
		return toolError(err)
	}
	tree, err := h.deps.Knowledge.ListDirectoryTree(kbID, p.UserID, p.TenantID)
	if err != nil {
		return toolError(err)
	}
	return jsonResult(tree)
}

func (h *handlers) createDirectory(ctx context.Context, req mcpsdk.CallToolRequest) (*mcpsdk.CallToolResult, error) {
	p, err := requirePrincipal(ctx)
	if err != nil {
		return toolError(err)
	}
	kbID, err := requireUint(req, "knowledge_base_id")
	if err != nil {
		return toolError(err)
	}
	name, err := req.RequireString("name")
	if err != nil {
		return toolError(err)
	}
	parentID, err := optionalUint(req, "parent_id")
	if err != nil {
		return toolError(err)
	}
	dir, err := h.deps.Knowledge.CreateDirectory(service.CreateDirectoryInput{
		UserID:          p.UserID,
		TenantID:        p.TenantID,
		KnowledgeBaseID: kbID,
		ParentID:        parentID,
		Name:            strings.TrimSpace(name),
		Description:     req.GetString("description", ""),
		SortOrder:       req.GetInt("sort_order", 0),
	})
	if err != nil {
		return toolError(err)
	}
	return jsonResult(dir)
}

func (h *handlers) updateDirectory(ctx context.Context, req mcpsdk.CallToolRequest) (*mcpsdk.CallToolResult, error) {
	p, err := requirePrincipal(ctx)
	if err != nil {
		return toolError(err)
	}
	id, err := requireUint(req, "id")
	if err != nil {
		return toolError(err)
	}
	name, err := req.RequireString("name")
	if err != nil {
		return toolError(err)
	}
	parentID, err := optionalUint(req, "parent_id")
	if err != nil {
		return toolError(err)
	}
	var sortOrder *int
	if args := req.GetArguments(); args != nil {
		if _, ok := args["sort_order"]; ok {
			v := req.GetInt("sort_order", 0)
			sortOrder = &v
		}
	}
	dir, err := h.deps.Knowledge.UpdateDirectory(id, p.UserID, p.TenantID, strings.TrimSpace(name), req.GetString("description", ""), parentID, sortOrder)
	if err != nil {
		return toolError(err)
	}
	return jsonResult(dir)
}

func (h *handlers) deleteDirectory(ctx context.Context, req mcpsdk.CallToolRequest) (*mcpsdk.CallToolResult, error) {
	p, err := requirePrincipal(ctx)
	if err != nil {
		return toolError(err)
	}
	id, err := requireUint(req, "id")
	if err != nil {
		return toolError(err)
	}
	if err := h.deps.Knowledge.DeleteDirectory(id, p.UserID, p.TenantID); err != nil {
		return toolError(err)
	}
	return jsonResult(map[string]any{"ok": true, "id": id})
}
