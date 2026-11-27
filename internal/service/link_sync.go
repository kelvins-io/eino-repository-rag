package service

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/kelvins-io/eino-repository-rag/internal/config"
	"github.com/kelvins-io/eino-repository-rag/internal/logger"
	"github.com/kelvins-io/eino-repository-rag/internal/model"
)

const syncInflightKeyPrefix = "kb:sync:inflight:"

// SyncItemResult 单文档同步结果
type SyncItemResult struct {
	ID       uint            `json:"id"`
	Document *model.Document `json:"document,omitempty"`
	Changed  bool            `json:"changed"`
	Skipped  bool            `json:"skipped"`
	Message  string          `json:"message"`
}

// SyncResult 批量同步结果
type SyncResult struct {
	Items     []SyncItemResult `json:"items"`
	Total     int              `json:"total"`
	Changed   int              `json:"changed"`
	Unchanged int              `json:"unchanged"`
	Skipped   int              `json:"skipped"`
	Message   string           `json:"message"`
}

// SetRedis 注入 Redis，用于同步 inflight 去重。
func (s *KnowledgeService) SetRedis(rdb *redis.Client) {
	if s != nil {
		s.rdb = rdb
	}
}

// SetSyncConfig 注入增量同步配置。
func (s *KnowledgeService) SetSyncConfig(cfg config.SyncConfig) {
	if s != nil {
		s.syncCfg = cfg
	}
}

// SyncDocuments 对指定文档做变更检测同步；同租户可读即可。仅内容变化时入索引队列。
func (s *KnowledgeService) SyncDocuments(ctx context.Context, ids []uint, userID string, tenantID uint) (*SyncResult, error) {
	if len(ids) == 0 {
		return nil, fmt.Errorf("ids 不能为空")
	}
	actor, err := requireActor(userID, tenantID)
	if err != nil {
		return nil, err
	}
	result := &SyncResult{
		Items: make([]SyncItemResult, 0, len(ids)),
		Total: len(ids),
	}
	seen := make(map[uint]struct{}, len(ids))
	for _, id := range ids {
		if id == 0 {
			result.Items = append(result.Items, SyncItemResult{ID: id, Skipped: true, Message: "无效的文档 ID"})
			result.Skipped++
			continue
		}
		if _, ok := seen[id]; ok {
			result.Items = append(result.Items, SyncItemResult{ID: id, Skipped: true, Message: "请求内重复 ID，已跳过"})
			result.Skipped++
			continue
		}
		seen[id] = struct{}{}

		doc, err := s.requireDocAccess(id, actor)
		if err != nil {
			result.Items = append(result.Items, SyncItemResult{ID: id, Skipped: true, Message: err.Error()})
			result.Skipped++
			continue
		}
		item := s.syncOne(ctx, doc, "manual")
		result.Items = append(result.Items, item)
		if item.Skipped {
			result.Skipped++
		} else if item.Changed {
			result.Changed++
		} else {
			result.Unchanged++
		}
	}
	result.Message = syncResultMessage(result)
	return result, nil
}

// SetDocumentSyncEnabled 开关文档自动同步；需文档写权限。
func (s *KnowledgeService) SetDocumentSyncEnabled(docID uint, enabled bool, userID string, tenantID uint) (*model.Document, error) {
	actor, err := requireActor(userID, tenantID)
	if err != nil {
		return nil, err
	}
	doc, err := s.requireDocWrite(docID, actor)
	if err != nil {
		return nil, err
	}
	source := strings.TrimSpace(doc.Source)
	if enabled {
		if _, err := parseDocumentLink(source); err != nil {
			return nil, fmt.Errorf("仅支持有道公开分享或文档直链开启同步")
		}
	}
	if err := s.docRepo.SetSyncEnabled(docID, enabled); err != nil {
		return nil, err
	}
	doc.SyncEnabled = enabled
	return doc, nil
}

