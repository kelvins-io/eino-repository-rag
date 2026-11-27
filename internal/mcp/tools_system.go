package mcp

import (
	"context"

	mcpsdk "github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/kelvins-io/eino-repository-rag/internal/service"
)

func (h *handlers) registerSystem(s *server.MCPServer) {
	s.AddTool(mcpsdk.NewTool("me",
		mcpsdk.WithDescription("返回当前 MCP 身份（来自 JWT，不含密码）"),
	), h.me)

	s.AddTool(mcpsdk.NewTool("upload_limits",
		mcpsdk.WithDescription("查看上传限额与已用文件数"),
	), h.uploadLimits)
}

func (h *handlers) me(ctx context.Context, req mcpsdk.CallToolRequest) (*mcpsdk.CallToolResult, error) {
	p, err := requirePrincipal(ctx)
	if err != nil {
		return toolError(err)
	}
	out := map[string]any{
		"user_id":     p.UserID,
		"username":    p.Username,
		"tenant_id":   p.TenantID,
		"tenant_code": p.TenantCode,
	}
	if h.deps.Auth != nil {
		if info, err := h.deps.Auth.Me(p.UserID); err == nil && info != nil {
			out["user"] = info.User
			out["tenant"] = info.Tenant
		}
	}
	return jsonResult(out)
}

func (h *handlers) uploadLimits(ctx context.Context, req mcpsdk.CallToolRequest) (*mcpsdk.CallToolResult, error) {
	p, err := requirePrincipal(ctx)
	if err != nil {
		return toolError(err)
	}
	tenant, used, err := h.deps.Knowledge.UploadPolicy(p.TenantID)
	if err != nil {
		return toolError(err)
	}
	return jsonResult(map[string]any{
		"max_upload_files":        tenant.UploadMaxFiles(),
		"max_upload_file_size_mb": tenant.UploadMaxFileSizeMB(),
		"max_upload_file_size":    tenant.UploadMaxFileSizeBytes(),
		"tenant_file_count":       used,
		"allowed_extensions":      service.AllowedImportExtensions(),
	})
}
