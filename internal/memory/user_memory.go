package memory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/kelvins-io/eino-repository-rag/internal/logger"
	"github.com/kelvins-io/eino-repository-rag/internal/model"
)

// MemoryScope 问答上下文范围。跨会话摘要按租户+用户+知识库；画像按租户+用户。
type MemoryScope struct {
	TenantID        uint
	UserID          string
	KnowledgeBaseID uint
}

// UserMemoryPack 注入用的用户记忆视图（画像全局 + 跨会话按 KB）。
type UserMemoryPack struct {
	Profile           string `json:"profile"`
	CrossSummary      string `json:"cross_summary"`
	ProfileUpdatedAt  int64  `json:"profile_updated_at,omitempty"`
	CrossSummarizedAt int64  `json:"cross_summarized_at,omitempty"`
	CrossMergeCount   int    `json:"cross_merge_count"`
}

type redisCrossPack struct {
	CrossSummary      string `json:"cross_summary"`
	CrossSummarizedAt int64  `json:"cross_summarized_at,omitempty"`
	CrossMergeCount   int    `json:"cross_merge_count"`
}

type redisProfilePack struct {
	Profile          string `json:"profile"`
	ProfileUpdatedAt int64  `json:"profile_updated_at,omitempty"`
}

func userCrossKey(scope MemoryScope) string {
	return fmt.Sprintf("memory:user_cross:%d:%s:%d", scope.TenantID, scope.UserID, scope.KnowledgeBaseID)
}

func userProfileKey(tenantID uint, userID string) string {
	return fmt.Sprintf("memory:user_profile:%d:%s", tenantID, userID)
}

// userMemoryKey 兼容旧测试命名：指向跨会话 Redis key。
func userMemoryKey(scope MemoryScope) string {
	return userCrossKey(scope)
}

func skipUserMemory(userID string) bool {
	id := strings.TrimSpace(userID)
	return id == "" || id == "anonymous"
}

func (m *Manager) userMemoryEnabled() bool {
	return m != nil && m.userMemoryOn
}

func (m *Manager) loadUserMemory(ctx context.Context, scope MemoryScope) (UserMemoryPack, error) {
	if !m.userMemoryEnabled() || skipUserMemory(scope.UserID) {
		return UserMemoryPack{}, nil
	}

	var pack UserMemoryPack
	if m.userProfileOn {
		profile, err := m.loadUserProfile(ctx, scope.TenantID, scope.UserID)
		if err != nil {
			return UserMemoryPack{}, err
		}
		pack.Profile = profile.Profile
		pack.ProfileUpdatedAt = profile.ProfileUpdatedAt
	}

	if m.crossSessionOn && scope.KnowledgeBaseID > 0 {
		cross, err := m.loadUserCross(ctx, scope)
		if err != nil {
			return UserMemoryPack{}, err
		}
		pack.CrossSummary = cross.CrossSummary
		pack.CrossSummarizedAt = cross.CrossSummarizedAt
		pack.CrossMergeCount = cross.CrossMergeCount
	}
	return pack, nil
}

func (m *Manager) loadUserProfile(ctx context.Context, tenantID uint, userID string) (redisProfilePack, error) {
	raw, err := m.rdb.Get(ctx, userProfileKey(tenantID, userID)).Result()
	if err == nil {
		var pack redisProfilePack
		if uerr := json.Unmarshal([]byte(raw), &pack); uerr != nil {
			return redisProfilePack{}, uerr
		}
		return pack, nil
	}
	if !errors.Is(err, redis.Nil) {
		return redisProfilePack{}, err
	}
	if m.userProfileRepo == nil {
		return redisProfilePack{}, nil
	}
	row, gerr := m.userProfileRepo.Get(tenantID, userID)
	if gerr != nil {
		if errors.Is(gerr, gorm.ErrRecordNotFound) {
			return redisProfilePack{}, nil
		}
		return redisProfilePack{}, gerr
	}
	pack := redisProfilePack{Profile: strings.TrimSpace(row.Profile)}
	if row.ProfileUpdatedAt != nil && !row.ProfileUpdatedAt.IsZero() {
		pack.ProfileUpdatedAt = row.ProfileUpdatedAt.Unix()
	}
	if werr := m.writeProfileRedis(ctx, tenantID, userID, pack); werr != nil {
		logger.L().Warn("warm user profile redis failed",
			zap.Uint("tenant", tenantID),
			zap.String("user", userID),
			zap.Error(werr),
		)
	}
	return pack, nil
}

