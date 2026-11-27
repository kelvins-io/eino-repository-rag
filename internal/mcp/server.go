package mcp

import (
	"github.com/mark3labs/mcp-go/server"

	"github.com/kelvins-io/eino-repository-rag/internal/service"
)

const (
	ServerName    = "eino-repository-rag"
	ServerVersion = "1.0.0"
)

// Deps MCP 工具依赖。
type Deps struct {
	Knowledge *service.KnowledgeService
	Auth      *service.AuthService
	// AgentEnabled 为 false 时 agent_ask 返回明确错误。
	AgentEnabled bool
	// MaxUploadFiles 单次导入文件数上限（链接导入 MaxPerRequest）。
	MaxUploadFiles int
}

// NewServer 创建并注册 Full 工具集。
func NewServer(deps Deps) *server.MCPServer {
	s := server.NewMCPServer(
		ServerName,
		ServerVersion,
		server.WithToolCapabilities(true),
	)
	h := &handlers{deps: deps}
	h.register(s)
	return s
}

type handlers struct {
	deps Deps
}

func (h *handlers) register(s *server.MCPServer) {
	h.registerKB(s)
	h.registerDocs(s)
	h.registerChat(s)
	h.registerSystem(s)
}
