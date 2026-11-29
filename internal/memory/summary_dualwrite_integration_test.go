package memory

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/kelvins-io/eino-repository-rag/internal/config"
	"github.com/kelvins-io/eino-repository-rag/internal/model"
	"github.com/kelvins-io/eino-repository-rag/internal/repository"
	"github.com/redis/go-redis/v9"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type stubSummarizer struct {
	calls int
	last  struct {
		prev  string
		turns []ChatTurn
	}
}

func (s *stubSummarizer) Summarize(_ context.Context, previousSummary string, turns []ChatTurn) (string, error) {
	s.calls++
	s.last.prev = previousSummary
	s.last.turns = append([]ChatTurn(nil), turns...)
	if previousSummary == "" {
		return "摘要v1:" + turns[0].Content, nil
	}
	return previousSummary + "|摘要v2:" + turns[0].Content, nil
}

func (s *stubSummarizer) MergeCrossSession(_ context.Context, previousCross, sessionSummary string) (string, error) {
	if previousCross == "" {
		return "跨会话:" + sessionSummary, nil
	}
	return previousCross + "|" + sessionSummary, nil
}

func (s *stubSummarizer) UpdateProfile(_ context.Context, previousProfile, crossOrSessionSummary string) (string, error) {
	if previousProfile == "" {
		return "画像:" + crossOrSessionSummary, nil
	}
	return previousProfile + "|" + crossOrSessionSummary, nil
}