func (m *Manager) loadUserCross(ctx context.Context, scope MemoryScope) (redisCrossPack, error) {
	raw, err := m.rdb.Get(ctx, userCrossKey(scope)).Result()
	if err == nil {
		var pack redisCrossPack
		if uerr := json.Unmarshal([]byte(raw), &pack); uerr != nil {
			return redisCrossPack{}, uerr
		}
		return pack, nil
	}
	if !errors.Is(err, redis.Nil) {
		return redisCrossPack{}, err
	}
	if m.userMemRepo == nil {
		return redisCrossPack{}, nil
	}
	row, gerr := m.userMemRepo.Get(scope.TenantID, scope.UserID, scope.KnowledgeBaseID)
	if gerr != nil {
		if errors.Is(gerr, gorm.ErrRecordNotFound) {
			return redisCrossPack{}, nil
		}
		return redisCrossPack{}, gerr
	}
	pack := redisCrossPack{
		CrossSummary:    strings.TrimSpace(row.CrossSummary),
		CrossMergeCount: row.CrossMergeCount,
	}
	if row.CrossSummarizedAt != nil && !row.CrossSummarizedAt.IsZero() {
		pack.CrossSummarizedAt = row.CrossSummarizedAt.Unix()
	}
	if werr := m.writeCrossRedis(ctx, scope, pack); werr != nil {
		logger.L().Warn("warm user cross redis failed",
			zap.Uint("tenant", scope.TenantID),
			zap.String("user", scope.UserID),
			zap.Uint("kb", scope.KnowledgeBaseID),
			zap.Error(werr),
		)
	}
	return pack, nil
}

func (m *Manager) userMemoryTTLOrDefault() time.Duration {
	ttl := m.userMemoryTTL
	if ttl <= 0 {
		return 24 * time.Hour
	}
	return ttl
}

func (m *Manager) writeProfileRedis(ctx context.Context, tenantID uint, userID string, pack redisProfilePack) error {
	raw, err := json.Marshal(pack)
	if err != nil {
		return err
	}
	return m.rdb.Set(ctx, userProfileKey(tenantID, userID), raw, m.userMemoryTTLOrDefault()).Err()
}

func (m *Manager) writeCrossRedis(ctx context.Context, scope MemoryScope, pack redisCrossPack) error {
	raw, err := json.Marshal(pack)
	if err != nil {
		return err
	}
	return m.rdb.Set(ctx, userCrossKey(scope), raw, m.userMemoryTTLOrDefault()).Err()
}

func (m *Manager) saveUserCross(ctx context.Context, scope MemoryScope, pack redisCrossPack) error {
	if m.userMemRepo == nil {
		return fmt.Errorf("user memory repo not configured")
	}
	row := &model.UserMemory{
		TenantID:        scope.TenantID,
		UserID:          scope.UserID,
		KnowledgeBaseID: scope.KnowledgeBaseID,
		CrossSummary:    pack.CrossSummary,
		CrossMergeCount: pack.CrossMergeCount,
	}
	if pack.CrossSummarizedAt > 0 {
		t := time.Unix(pack.CrossSummarizedAt, 0).UTC()
		row.CrossSummarizedAt = &t
	}
	if err := m.userMemRepo.UpsertCross(row); err != nil {
		return fmt.Errorf("save user cross to postgres: %w", err)
	}
	if err := m.writeCrossRedis(ctx, scope, pack); err != nil {
		return fmt.Errorf("save user cross to redis: %w", err)
	}
	return nil
}

func (m *Manager) saveUserProfile(ctx context.Context, tenantID uint, userID string, pack redisProfilePack) error {
	if m.userProfileRepo == nil {
		return fmt.Errorf("user profile repo not configured")
	}
	at := time.Now().UTC()
	if pack.ProfileUpdatedAt > 0 {
		at = time.Unix(pack.ProfileUpdatedAt, 0).UTC()
	}
	if err := m.userProfileRepo.Upsert(tenantID, userID, pack.Profile, at); err != nil {
		return fmt.Errorf("save user profile to postgres: %w", err)
	}
	if err := m.writeProfileRedis(ctx, tenantID, userID, pack); err != nil {
		return fmt.Errorf("save user profile to redis: %w", err)
	}
	return nil
}

