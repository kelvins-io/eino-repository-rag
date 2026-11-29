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
)

// Summarizer 将较早的多轮对话压缩为摘要（由 RAG 层注入 LLM 实现）。
type Summarizer interface {
	Summarize(ctx context.Context, previousSummary string, turns []ChatTurn) (string, error)
	MergeCrossSession(ctx context.Context, previousCross, sessionSummary string) (string, error)
	UpdateProfile(ctx context.Context, previousProfile, crossOrSessionSummary string) (string, error)
}

// ContextPack 供生成阶段使用的历史上下文（摘要 + 最近原文 + 用户级记忆）。
type ContextPack struct {
	Summary             string
	Turns               []ChatTurn
	Profile             string
	CrossSessionSummary string
}

// storedSummary 会话滚动摘要（Redis / PG 双写）。
type storedSummary struct {
	Content string
	// SummarizedAt 摘要已覆盖到的消息时间；零值表示尚未生成过摘要。
	SummarizedAt time.Time
}

type rollingSummary struct {
	Content      string `json:"content"`
	SummarizedAt int64  `json:"summarized_at,omitempty"` // unix seconds
}

func summaryKey(sessionID string) string {
	return fmt.Sprintf("memory:summary:%s", sessionID)
}

// SetSummarizer 注入摘要实现；未注入时仅做 token 预算裁剪。
func (m *Manager) SetSummarizer(s Summarizer) {
	m.summarizer = s
}

// loadSummary 优先 Redis，缺失时回退 PostgreSQL conversations.summary；命中 PG 时回填 Redis。
func (m *Manager) loadSummary(ctx context.Context, sessionID string) (storedSummary, error) {
	raw, err := m.rdb.Get(ctx, summaryKey(sessionID)).Result()
	if err == nil {
		var s rollingSummary
		if uerr := json.Unmarshal([]byte(raw), &s); uerr != nil {
			content := strings.TrimSpace(raw)
			return storedSummary{Content: content}, nil
		}
		out := storedSummary{Content: s.Content}
		if s.SummarizedAt > 0 {
			out.SummarizedAt = time.Unix(s.SummarizedAt, 0).UTC()
		}
		return out, nil
	}
	if !errors.Is(err, redis.Nil) {
		return storedSummary{}, err
	}

	if m.convRepo == nil || sessionID == "" {
		return storedSummary{}, nil
	}
	conv, cerr := m.convRepo.GetBySessionID(sessionID)
	if cerr != nil {
		if errors.Is(cerr, gorm.ErrRecordNotFound) {
			return storedSummary{}, nil
		}
		return storedSummary{}, cerr
	}
	content := strings.TrimSpace(conv.Summary)
	if content == "" {
		return storedSummary{}, nil
	}
	out := storedSummary{Content: content}
	if conv.SummarizedAt != nil && !conv.SummarizedAt.IsZero() {
		out.SummarizedAt = conv.SummarizedAt.UTC()
	}
	// 回填 Redis，缩短后续读路径；失败不影响本次使用
	if werr := m.writeSummaryRedis(ctx, sessionID, out); werr != nil {
		logger.L().Warn("warm summary redis failed",
			zap.String("session", sessionID),
			zap.Error(werr),
		)
	}
	return out, nil
}

