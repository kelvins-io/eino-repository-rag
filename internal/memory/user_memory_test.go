package memory

import (
	"testing"
)

func TestSkipUserMemory(t *testing.T) {
	if !skipUserMemory("") || !skipUserMemory("anonymous") {
		t.Fatal("empty/anonymous should skip")
	}
	if skipUserMemory("u1") {
		t.Fatal("real user should not skip")
	}
}

func TestFitUserMemoryToTokenBudget(t *testing.T) {
	profile := "用户偏好简洁中文回答，关注合规红线。"
	cross := "近期多会话讨论了开户与适当性评估，仍有保证金相关未决问题。" + string(make([]byte, 400))
	p, c := FitUserMemoryToTokenBudget(profile, cross, 40)
	if estimateUserMemoryTokens(p, c) > 40 {
		t.Fatalf("still over budget: %d", estimateUserMemoryTokens(p, c))
	}
	// 优先保画像
	if profile != "" && p == "" && c != "" {
		t.Fatal("should prefer keeping profile over cross when trimming")
	}

	p2, c2 := FitUserMemoryToTokenBudget(profile, cross, 0)
	if p2 != profile || c2 != cross {
		t.Fatal("budget<=0 should keep all")
	}
}

func TestUserMemoryKeys(t *testing.T) {
	scope := MemoryScope{TenantID: 2, UserID: "alice", KnowledgeBaseID: 7}
	if got := userCrossKey(scope); got != "memory:user_cross:2:alice:7" {
		t.Fatalf("cross key=%q", got)
	}
	if got := userProfileKey(2, "alice"); got != "memory:user_profile:2:alice" {
		t.Fatalf("profile key=%q", got)
	}
}
