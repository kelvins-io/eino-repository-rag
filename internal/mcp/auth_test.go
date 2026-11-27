package mcp

import (
	"context"
	"testing"

	"github.com/kelvins-io/eino-repository-rag/internal/auth"
)

func TestPrincipalRoundTrip(t *testing.T) {
	p := Principal{UserID: "1", TenantID: 2, TenantCode: "guest", Username: "alice"}
	ctx := WithPrincipal(context.Background(), p)
	got, ok := PrincipalFromContext(ctx)
	if !ok {
		t.Fatal("expected principal")
	}
	if got != p {
		t.Fatalf("got %+v want %+v", got, p)
	}
}

func TestRequirePrincipalMissing(t *testing.T) {
	if _, err := requirePrincipal(context.Background()); err == nil {
		t.Fatal("expected error")
	}
	ctx := WithPrincipal(context.Background(), Principal{UserID: "1"}) // tenant 0
	if _, err := requirePrincipal(ctx); err == nil {
		t.Fatal("expected error for empty tenant")
	}
}

func TestPrincipalFromClaims(t *testing.T) {
	p := PrincipalFromClaims(&auth.Claims{
		UserID:     "9",
		TenantID:   3,
		TenantCode: "acme",
		Username:   "bob",
	})
	if p.UserID != "9" || p.TenantID != 3 || p.TenantCode != "acme" || p.Username != "bob" {
		t.Fatalf("unexpected %+v", p)
	}
	if PrincipalFromClaims(nil).UserID != "" {
		t.Fatal("nil claims should yield empty principal")
	}
}