// SyncDue 供 Cron：探测到期的可同步文档。
func (s *KnowledgeService) SyncDue(ctx context.Context, limit int) (*SyncResult, error) {
	if s == nil || s.docRepo == nil {
		return nil, fmt.Errorf("service not ready")
	}
	if limit <= 0 {
		limit = s.syncCfg.BatchSize
		if limit <= 0 {
			limit = 20
		}
	}
	interval := time.Duration(s.syncCfg.IntervalMinutes) * time.Minute
	if interval <= 0 {
		interval = 30 * time.Minute
	}
	olderThan := time.Now().Add(-interval)
	docs, err := s.docRepo.ListSyncableDocuments(0, &olderThan, limit)
	if err != nil {
		return nil, err
	}
	result := &SyncResult{
		Items: make([]SyncItemResult, 0, len(docs)),
		Total: len(docs),
	}
	for i := range docs {
		item := s.syncOne(ctx, &docs[i], "cron")
		result.Items = append(result.Items, item)
		if item.Skipped {
			result.Skipped++
		} else if item.Changed {
			result.Changed++
		} else {
			result.Unchanged++
		}
	}
	result.Message = syncResultMessage(result)
	return result, nil
}

// SyncByWebhook 按 URL 或文档 ID 触发同步（签名校验由 handler 完成）。
func (s *KnowledgeService) SyncByWebhook(ctx context.Context, urls []string, documentIDs []uint) (*SyncResult, error) {
	if s == nil || s.docRepo == nil {
		return nil, fmt.Errorf("service not ready")
	}
	var docs []model.Document
	seen := make(map[uint]struct{})

	cleanURLs := make([]string, 0, len(urls))
	for _, u := range urls {
		u = strings.TrimSpace(u)
		if u == "" {
			continue
		}
		cleanURLs = append(cleanURLs, u)
	}
	if len(cleanURLs) > 0 {
		found, err := s.docRepo.ListBySources(cleanURLs)
		if err != nil {
			return nil, err
		}
		for i := range found {
			if _, ok := seen[found[i].ID]; ok {
				continue
			}
			seen[found[i].ID] = struct{}{}
			docs = append(docs, found[i])
		}
	}
	for _, id := range documentIDs {
		if id == 0 {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		doc, err := s.docRepo.GetByID(id)
		if err != nil {
			continue
		}
		if !doc.SyncEnabled {
			continue
		}
		seen[id] = struct{}{}
		docs = append(docs, *doc)
	}

	result := &SyncResult{
		Items: make([]SyncItemResult, 0, len(docs)),
		Total: len(docs),
	}
	if len(docs) == 0 {
		result.Message = "未匹配到可同步文档"
		return result, nil
	}
	for i := range docs {
		item := s.syncOne(ctx, &docs[i], "webhook")
		result.Items = append(result.Items, item)
		if item.Skipped {
			result.Skipped++
		} else if item.Changed {
			result.Changed++
		} else {
			result.Unchanged++
		}
	}
	result.Message = syncResultMessage(result)
	return result, nil
}

// VerifySyncWebhookSignature 校验 X-Sync-Signature: sha256=<hex>
func VerifySyncWebhookSignature(secret string, body []byte, signatureHeader string) bool {
	secret = strings.TrimSpace(secret)
	if secret == "" {
		return false
	}
	sig := strings.TrimSpace(signatureHeader)
	lower := strings.ToLower(sig)
	const prefix = "sha256="
	if !strings.HasPrefix(lower, prefix) {
		return false
	}
	hexPart := sig[len(prefix):]
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(body)
	expected := hex.EncodeToString(mac.Sum(nil))
	got, err := hex.DecodeString(hexPart)
	if err != nil {
		return false
	}
	want, err := hex.DecodeString(expected)
	if err != nil || len(got) != len(want) {
		return false
	}
	return hmac.Equal(got, want)
}

func (s *KnowledgeService) syncOne(ctx context.Context, doc *model.Document, reason string) SyncItemResult {
	item := SyncItemResult{ID: doc.ID, Document: doc}
	if doc.Status == model.DocumentStatusIndexing {
		item.Skipped = true
		item.Message = "文档正在索引中，已跳过"
		return item
	}
	if _, err := parseDocumentLink(strings.TrimSpace(doc.Source)); err != nil {
		item.Skipped = true
		item.Message = "来源不是可同步的文档链接"
		return item
	}
	if !doc.SyncEnabled && reason != "manual" {
		item.Skipped = true
		item.Message = "未开启自动同步"
		return item
	}
	// 手动 sync 即使 sync_enabled=false 也允许探测（用户显式请求）
	if !s.tryAcquireSyncInflight(ctx, doc.ID) {
		item.Skipped = true
		item.Message = "同步进行中，已跳过"
		return item
	}
	defer s.releaseSyncInflight(ctx, doc.ID)

	changed, err := s.SyncRemoteDocument(ctx, doc)
	if err != nil {
		msg := err.Error()
		_ = s.docRepo.UpdateSyncError(doc.ID, msg, true)
		var permanent interface{ Permanent() bool }
		if errors.As(err, &permanent) && permanent.Permanent() {
			item.Skipped = true
			item.Message = msg
			return item
		}
		item.Skipped = true
		item.Message = msg
		logger.S().Warnf("[sync] %s doc=%d err=%v", reason, doc.ID, err)
		return item
	}
	if refreshed, gerr := s.docRepo.GetByID(doc.ID); gerr == nil {
		item.Document = refreshed
	}
	if !changed {
		item.Changed = false
		item.Message = "内容未变化"
		return item
	}
	if s.rag != nil {
		s.rag.IndexDocumentAsync(doc.ID)
	}
	item.Changed = true
	item.Message = "内容已更新，已触发重新索引"
	logger.S().Infof("[sync] %s doc=%d changed=true", reason, doc.ID)
	return item
}

func (s *KnowledgeService) tryAcquireSyncInflight(ctx context.Context, docID uint) bool {
	if s == nil || s.rdb == nil || docID == 0 {
		return true
	}
	ttl := time.Duration(s.syncCfg.InflightTTLSeconds) * time.Second
	if ttl <= 0 {
		ttl = 60 * time.Second
	}
	if ctx == nil {
		ctx = context.Background()
	}
	ok, err := s.rdb.SetNX(ctx, syncInflightKeyPrefix+strconv.FormatUint(uint64(docID), 10), "1", ttl).Result()
	if err != nil {
		logger.S().Warnf("[sync] inflight setnx doc=%d err=%v", docID, err)
		return true
	}
	return ok
}

func (s *KnowledgeService) releaseSyncInflight(ctx context.Context, docID uint) {
	if s == nil || s.rdb == nil || docID == 0 {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	_ = s.rdb.Del(ctx, syncInflightKeyPrefix+strconv.FormatUint(uint64(docID), 10)).Err()
}

func syncResultMessage(r *SyncResult) string {
	if r == nil {
		return ""
	}
	switch {
	case r.Changed > 0 && (r.Unchanged > 0 || r.Skipped > 0):
		return fmt.Sprintf("已触发 %d 个更新，未变 %d 个，跳过 %d 个", r.Changed, r.Unchanged, r.Skipped)
	case r.Changed > 0:
		return fmt.Sprintf("已触发 %d 个文档更新并重建索引", r.Changed)
	case r.Unchanged > 0 && r.Skipped > 0:
		return fmt.Sprintf("内容未变 %d 个，跳过 %d 个", r.Unchanged, r.Skipped)
	case r.Unchanged > 0:
		return fmt.Sprintf("内容均未变化（%d 个）", r.Unchanged)
	default:
		return fmt.Sprintf("未同步任何文档（跳过 %d 个）", r.Skipped)
	}
}
