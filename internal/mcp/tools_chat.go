package mcp

import (
	"context"
	"fmt"
	"strings"

	mcpsdk "github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/kelvins-io/eino-repository-rag/internal/rag"
	"github.com/kelvins-io/eino-repository-rag/internal/service"
)

func (h *handlers) registerChat(s *server.MCPServer) {
	s.AddTool(mcpsdk.NewTool("ask",
		mcpsdk.WithDescription("对知识库做 RAG 问答（同步，返回完整答案与引用）"),
		mcpsdk.WithString("query", mcpsdk.Required(), mcpsdk.Description("用户问题")),
		mcpsdk.WithString("session_id", mcpsdk.Description("会话 ID；空则新建")),
		mcpsdk.WithNumber("knowledge_base_id", mcpsdk.Description("知识库 ID")),
		mcpsdk.WithArray("knowledge_base_ids", mcpsdk.Description("跨库检索的知识库 ID 列表"), mcpsdk.WithNumberItems()),
		mcpsdk.WithNumber("directory_id", mcpsdk.Description("目录 ID（含子目录）")),
		mcpsdk.WithArray("formats", mcpsdk.Description("文档格式 facet，如 pdf/md"), mcpsdk.WithStringItems()),
	), h.ask)

	s.AddTool(mcpsdk.NewTool("agent_ask",
		mcpsdk.WithDescription("ReAct Agent 多步检索问答（需 agent.enabled；同步返回最终答案）"),
		mcpsdk.WithString("query", mcpsdk.Required(), mcpsdk.Description("用户问题")),
		mcpsdk.WithString("session_id", mcpsdk.Description("会话 ID；空则新建")),
		mcpsdk.WithNumber("knowledge_base_id", mcpsdk.Description("知识库 ID")),
		mcpsdk.WithArray("knowledge_base_ids", mcpsdk.Description("跨库检索的知识库 ID 列表"), mcpsdk.WithNumberItems()),
		mcpsdk.WithNumber("directory_id", mcpsdk.Description("目录 ID")),
		mcpsdk.WithArray("formats", mcpsdk.Description("文档格式 facet"), mcpsdk.WithStringItems()),
	), h.agentAsk)

	s.AddTool(mcpsdk.NewTool("chat_quota",
		mcpsdk.WithDescription("查看当前租户问答/语音配额"),
	), h.chatQuota)

	s.AddTool(mcpsdk.NewTool("list_sessions",
		mcpsdk.WithDescription("列出当前用户会话"),
		mcpsdk.WithNumber("knowledge_base_id", mcpsdk.Description("按知识库筛选")),
		mcpsdk.WithNumber("directory_id", mcpsdk.Description("按目录筛选")),
	), h.listSessions)

	s.AddTool(mcpsdk.NewTool("get_chat_history",
		mcpsdk.WithDescription("获取会话消息历史"),
		mcpsdk.WithString("session_id", mcpsdk.Required(), mcpsdk.Description("会话 ID")),
	), h.getChatHistory)

	s.AddTool(mcpsdk.NewTool("set_chat_feedback",
		mcpsdk.WithDescription("对助手回答点赞/点踩或评分"),
		mcpsdk.WithString("session_id", mcpsdk.Required(), mcpsdk.Description("会话 ID")),
		mcpsdk.WithNumber("message_id", mcpsdk.Required(), mcpsdk.Description("助手消息 ID")),
		mcpsdk.WithString("vote", mcpsdk.Description("up / down / 空字符串取消")),
		mcpsdk.WithNumber("score", mcpsdk.Description("1–5 分；0 清除评分")),
	), h.setChatFeedback)

	s.AddTool(mcpsdk.NewTool("set_retrieval_relevance",
		mcpsdk.WithDescription("为用户问题标注相关文档（仅租户 admin）"),
		mcpsdk.WithString("session_id", mcpsdk.Required(), mcpsdk.Description("会话 ID")),
		mcpsdk.WithNumber("message_id", mcpsdk.Required(), mcpsdk.Description("用户消息 ID")),
		mcpsdk.WithNumber("knowledge_base_id", mcpsdk.Description("知识库 ID")),
		mcpsdk.WithArray("doc_ids", mcpsdk.Description("相关文档 ID 字符串列表；空数组表示清除"), mcpsdk.WithStringItems()),
	), h.setRetrievalRelevance)
}

func (h *handlers) buildQueryRequest(ctx context.Context, req mcpsdk.CallToolRequest) (rag.QueryRequest, error) {
	p, err := requirePrincipal(ctx)
	if err != nil {
		return rag.QueryRequest{}, err
	}
	query, err := req.RequireString("query")
	if err != nil {
		return rag.QueryRequest{}, err
	}
	query = strings.TrimSpace(query)
	if query == "" {
		return rag.QueryRequest{}, fmt.Errorf("query 不能为空")
	}
	dirID, err := optionalUint(req, "directory_id")
	if err != nil {
		return rag.QueryRequest{}, err
	}
	kbIDs, err := uintSliceArg(req, "knowledge_base_ids")
	if err != nil {
		return rag.QueryRequest{}, err
	}
	out := rag.QueryRequest{
		UserID:           p.UserID,
		TenantID:         p.TenantID,
		SessionID:        strings.TrimSpace(req.GetString("session_id", "")),
		Query:            query,
		KnowledgeBaseID:  uintArg(req, "knowledge_base_id", 0),
		KnowledgeBaseIDs: kbIDs,
		DirectoryID:      dirID,
		Formats:          req.GetStringSlice("formats", nil),
	}
	return out, nil
}

