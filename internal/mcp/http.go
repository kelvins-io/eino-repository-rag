package mcp

import (
	"net/http"

	"github.com/gin-gonic/gin"
	mcpserver "github.com/mark3labs/mcp-go/server"

	"github.com/kelvins-io/eino-repository-rag/internal/auth"
)

// NewHTTPHandler 创建挂载到 Gin 的 Streamable HTTP handler（默认路径 /mcp）。
// 调用前须经 JWT 中间件；本函数把 gin Claims 写入 request context 供工具读取。
func NewHTTPHandler(mcpSrv *mcpserver.MCPServer) http.Handler {
	return mcpserver.NewStreamableHTTPServer(
		mcpSrv,
		mcpserver.WithStateLess(true),
		mcpserver.WithDisableLocalhostProtection(true),
	)
}

// GinHandler 将 Streamable HTTP 包装为 Gin Handler，并注入 Principal。
func GinHandler(h http.Handler) gin.HandlerFunc {
	return func(c *gin.Context) {
		p := Principal{
			UserID:     auth.UserIDFromContext(c),
			TenantID:   auth.TenantIDFromContext(c),
			TenantCode: auth.TenantCodeFromContext(c),
			Username:   auth.UsernameFromContext(c),
		}
		ctx := WithPrincipal(c.Request.Context(), p)
		h.ServeHTTP(c.Writer, c.Request.WithContext(ctx))
	}
}

// Mount 在已鉴权的路由组上挂载 /mcp。
func Mount(group gin.IRoutes, h http.Handler) {
	if h == nil {
		return
	}
	gh := GinHandler(h)
	group.Any("/mcp", gh)
	group.Any("/mcp/*path", gh)
}
