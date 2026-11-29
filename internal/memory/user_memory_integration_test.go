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

func TestUserMemoryCrossSessionIntegration(t *testing.T) {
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
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("postgres: %v", err)
	}
	if err := db.AutoMigrate(&model.Conversation{}, &model.Message{}, &model.UserMemory{}, &model.UserProfile{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	rdb := redis.NewClient(&redis.Options{Addr: redisAddr})
	if err := rdb.Ping(ctx).Err(); err != nil {
		t.Fatalf("redis: %v", err)
	}

	userID := fmt.Sprintf("um-user-%d", time.Now().UnixNano())
	kbID := uint(99001)
	kbID2 := uint(99002)
	scope := MemoryScope{TenantID: 1, UserID: userID, KnowledgeBaseID: kbID}
	scope2 := MemoryScope{TenantID: 1, UserID: userID, KnowledgeBaseID: kbID2}
	session1 := fmt.Sprintf("um-s1-%d", time.Now().UnixNano())
	session2 := fmt.Sprintf("um-s2-%d", time.Now().UnixNano())

	t.Cleanup(func() {
		_ = rdb.Del(ctx,
			userCrossKey(scope), userCrossKey(scope2), userProfileKey(scope.TenantID, scope.UserID),
			shortKey(session1), summaryKey(session1), shortKey(session2), summaryKey(session2),
		).Err()
		_ = db.Where("session_id IN ?", []string{session1, session2}).Delete(&model.Message{}).Error
		_ = db.Where("session_id IN ?", []string{session1, session2}).Delete(&model.Conversation{}).Error
		_ = db.Where("tenant_id = ? AND user_id = ?", scope.TenantID, scope.UserID).Delete(&model.UserMemory{}).Error
		_ = db.Where("tenant_id = ? AND user_id = ?", scope.TenantID, scope.UserID).Delete(&model.UserProfile{}).Error
	})

	trueVal := true
	cfg := config.MemoryConfig{
		ShortTermTTLMinutes:        60,
		ShortTermMaxMessages:       20,
		LongTermMaxMessages:        50,
		ContextTokenBudget:         3000,
		KeepRecentMessages:         2,
		SummaryEnabled:             true,
		SummaryTriggerMessages:     4,
		UserMemoryEnabled:          &trueVal,
		UserProfileEnabled:         &trueVal,
		CrossSessionSummaryEnabled: &trueVal,
		UserMemoryTTLMinutes:       60,
		UserMemoryTokenBudget:      800,
		ProfileUpdateEveryNMerges:  2,
	}
	msgRepo := repository.NewMessageRepo(db)
	convRepo := repository.NewConversationRepo(db)
	userMemRepo := repository.NewUserMemoryRepo(db)
	userProfileRepo := repository.NewUserProfileRepo(db)
	mgr := NewManager(rdb, msgRepo, convRepo, cfg)
	mgr.SetUserMemoryRepo(userMemRepo)
	mgr.SetUserProfileRepo(userProfileRepo)
	stub := &stubSummarizer{}
	mgr.SetSummarizer(stub)

	seedSession := func(sessionID string, kb uint, start time.Time) {
		for i := 0; i < 4; i++ {
			role := model.RoleUser
			if i%2 == 1 {
				role = model.RoleAssistant
			}
			content := fmt.Sprintf("%s-msg-%d", sessionID, i)
			if _, err := mgr.Append(ctx, scope.TenantID, scope.UserID, sessionID, role, content, kb, nil); err != nil {
				t.Fatalf("append: %v", err)
			}
			ts := start.Add(time.Duration(i) * time.Minute)
			_ = db.Model(&model.Message{}).Where("session_id = ? AND content = ?", sessionID, content).
				Update("created_at", ts).Error
		}
		_ = rdb.Del(ctx, shortKey(sessionID)).Err()
		var msgs []model.Message
		_ = db.Where("session_id = ?", sessionID).Order("id asc").Find(&msgs).Error
		for _, m := range msgs {
			turn := ChatTurn{Role: m.Role, Content: m.Content, Timestamp: m.CreatedAt.Unix()}
			raw, _ := json.Marshal(turn)
			_ = rdb.RPush(ctx, shortKey(sessionID), raw).Err()
		}
		_ = rdb.Expire(ctx, shortKey(sessionID), time.Hour).Err()
	}

	base := time.Now().UTC().Add(-2 * time.Hour)
	seedSession(session1, kbID, base)
	pack1, err := mgr.BuildContextForPrompt(ctx, session1, scope)
	if err != nil {
		t.Fatalf("session1: %v", err)
	}
	if pack1.Summary == "" || pack1.CrossSessionSummary == "" {
		t.Fatalf("expected session+cross summary, got %+v", pack1)
	}

	raw, err := rdb.Get(ctx, userCrossKey(scope)).Bytes()
	if err != nil {
		t.Fatalf("redis cross: %v", err)
	}
	var cross redisCrossPack
	_ = json.Unmarshal(raw, &cross)
	if cross.CrossSummary == "" || cross.CrossMergeCount != 1 {
		t.Fatalf("after s1 cross: %+v", cross)
	}
	row, err := userMemRepo.Get(scope.TenantID, scope.UserID, scope.KnowledgeBaseID)
	if err != nil || row.CrossSummary != cross.CrossSummary {
		t.Fatalf("pg cross mismatch: %v %+v", err, row)
	}

	_ = rdb.Del(ctx, userCrossKey(scope), userProfileKey(scope.TenantID, scope.UserID)).Err()
	seedSession(session2, kbID, base.Add(time.Hour))
	pack2, err := mgr.BuildContextForPrompt(ctx, session2, scope)
	if err != nil {
		t.Fatalf("session2: %v", err)
	}
	if pack2.CrossSessionSummary == "" || pack2.Profile == "" {
		t.Fatalf("expected cross+profile: %+v", pack2)
	}

	profRow, err := userProfileRepo.Get(scope.TenantID, scope.UserID)
	if err != nil {
		t.Fatalf("pg profile: %v", err)
	}
	if profRow.Profile != pack2.Profile {
		t.Fatalf("profile mismatch pack=%q pg=%q", pack2.Profile, profRow.Profile)
	}

	// 另一知识库应读到同一画像，但跨会话摘要独立（初始为空直至本 KB 合并）
	loaded, err := mgr.loadUserMemory(ctx, scope2)
	if err != nil {
		t.Fatalf("load other kb: %v", err)
	}
	if loaded.Profile != pack2.Profile {
		t.Fatalf("profile should be shared across kb, got %q want %q", loaded.Profile, pack2.Profile)
	}
	if loaded.CrossSummary != "" {
		t.Fatalf("other kb cross should be empty, got %q", loaded.CrossSummary)
	}
}