func (h *handlers) ask(ctx context.Context, req mcpsdk.CallToolRequest) (*mcpsdk.CallToolResult, error) {
	q, err := h.buildQueryRequest(ctx, req)
	if err != nil {
		return toolError(err)
	}
	resp, err := h.deps.Knowledge.Query(ctx, q)
	if err != nil {
		return toolError(err)
	}
	return jsonResult(resp)
}

func (h *handlers) agentAsk(ctx context.Context, req mcpsdk.CallToolRequest) (*mcpsdk.CallToolResult, error) {
	if !h.deps.AgentEnabled {
		return toolErrorf("Agent 未启用：请在配置中设置 agent.enabled: true")
	}
	q, err := h.buildQueryRequest(ctx, req)
	if err != nil {
		return toolError(err)
	}
	var resp *rag.QueryResponse
	err = h.deps.Knowledge.AgentQueryStream(ctx, q, func(evt rag.StreamEvent) error {
		switch evt.Type {
		case rag.StreamEventDone:
			resp = &rag.QueryResponse{
				Answer:          evt.Answer,
				SessionID:       evt.SessionID,
				KnowledgeBaseID: evt.KnowledgeBaseID,
				DirectoryID:     evt.DirectoryID,
				Sources:         evt.Sources,
			}
		case rag.StreamEventError:
			return fmt.Errorf("%s", evt.Message)
		}
		return nil
	})
	if err != nil {
		return toolError(err)
	}
	if resp == nil {
		return toolErrorf("Agent 未返回完整答案")
	}
	return jsonResult(resp)
}

func (h *handlers) chatQuota(ctx context.Context, req mcpsdk.CallToolRequest) (*mcpsdk.CallToolResult, error) {
	p, err := requirePrincipal(ctx)
	if err != nil {
		return toolError(err)
	}
	q, err := h.deps.Knowledge.ChatQuota(p.TenantID)
	if err != nil {
		return toolError(err)
	}
	return jsonResult(q)
}

func (h *handlers) listSessions(ctx context.Context, req mcpsdk.CallToolRequest) (*mcpsdk.CallToolResult, error) {
	p, err := requirePrincipal(ctx)
	if err != nil {
		return toolError(err)
	}
	dirID, err := optionalUint(req, "directory_id")
	if err != nil {
		return toolError(err)
	}
	list, err := h.deps.Knowledge.ListSessions(p.UserID, p.TenantID, uintArg(req, "knowledge_base_id", 0), dirID)
	if err != nil {
		return toolError(err)
	}
	return jsonResult(list)
}

func (h *handlers) getChatHistory(ctx context.Context, req mcpsdk.CallToolRequest) (*mcpsdk.CallToolResult, error) {
	p, err := requirePrincipal(ctx)
	if err != nil {
		return toolError(err)
	}
	sessionID, err := req.RequireString("session_id")
	if err != nil {
		return toolError(err)
	}
	msgs, err := h.deps.Knowledge.GetHistory(strings.TrimSpace(sessionID), p.UserID, p.TenantID)
	if err != nil {
		return toolError(err)
	}
	return jsonResult(msgs)
}

func (h *handlers) setChatFeedback(ctx context.Context, req mcpsdk.CallToolRequest) (*mcpsdk.CallToolResult, error) {
	p, err := requirePrincipal(ctx)
	if err != nil {
		return toolError(err)
	}
	sessionID, err := req.RequireString("session_id")
	if err != nil {
		return toolError(err)
	}
	msgID, err := requireUint(req, "message_id")
	if err != nil {
		return toolError(err)
	}
	in := service.ChatFeedbackInput{
		SessionID: strings.TrimSpace(sessionID),
		MessageID: msgID,
	}
	args := req.GetArguments()
	if args != nil {
		if _, ok := args["vote"]; ok {
			v := req.GetString("vote", "")
			in.Vote = &v
		}
		if _, ok := args["score"]; ok {
			score := req.GetInt("score", 0)
			in.Score = &score
		}
	}
	res, err := h.deps.Knowledge.SetChatFeedback(p.UserID, p.TenantID, in)
	if err != nil {
		return toolError(err)
	}
	return jsonResult(res)
}

func (h *handlers) setRetrievalRelevance(ctx context.Context, req mcpsdk.CallToolRequest) (*mcpsdk.CallToolResult, error) {
	p, err := requirePrincipal(ctx)
	if err != nil {
		return toolError(err)
	}
	sessionID, err := req.RequireString("session_id")
	if err != nil {
		return toolError(err)
	}
	msgID, err := requireUint(req, "message_id")
	if err != nil {
		return toolError(err)
	}
	docIDs := req.GetStringSlice("doc_ids", nil)
	if docIDs == nil {
		docIDs = []string{}
	}
	res, err := h.deps.Knowledge.SetRetrievalRelevance(p.UserID, p.Username, p.TenantID, service.RetrievalRelevance{
		SessionID:       strings.TrimSpace(sessionID),
		MessageID:       msgID,
		KnowledgeBaseID: uintArg(req, "knowledge_base_id", 0),
		DocIDs:          docIDs,
	})
	if err != nil {
		return toolError(err)
	}
	return jsonResult(res)
}
