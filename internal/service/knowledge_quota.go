package service

import (
	"fmt"

	"github.com/kelvins-io/eino-repository-rag/internal/model"
)

// ChatQuota 当前租户今日剩余的新建会话次数。
type ChatQuota struct {
	MaxSessions       int   `json:"max_sessions"`
	TodaySessionCount int64 `json:"today_session_count"`
	RemainingSessions int   `json:"remaining_sessions"`
}

func (s *KnowledgeService) ChatQuota(tenantID uint) (ChatQuota, error) {
	if s == nil || s.tenantRepo == nil || tenantID == 0 {
		return ChatQuota{}, fmt.Errorf("tenant_id is required")
	}
	tenant, err := s.tenantRepo.GetByID(tenantID)
	if err != nil {
		return ChatQuota{}, err
	}
	var sessions int64
	if s.mem != nil {
		sessions, err = s.mem.CountNewSessionsSince(tenantID, model.StartOfTodayShanghai())
		if err != nil {
			return ChatQuota{}, err
		}
	}
	return ChatQuota{
		MaxSessions:       tenant.SessionMax(),
		TodaySessionCount: sessions,
		RemainingSessions: remainingCount(tenant.SessionMax(), sessions),
	}, nil
}

func remainingCount(max int, used int64) int {
	left := int64(max) - used
	if left < 0 {
		return 0
	}
	return int(left)
}