func TestSummaryDualWriteIntegration(t *testing.T) {
	if os.Getenv("INTEGRATION") != "1" {
		t.Skip("set INTEGRATION=1 to run against docker postgres/redis")
	}

	ctx := context.Background()
	pgHost := envOr("PG_HOST", "127.0.0.1")
	pgPort := envOr("PG_PORT", "15433")
	redisAddr := envOr("REDIS_ADDR", "127.0.0.1:16379")

	dsn := fmt.Sprintf(
		"host=%s user=rag password=rag123 dbname=eino_rag port=%s sslmode=disable TimeZone=Asia/Shanghai",
		pgHost, pgPort,
	)
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("postgres: %v", err)
	}
	if err := db.AutoMigrate(&model.Conversation{}, &model.Message{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	rdb := redis.NewClient(&redis.Options{Addr: redisAddr})
	if err := rdb.Ping(ctx).Err(); err != nil {
		t.Fatalf("redis: %v", err)
	}

	sessionID := fmt.Sprintf("it-summary-%d", time.Now().UnixNano())
	t.Cleanup(func() {
		_ = rdb.Del(ctx, shortKey(sessionID), summaryKey(sessionID)).Err()
		_ = db.Where("session_id = ?", sessionID).Delete(&model.Message{}).Error
		_ = db.Where("session_id = ?", sessionID).Delete(&model.Conversation{}).Error
	})

	msgRepo := repository.NewMessageRepo(db)
	convRepo := repository.NewConversationRepo(db)
	umOff := false
	mgr := NewManager(rdb, msgRepo, convRepo, config.MemoryConfig{
		ShortTermTTLMinutes:    60,
		ShortTermMaxMessages:   20,
		LongTermMaxMessages:    50,
		ContextTokenBudget:     3000,
		KeepRecentMessages:     2,
		SummaryEnabled:         true,
		SummaryTriggerMessages: 4,
		UserMemoryEnabled:      &umOff, // 本用例只验会话摘要双写
	})
	stub := &stubSummarizer{}
	mgr.SetSummarizer(stub)

	base := time.Now().UTC().Add(-time.Hour)
	// 写入 4 条，下一次 BuildContext 应触发首次摘要（trigger=4, keep=2）
	for i := 0; i < 4; i++ {
		ts := base.Add(time.Duration(i) * time.Minute)
		role := model.RoleUser
		if i%2 == 1 {
			role = model.RoleAssistant
		}
		content := fmt.Sprintf("msg-%d", i)
		if _, err := mgr.Append(ctx, 1, "it-user", sessionID, role, content, 1, nil); err != nil {
			t.Fatalf("append %d: %v", i, err)
		}
		// 校正 created_at，便于按 summarized_at 过滤
		if err := db.Model(&model.Message{}).
			Where("session_id = ? AND content = ?", sessionID, content).
			Update("created_at", ts).Error; err != nil {
			t.Fatalf("fix created_at: %v", err)
		}
		// 同步短期 timestamp
		_ = rdb.Del(ctx, shortKey(sessionID)).Err()
	}
	// 重建短期记忆，timestamp 与 PG 对齐
	var msgs []model.Message
	if err := db.Where("session_id = ?", sessionID).Order("id asc").Find(&msgs).Error; err != nil {
		t.Fatalf("list msgs: %v", err)
	}
	for _, m := range msgs {
		turn := ChatTurn{Role: m.Role, Content: m.Content, Timestamp: m.CreatedAt.Unix()}
		raw, _ := json.Marshal(turn)
		if err := rdb.RPush(ctx, shortKey(sessionID), raw).Err(); err != nil {
			t.Fatalf("rpush: %v", err)
		}
	}
	_ = rdb.Expire(ctx, shortKey(sessionID), time.Hour).Err()

	scope := MemoryScope{TenantID: 1, UserID: "it-user", KnowledgeBaseID: 1}
	pack, err := mgr.BuildContextForPrompt(ctx, sessionID, scope)
	if err != nil {
		t.Fatalf("first summarize: %v", err)
	}
	if stub.calls != 1 {
		t.Fatalf("summarizer calls=%d want 1", stub.calls)
	}
	if pack.Summary == "" || len(pack.Turns) != 2 {
		t.Fatalf("pack summary=%q turns=%d", pack.Summary, len(pack.Turns))
	}

	// 1) Redis + PG 双写
	raw, err := rdb.Get(ctx, summaryKey(sessionID)).Bytes()
	if err != nil {
		t.Fatalf("redis summary missing: %v", err)
	}
	var rs rollingSummary
	if err := json.Unmarshal(raw, &rs); err != nil {
		t.Fatalf("redis json: %v", err)
	}
	if rs.Content == "" || rs.SummarizedAt <= 0 {
		t.Fatalf("redis summary incomplete: %+v", rs)
	}
	conv, err := convRepo.GetBySessionID(sessionID)
	if err != nil {
		t.Fatalf("pg conv: %v", err)
	}
	if conv.Summary != rs.Content {
		t.Fatalf("pg/redis content mismatch pg=%q redis=%q", conv.Summary, rs.Content)
	}
	if conv.SummarizedAt == nil || conv.SummarizedAt.Unix() != rs.SummarizedAt {
		t.Fatalf("pg/redis summarized_at mismatch pg=%v redis=%d", conv.SummarizedAt, rs.SummarizedAt)
	}
	firstSummary := conv.Summary
	firstAt := *conv.SummarizedAt

	// 2) Redis 过期后回退 PG，并只折叠 summarized_at 之后的对话
	_ = rdb.Del(ctx, summaryKey(sessionID), shortKey(sessionID)).Err()

	// 再追加 4 条「摘要之后」的消息，触发第二次合并
	for i := 4; i < 8; i++ {
		ts := firstAt.Add(time.Duration(i) * time.Minute)
		role := model.RoleUser
		if i%2 == 1 {
			role = model.RoleAssistant
		}
		content := fmt.Sprintf("msg-%d", i)
		msg := &model.Message{
			TenantID:       1,
			ConversationID: conv.ID,
			UserID:         "it-user",
			SessionID:      sessionID,
			Role:           role,
			Content:        content,
			CreatedAt:      ts,
		}
		if err := db.Create(msg).Error; err != nil {
			t.Fatalf("create msg %d: %v", i, err)
		}
		// 强制 created_at（Create 可能覆盖）
		_ = db.Model(msg).Update("created_at", ts).Error
	}

	pack2, err := mgr.BuildContextForPrompt(ctx, sessionID, scope)
	if err != nil {
		t.Fatalf("second summarize: %v", err)
	}
	if stub.calls != 2 {
		t.Fatalf("summarizer calls=%d want 2", stub.calls)
	}
	if stub.last.prev != firstSummary {
		t.Fatalf("second merge prev=%q want %q", stub.last.prev, firstSummary)
	}
	for _, turn := range stub.last.turns {
		if turn.Timestamp <= firstAt.Unix() {
			t.Fatalf("folded turn before summarized_at: %+v at=%d", turn, firstAt.Unix())
		}
	}
	if pack2.Summary == "" || pack2.Summary == firstSummary {
		t.Fatalf("expected updated summary, got %q", pack2.Summary)
	}

	// Redis 被回填且与 PG 一致
	raw2, err := rdb.Get(ctx, summaryKey(sessionID)).Bytes()
	if err != nil {
		t.Fatalf("redis summary after fallback missing: %v", err)
	}
	var rs2 rollingSummary
	_ = json.Unmarshal(raw2, &rs2)
	conv2, _ := convRepo.GetBySessionID(sessionID)
	if conv2.Summary != rs2.Content || conv2.Summary != pack2.Summary {
		t.Fatalf("after second: pg=%q redis=%q pack=%q", conv2.Summary, rs2.Content, pack2.Summary)
	}
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
