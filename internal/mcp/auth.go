package mcp

import (
	"context"
	"fmt"

	"github.com/kelvins-io/eino-repository-rag/internal/auth"
)

type ctxKey int

const principalKey ctxKey = 1

// Principal MCP 工具调用身份；由 JWT Claims 注入，禁止工具参数伪造。
type Principal struct {
	UserID     string
	TenantID   uint
	TenantCode string
	Username   string
}

// WithPrincipal 将身份写入 context。
func WithPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, principalKey, p)
}

// PrincipalFromContext 读取身份。
func PrincipalFromContext(ctx context.Context) (Principal, bool) {
	if ctx == nil {
		return Principal{}, false
	}
	p, ok := ctx.Value(principalKey).(Principal)
	if !ok || p.UserID == "" || p.TenantID == 0 {
		return Principal{}, false
	}
	return p, true
}

func requirePrincipal(ctx context.Context) (Principal, error) {
	p, ok := PrincipalFromContext(ctx)
	if !ok {
		return Principal{}, fmt.Errorf("未登录：缺少有效身份，请提供 JWT")
	}
	return p, nil
}

// PrincipalFromClaims 从 JWT Claims 构造 Principal。
func PrincipalFromClaims(c *auth.Claims) Principal {
	if c == nil {
		return Principal{}
	}
	return Principal{
		UserID:     c.UserID,
		TenantID:   c.TenantID,
		TenantCode: c.TenantCode,
		Username:   c.Username,
	}
}