func (m *Manager) writeSummaryRedis(ctx context.Context, sessionID string, s storedSummary) error {
	payload := rollingSummary{Content: s.Content}
	if !s.SummarizedAt.IsZero() {
		payload.SummarizedAt = s.SummarizedAt.Unix()
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	return m.rdb.Set(ctx, summaryKey(sessionID), raw, m.ttl).Err()
}

// saveSummary 同时写入 PostgreSQL 与 Redis，避免短期过期后摘要丢失或不一致。
func (m *Manager) saveSummary(ctx context.Context, sessionID string, s storedSummary) error {
	if strings.TrimSpace(s.Content) == "" {
		return fmt.Errorf("empty summary")
	}
	if s.SummarizedAt.IsZero() {
		s.SummarizedAt = time.Now().UTC()
	} else {
		s.SummarizedAt = s.SummarizedAt.UTC()
	}
	if m.convRepo != nil {
		if err := m.convRepo.UpdateSummary(sessionID, s.Content, s.SummarizedAt); err != nil {
			return fmt.Errorf("save summary to postgres: %w", err)
		}
	}
	if err := m.writeSummaryRedis(ctx, sessionID, s); err != nil {
		return fmt.Errorf("save summary to redis: %w", err)
	}
	return nil
}

func (m *Manager) trimShortTerm(ctx context.Context, sessionID string, keep int) error {
	if keep <= 0 {
		return nil
	}
	return m.rdb.LTrim(ctx, shortKey(sessionID), int64(-keep), -1).Err()
}

// activeTurnsForSummary 取「上次摘要之后」的活跃原文：优先短期，空则从长期按时间过滤。
func (m *Manager) activeTurnsForSummary(ctx context.Context, sessionID string, after time.Time) ([]ChatTurn, error) {
	short, err := m.GetShortTerm(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	if len(short) > 0 {
		return filterTurnsAfter(short, after), nil
	}

	if m.msgRepo == nil {
		return nil, nil
	}
	long, err := m.msgRepo.ListBySessionAfter(sessionID, after, m.longMax)
	if err != nil {
		return nil, err
	}
	turns := make([]ChatTurn, 0, len(long))
	for _, msg := range long {
		turns = append(turns, ChatTurn{
			Role:      msg.Role,
			Content:   msg.Content,
			Timestamp: msg.CreatedAt.Unix(),
		})
	}
	return turns, nil
}

func filterTurnsAfter(turns []ChatTurn, after time.Time) []ChatTurn {
	if after.IsZero() || len(turns) == 0 {
		return turns
	}
	afterUnix := after.Unix()
	out := make([]ChatTurn, 0, len(turns))
	for _, t := range turns {
		if t.Timestamp > afterUnix {
			out = append(out, t)
		}
	}
	return out
}

// BuildContextForPrompt 构建带摘要与 token 预算控制的历史上下文。
//
// 策略：
//  1. 优先 Redis 读摘要，缺失回退 PG；活跃原文为「上次摘要时间之后」的对话
//  2. 超出条数/预算时，将较早活跃原文交给 LLM 与已有摘要合并，并双写 Redis+PG
//  3. 会话摘要落盘后合并用户级跨会话摘要 / 画像
//  4. 最终按 token 预算丢弃最旧原文或截断摘要；用户记忆单独预算
func (m *Manager) BuildContextForPrompt(ctx context.Context, sessionID string, scope MemoryScope) (*ContextPack, error) {
	stored, err := m.loadSummary(ctx, sessionID)
	if err != nil {
		return nil, fmt.Errorf("load summary: %w", err)
	}

	turns, err := m.activeTurnsForSummary(ctx, sessionID, stored.SummarizedAt)
	if err != nil {
		return nil, err
	}

	userPack, uerr := m.loadUserMemory(ctx, scope)
	if uerr != nil {
		logger.L().Warn("load user memory failed",
			zap.String("session", sessionID),
			zap.Error(uerr),
		)
		userPack = UserMemoryPack{}
	}

	keepRecent := m.keepRecent
	if keepRecent <= 0 {
		keepRecent = 6
	}
	trigger := m.summaryTrigger
	if trigger <= 0 {
		trigger = 8
	}

	summaryContent := stored.Content
	sessionSummarySaved := false

	// 有摘要时限制参与折叠的活跃原文规模，避免一次塞入过多轮次
	maxActive := keepRecent + trigger
	if summaryContent != "" && len(turns) > maxActive {
		turns = turns[len(turns)-maxActive:]
	}

	shouldSummarize := m.summaryEnabled && m.summarizer != nil && len(turns) > keepRecent
	if shouldSummarize {
		overCount := len(turns) >= trigger
		overBudget := m.tokenBudget > 0 && estimateHistoryTokens(summaryContent, turns) > m.tokenBudget
		shouldSummarize = overCount || overBudget
	}

	if shouldSummarize {
		foldEnd := len(turns) - keepRecent
		toFold := turns[:foldEnd]
		recent := turns[foldEnd:]

		newSummary, sumErr := m.summarizer.Summarize(ctx, summaryContent, toFold)
		if sumErr != nil {
			logger.L().Warn("summarize failed, fallback to trim",
				zap.String("session", sessionID),
				zap.Error(sumErr),
			)
			turns = recent
		} else {
			summaryContent = newSummary
			turns = recent
			// SummarizedAt = 被折叠的最后一条消息时间，保证 keepRecent 仍属于「摘要之后」
			coveredAt := time.Unix(toFold[len(toFold)-1].Timestamp, 0).UTC()
			if coveredAt.IsZero() || toFold[len(toFold)-1].Timestamp <= 0 {
				coveredAt = time.Now().UTC()
			}
			if saveErr := m.saveSummary(ctx, sessionID, storedSummary{
				Content:      summaryContent,
				SummarizedAt: coveredAt,
			}); saveErr != nil {
				logger.L().Warn("save summary failed",
					zap.String("session", sessionID),
					zap.Error(saveErr),
				)
			} else {
				sessionSummarySaved = true
			}
			if trimErr := m.trimShortTerm(ctx, sessionID, keepRecent); trimErr != nil {
				logger.L().Warn("trim short-term failed",
					zap.String("session", sessionID),
					zap.Error(trimErr),
				)
			}
		}
	}

	if sessionSummarySaved {
		m.mergeCrossSessionAfterSessionSummary(ctx, scope, summaryContent)
		// 合并后重新加载，使本轮即可注入最新用户记忆
		if refreshed, rerr := m.loadUserMemory(ctx, scope); rerr == nil {
			userPack = refreshed
		}
	}

	summaryContent, turns = FitToTokenBudget(summaryContent, turns, m.tokenBudget)

	profile := userPack.Profile
	cross := userPack.CrossSummary
	if !m.userProfileOn {
		profile = ""
	}
	if !m.crossSessionOn {
		cross = ""
	}
	profile, cross = FitUserMemoryToTokenBudget(profile, cross, m.userTokenBudget)

	return &ContextPack{
		Summary:             summaryContent,
		Turns:               turns,
		Profile:             profile,
		CrossSessionSummary: cross,
	}, nil
}