// FitUserMemoryToTokenBudget 画像+跨会话裁剪：优先保留画像，再截断跨会话摘要。
func FitUserMemoryToTokenBudget(profile, cross string, budget int) (string, string) {
	if budget <= 0 {
		return profile, cross
	}
	p, c := profile, cross
	for estimateUserMemoryTokens(p, c) > budget && c != "" {
		r := []rune(c)
		if len(r) <= 32 {
			c = ""
			break
		}
		c = string(r[:len(r)*3/4]) + "…"
	}
	for estimateUserMemoryTokens(p, c) > budget && p != "" {
		r := []rune(p)
		if len(r) <= 32 {
			p = ""
			break
		}
		p = string(r[:len(r)*3/4]) + "…"
	}
	return p, c
}

func estimateUserMemoryTokens(profile, cross string) int {
	n := 0
	if profile != "" {
		n += ApproxTokens(profile) + 6
	}
	if cross != "" {
		n += ApproxTokens(cross) + 8
	}
	return n
}

// mergeCrossSessionAfterSessionSummary 会话摘要落盘后合并进跨会话层，并按阈值更新租户+用户画像。
func (m *Manager) mergeCrossSessionAfterSessionSummary(ctx context.Context, scope MemoryScope, sessionSummary string) {
	if !m.userMemoryEnabled() || skipUserMemory(scope.UserID) {
		return
	}
	sessionSummary = strings.TrimSpace(sessionSummary)
	if sessionSummary == "" || m.summarizer == nil {
		return
	}

	pack, err := m.loadUserMemory(ctx, scope)
	if err != nil {
		logger.L().Warn("load user memory for cross merge failed", zap.Error(err))
		return
	}

	now := time.Now().UTC()
	crossChanged := false
	profileChanged := false

	crossPack := redisCrossPack{
		CrossSummary:      pack.CrossSummary,
		CrossSummarizedAt: pack.CrossSummarizedAt,
		CrossMergeCount:   pack.CrossMergeCount,
	}

	if m.crossSessionOn {
		if scope.KnowledgeBaseID == 0 {
			return
		}
		merged, merr := m.summarizer.MergeCrossSession(ctx, pack.CrossSummary, sessionSummary)
		if merr != nil {
			logger.L().Warn("merge cross-session summary failed", zap.Error(merr))
		} else if strings.TrimSpace(merged) != "" {
			crossPack.CrossSummary = strings.TrimSpace(merged)
			crossPack.CrossMergeCount++
			crossChanged = true
		} else if pack.CrossSummary == "" {
			crossPack.CrossSummary = sessionSummary
			crossPack.CrossMergeCount++
			crossChanged = true
		}
		if crossChanged {
			crossPack.CrossSummarizedAt = now.Unix()
		}
	}

	profilePack := redisProfilePack{
		Profile:          pack.Profile,
		ProfileUpdatedAt: pack.ProfileUpdatedAt,
	}

	if m.userProfileOn && m.crossSessionOn {
		every := m.profileEveryN
		if every <= 0 {
			every = 2
		}
		if crossPack.CrossMergeCount >= every && strings.TrimSpace(crossPack.CrossSummary) != "" {
			newProfile, perr := m.summarizer.UpdateProfile(ctx, pack.Profile, crossPack.CrossSummary)
			if perr != nil {
				logger.L().Warn("update user profile failed", zap.Error(perr))
			} else if strings.TrimSpace(newProfile) != "" {
				profilePack.Profile = strings.TrimSpace(newProfile)
				profilePack.ProfileUpdatedAt = now.Unix()
				crossPack.CrossMergeCount = 0
				profileChanged = true
				crossChanged = true
			}
		}
	} else if m.userProfileOn && !m.crossSessionOn {
		newProfile, perr := m.summarizer.UpdateProfile(ctx, pack.Profile, sessionSummary)
		if perr != nil {
			logger.L().Warn("update user profile failed", zap.Error(perr))
		} else if strings.TrimSpace(newProfile) != "" {
			profilePack.Profile = strings.TrimSpace(newProfile)
			profilePack.ProfileUpdatedAt = now.Unix()
			profileChanged = true
		}
	}

	if crossChanged {
		if serr := m.saveUserCross(ctx, scope, crossPack); serr != nil {
			logger.L().Warn("save user cross failed", zap.Error(serr))
		}
	}
	if profileChanged {
		if serr := m.saveUserProfile(ctx, scope.TenantID, scope.UserID, profilePack); serr != nil {
			logger.L().Warn("save user profile failed", zap.Error(serr))
		}
	}
}
