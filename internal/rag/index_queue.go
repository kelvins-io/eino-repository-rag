package rag

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"

	"github.com/kelvins-io/eino-repository-rag/internal/config"
	"github.com/kelvins-io/eino-repository-rag/internal/logger"
	dbmodel "github.com/kelvins-io/eino-repository-rag/internal/model"
	"github.com/kelvins-io/eino-repository-rag/internal/rag/parser"
	"github.com/kelvins-io/eino-repository-rag/internal/repository"
)

// IndexJob Redis 索引队列任务
type IndexJob struct {
	DocID   uint   `json:"doc_id"`
	Attempt int    `json:"attempt"`
	Error   string `json:"error,omitempty"`
	// Nonce 领取后写入 active，避免相同 JSON 的 LREM 删掉另一份副本
	Nonce string `json:"nonce,omitempty"`
}

// IndexQueue Redis List 持久化索引队列 + worker 池
type IndexQueue struct {
	rdb     *redis.Client
	cfg     config.RAGConfig
	pipe    *Pipeline
	docRepo *repository.DocumentRepo

	queueKey   string
	activeKey  string
	dlqKey     string
	dedupKey   string
	lockPrefix string

	cancel  context.CancelFunc
	runCtx  context.Context
	wg      sync.WaitGroup
	mu      sync.Mutex
	started bool

	// stopTimeout Stop 等待 worker 退出的上限；0 表示默认 15s
	stopTimeout time.Duration
	// blockTimeout BLMOVE 等待下一条任务的时长；0 表示 2s
	blockTimeout time.Duration
	// processFn 测试注入，替代 IndexDocument
	processFn func(context.Context, IndexJob) error
}

func NewIndexQueue(cfg *config.Config, rdb *redis.Client, pipe *Pipeline, docRepo *repository.DocumentRepo) *IndexQueue {
	return &IndexQueue{
		rdb:        rdb,
		cfg:        cfg.RAG,
		pipe:       pipe,
		docRepo:    docRepo,
		queueKey:   cfg.RAG.IndexQueueKey,
		activeKey:  cfg.RAG.IndexActiveKey,
		dlqKey:     cfg.RAG.IndexDLQKey,
		dedupKey:   cfg.RAG.IndexDedupKey,
		lockPrefix: cfg.RAG.IndexLockKeyPrefix,
	}
}

// Enqueue 将文档加入索引队列；已在排队/执行中则跳过
func (q *IndexQueue) Enqueue(ctx context.Context, docID uint) error {
	if q == nil || docID == 0 {
		return nil
	}
	job := IndexJob{DocID: docID, Attempt: 0}
	raw, err := json.Marshal(job)
	if err != nil {
		return fmt.Errorf("marshal index job: %w", err)
	}
	member := strconv.FormatUint(uint64(docID), 10)

	// 先占去重位，落库构建记录后再入队，避免 worker 抢先补建第二条记录
	script := redis.NewScript(`
if redis.call('SADD', KEYS[1], ARGV[1]) == 0 then
  return 0
end
return 1
`)
	n, err := script.Run(ctx, q.rdb, []string{q.dedupKey}, member).Int()
	if err != nil {
		return fmt.Errorf("enqueue index job doc_id=%d: %w", docID, err)
	}
	if n == 0 {
		logger.S().Warnf("[rag] index queue skip duplicate doc_id=%d", docID)
		return nil
	}
	if q.docRepo != nil {
		if doc, derr := q.docRepo.GetByID(docID); derr != nil {
			logger.S().Errorf("[rag] index build record skipped doc_id=%d err=%v", docID, derr)
		} else if berr := q.docRepo.EnsureIndexBuild(doc); berr != nil {
			logger.S().Errorf("[rag] index build record failed doc_id=%d err=%v", docID, berr)
		}
	}
	if err := q.rdb.LPush(ctx, q.queueKey, string(raw)).Err(); err != nil {
		_ = q.rdb.SRem(ctx, q.dedupKey, member).Err()
		return fmt.Errorf("enqueue index job doc_id=%d: %w", docID, err)
	}
	logger.S().Infof("[rag] index queue enqueued doc_id=%d", docID)
	return nil
}

// Start 回灌在途任务、回收 DB pending/indexing，并启动 worker
func (q *IndexQueue) Start(ctx context.Context) error {
	if q == nil {
		return nil
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.started {
		return nil
	}

	if err := q.reclaimActive(ctx); err != nil {
		return fmt.Errorf("reclaim active index jobs: %w", err)
	}
	if err := q.rebuildDedup(ctx); err != nil {
		return fmt.Errorf("rebuild index dedup: %w", err)
	}
	if err := q.reclaimFromDB(ctx); err != nil {
		return fmt.Errorf("reclaim db index jobs: %w", err)
	}

	runCtx, cancel := context.WithCancel(ctx)
	q.cancel = cancel
	q.runCtx = runCtx
	workers := q.cfg.IndexWorkers
	if workers <= 0 {
		workers = 2
	}
	for i := 0; i < workers; i++ {
		q.wg.Add(1)
		go q.worker(runCtx, i)
	}
	q.wg.Add(1)
	go q.reaper(runCtx)
	q.started = true
	logger.S().Infof("[rag] index queue started workers=%d queue=%s", workers, q.queueKey)
	return nil
}

// Stop 停止 worker 并等待退出；在途任务留在 active，下次 Start 回灌
func (q *IndexQueue) Stop() {
	if q == nil {
		return
	}
	q.mu.Lock()
	if !q.started {
		q.mu.Unlock()
		return
	}
	cancel := q.cancel
	q.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if !waitGroupTimeout(&q.wg, q.waitStopTimeout()) {
		logger.S().Warnf("[rag] index queue stop timed out after %s; in-flight jobs stay in active and will reclaim on next start", q.waitStopTimeout())
	}

	q.mu.Lock()
	q.started = false
	q.cancel = nil
	q.runCtx = nil
	q.mu.Unlock()
	logger.S().Infof("[rag] index queue stopped")
}

func (q *IndexQueue) blockTimeoutOrDefault() time.Duration {
	if q != nil && q.blockTimeout > 0 {
		return q.blockTimeout
	}
	return 2 * time.Second
}

func (q *IndexQueue) waitStopTimeout() time.Duration {
	if q.stopTimeout > 0 {
		return q.stopTimeout
	}
	return 15 * time.Second
}

func waitGroupTimeout(wg *sync.WaitGroup, d time.Duration) bool {
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-done:
		return true
	case <-t.C:
		return false
	}
}

// reclaimActive 只把没有有效租约的在途任务搬回等待队列。
// 锁检查和搬走在同一段 Lua 里，多个实例同时扫也不会把同一条搬走两次。
func (q *IndexQueue) reclaimActive(ctx context.Context) error {
	items, err := q.rdb.LRange(ctx, q.activeKey, 0, -1).Result()
	if err != nil {
		return err
	}
	moved := 0
	for _, raw := range items {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		job, _ := parseIndexJob(raw)
		n, rerr := reclaimOneScript.Run(ctx, q.rdb, []string{q.activeKey, q.queueKey, q.lockKey(job.DocID)}, raw).Int()
		if rerr != nil {
			return rerr
		}
		if n == 1 {
			moved++
		}
	}
	if moved > 0 {
		logger.S().Infof("[rag] index queue reclaimed %d active job(s) to queue", moved)
	}
	return nil
}

func (q *IndexQueue) reaper(ctx context.Context) {
	defer q.wg.Done()
	interval := q.leaseTTL() / 2
	if interval < time.Second {
		interval = time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := q.reclaimActive(ctx); err != nil && ctx.Err() == nil {
				logger.S().Errorf("[rag] index queue reclaim err=%v", err)
			}
		}
	}
}

func (q *IndexQueue) rebuildDedup(ctx context.Context) error {
	for _, key := range []string{q.queueKey, q.activeKey} {
		items, err := q.rdb.LRange(ctx, key, 0, -1).Result()
		if err != nil {
			return err
		}
		for _, raw := range items {
			job, err := parseIndexJob(raw)
			if err != nil || job.DocID == 0 {
				continue
			}
			if err := q.rdb.SAdd(ctx, q.dedupKey, strconv.FormatUint(uint64(job.DocID), 10)).Err(); err != nil {
				return err
			}
		}
	}
	return nil
}

func (q *IndexQueue) reclaimFromDB(ctx context.Context) error {
	if q.docRepo == nil {
		return nil
	}
	ids, err := q.docRepo.ListIDsByStatuses(dbmodel.DocumentStatusPending, dbmodel.DocumentStatusIndexing)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := q.Enqueue(ctx, id); err != nil {
			logger.S().Errorf("[rag] index queue reclaim enqueue failed doc_id=%d err=%v", id, err)
		}
	}
	if len(ids) > 0 {
		logger.S().Infof("[rag] index queue db reclaim candidates=%d", len(ids))
	}
	return nil
}

func (q *IndexQueue) worker(ctx context.Context, id int) {
	defer q.wg.Done()
	logger.S().Infof("[rag] index worker-%d started", id)
	for {
		if ctx.Err() != nil {
			logger.S().Infof("[rag] index worker-%d stopping", id)
			return
		}

		raw, err := q.rdb.BLMove(ctx, q.queueKey, q.activeKey, "RIGHT", "LEFT", q.blockTimeoutOrDefault()).Result()
		if err == redis.Nil {
			continue
		}
		if err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
				logger.S().Infof("[rag] index worker-%d stopping", id)
				return
			}
			logger.S().Errorf("[rag] index worker-%d blmove err=%v", id, err)
			q.sleep(ctx, 500*time.Millisecond)
			continue
		}

		q.handleJob(ctx, raw)
	}
}

func (q *IndexQueue) handleJob(parent context.Context, raw string) {
	job, err := parseIndexJob(raw)
	if err != nil {
		logger.S().Errorf("[rag] index queue invalid job payload=%q err=%v", truncate(raw, 200), err)
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = q.rdb.LRem(cleanupCtx, q.activeKey, 1, raw).Err()
		cancel()
		return
	}

	if parent.Err() != nil {
		logger.S().Warnf("[rag] index queue interrupted doc_id=%d (left in active for reclaim)", job.DocID)
		return
	}

	stamped, err := q.stampNonce(parent, raw, &job)
	if err != nil {
		if !errors.Is(err, errPayloadGone) && parent.Err() == nil {
			logger.S().Errorf("[rag] index queue stamp nonce doc_id=%d err=%v", job.DocID, err)
		}
		return
	}
	raw = stamped

	token := uuid.NewString()
	owned, err := q.acquireLease(parent, job.DocID, token)
	if err != nil {
		if parent.Err() == nil {
			logger.S().Errorf("[rag] index queue acquire lease doc_id=%d err=%v", job.DocID, err)
		}
		return
	}
	if !owned {
		q.onLeaseBusy(parent, raw, job)
		return
	}

	timeout := time.Duration(q.cfg.IndexJobTimeoutMinutes) * time.Minute
	if timeout <= 0 {
		timeout = 10 * time.Minute
	}
	jobCtx, jobCancel := context.WithTimeout(parent, timeout)
	defer jobCancel()
	beatCtx, beatCancel := context.WithCancelCause(jobCtx)
	stopBeat := q.keepLease(beatCtx, beatCancel, job.DocID, token)
	defer stopBeat()
	err = q.process(beatCtx, job, token)
	stopBeat()
	lost := errors.Is(err, errLeaseLost) || errors.Is(context.Cause(beatCtx), errLeaseLost)
	parentDone := parent.Err() != nil
	if lost || parentDone {
		// 关停或丢掉租约：不进 DLQ、不标失败、不删锁。任务留在 active，等租约过期后再回灌。
		logger.S().Warnf("[rag] index queue interrupted doc_id=%d (left in active for reclaim)", job.DocID)
		return
	}
	if err != nil {
		q.onFailure(raw, job, token, err)
		return
	}
	q.onSuccess(raw, job, token)
}

func (q *IndexQueue) process(ctx context.Context, job IndexJob, token string) error {
	ctx = withIndexLease(ctx, q, job.DocID, token)
	if q.processFn != nil {
		return q.processFn(ctx, job)
	}
	_, err := q.docRepo.GetByID(job.DocID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			logger.S().Warnf("[rag] index queue skip missing doc_id=%d", job.DocID)
			return errDocGone
		}
		return err
	}
	return q.pipe.IndexDocument(ctx, job.DocID)
}

var errDocGone = errors.New("document gone")

// errLeaseLost 租约已不属于本次执行。调用方应留下 active 任务，不要标失败。
var errLeaseLost = errors.New("index lease lost")

var errPayloadGone = errors.New("index payload gone")

// 把 active 里的原 payload 换成带 nonce 的副本。只删一条，避免误伤另一份相同 JSON。
var stampNonceScript = redis.NewScript(`
local n = redis.call('LREM', KEYS[1], 1, ARGV[1])
if n == 0 then
  return 0
end
redis.call('LPUSH', KEYS[1], ARGV[2])
return 1
`)

// 锁还在则不动；否则把这一条从 active 搬回 queue。
var reclaimOneScript = redis.NewScript(`
if redis.call('EXISTS', KEYS[3]) == 1 then
  return 0
end
local n = redis.call('LREM', KEYS[1], 1, ARGV[1])
if n == 1 then
  redis.call('LPUSH', KEYS[2], ARGV[1])
  return 1
end
return 0
`)

var renewLeaseScript = redis.NewScript(`
if redis.call('GET', KEYS[1]) == ARGV[1] then
  return redis.call('PEXPIRE', KEYS[1], ARGV[2])
end
return 0
`)

var releaseLeaseScript = redis.NewScript(`
if redis.call('GET', KEYS[1]) == ARGV[1] then
  return redis.call('DEL', KEYS[1])
end
return 0
`)

// 同一 doc_id 在 queue 和 active 里多于一份时，只丢掉当前这一份。
var dropDuplicateScript = redis.NewScript(`
local function matches(raw, docID)
  local needle = '"doc_id":' .. docID
  local pos = 1
  while true do
    local s, e = string.find(raw, needle, pos, true)
    if not s then
      return false
    end
    local nxt = string.sub(raw, e + 1, e + 1)
    if nxt == ',' or nxt == '}' then
      return true
    end
    pos = e + 1
  end
end

local function countKey(key, docID)
  local n = 0
  local items = redis.call('LRANGE', key, 0, -1)
  for _, raw in ipairs(items) do
    if matches(raw, docID) then
      n = n + 1
    end
  end
  return n
end

local docID = ARGV[2]
local n = countKey(KEYS[1], docID) + countKey(KEYS[2], docID)
if n > 1 then
  return redis.call('LREM', KEYS[1], 1, ARGV[1])
end
return 0
`)

type indexLease struct {
	q     *IndexQueue
	docID uint
	token string
}

type indexLeaseCtxKey struct{}

func withIndexLease(ctx context.Context, q *IndexQueue, docID uint, token string) context.Context {
	return context.WithValue(ctx, indexLeaseCtxKey{}, indexLease{q: q, docID: docID, token: token})
}

// ensureIndexLease 没有租约信息时直接通过。token 对不上则返回 errLeaseLost。
func ensureIndexLease(ctx context.Context) error {
	if errors.Is(context.Cause(ctx), errLeaseLost) {
		return errLeaseLost
	}
	v, ok := ctx.Value(indexLeaseCtxKey{}).(indexLease)
	if !ok || v.q == nil || v.token == "" {
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	owned, err := v.q.ownsLease(ctx, v.docID, v.token)
	if err != nil {
		return err
	}
	if !owned {
		return errLeaseLost
	}
	return nil
}

func (q *IndexQueue) leaseTTL() time.Duration {
	sec := q.cfg.IndexLockTTLSeconds
	if sec <= 0 {
		sec = 30
	}
	return time.Duration(sec) * time.Second
}

func (q *IndexQueue) lockKey(docID uint) string {
	prefix := q.lockPrefix
	if prefix == "" {
		prefix = "kb:index:lock:"
	}
	return prefix + strconv.FormatUint(uint64(docID), 10)
}

func (q *IndexQueue) stampNonce(ctx context.Context, raw string, job *IndexJob) (string, error) {
	job.Nonce = uuid.NewString()
	stamped, err := json.Marshal(job)
	if err != nil {
		return "", err
	}
	n, err := stampNonceScript.Run(ctx, q.rdb, []string{q.activeKey}, raw, string(stamped)).Int()
	if err != nil {
		return "", err
	}
	if n == 0 {
		logger.S().Warnf("[rag] index queue payload missing doc_id=%d", job.DocID)
		return "", errPayloadGone
	}
	return string(stamped), nil
}

func (q *IndexQueue) acquireLease(ctx context.Context, docID uint, token string) (bool, error) {
	return q.rdb.SetNX(ctx, q.lockKey(docID), token, q.leaseTTL()).Result()
}

func (q *IndexQueue) ownsLease(ctx context.Context, docID uint, token string) (bool, error) {
	val, err := q.rdb.Get(ctx, q.lockKey(docID)).Result()
	if errors.Is(err, redis.Nil) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return val == token, nil
}

func (q *IndexQueue) renewLease(ctx context.Context, docID uint, token string) (bool, error) {
	ms := strconv.FormatInt(q.leaseTTL().Milliseconds(), 10)
	n, err := renewLeaseScript.Run(ctx, q.rdb, []string{q.lockKey(docID)}, token, ms).Int()
	if err != nil {
		return false, err
	}
	return n == 1, nil
}

func (q *IndexQueue) releaseLease(docID uint, token string) {
	if q == nil || q.rdb == nil || docID == 0 || token == "" {
		return
	}
	ctx, cancel := q.redisOpCtx()
	defer cancel()
	if err := releaseLeaseScript.Run(ctx, q.rdb, []string{q.lockKey(docID)}, token).Err(); err != nil {
		logger.S().Errorf("[rag] index queue release lease doc_id=%d err=%v", docID, err)
	}
}

func (q *IndexQueue) keepLease(ctx context.Context, cancel context.CancelCauseFunc, docID uint, token string) func() {
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		interval := q.leaseTTL() / 3
		if interval <= 0 {
			interval = time.Second
		}
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
				ok, err := q.renewLease(ctx, docID, token)
				select {
				case <-stop:
					return
				case <-ctx.Done():
					return
				default:
				}
				if err != nil || !ok {
					logger.S().Warnf("[rag] index queue lease lost doc_id=%d err=%v", docID, err)
					cancel(errLeaseLost)
					return
				}
			}
		}
	}()
	var once sync.Once
	return func() {
		once.Do(func() {
			close(stop)
			<-done
		})
	}
}

func (q *IndexQueue) onLeaseBusy(ctx context.Context, raw string, job IndexJob) {
	dropped, err := q.dropDuplicate(ctx, raw, job.DocID)
	if err != nil {
		logger.S().Errorf("[rag] index queue drop duplicate doc_id=%d err=%v", job.DocID, err)
		return
	}
	if dropped {
		logger.S().Infof("[rag] index queue drop duplicate doc_id=%d", job.DocID)
		return
	}
	logger.S().Infof("[rag] index queue leave active doc_id=%d lease held", job.DocID)
}

func (q *IndexQueue) dropDuplicate(ctx context.Context, raw string, docID uint) (bool, error) {
	n, err := dropDuplicateScript.Run(ctx, q.rdb, []string{q.activeKey, q.queueKey}, raw, strconv.FormatUint(uint64(docID), 10)).Int()
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

func (q *IndexQueue) redisOpCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 5*time.Second)
}

func (q *IndexQueue) onSuccess(raw string, job IndexJob, token string) {
	ctx, cancel := q.redisOpCtx()
	defer cancel()
	// 先离开 active（租约还在，回收不会搬走），再放锁，最后去掉去重位。
	// 去重位若先去掉，新的入队会在旧锁仍在时被当成副本丢掉。
	_ = q.rdb.LRem(ctx, q.activeKey, 1, raw).Err()
	q.releaseLease(job.DocID, token)
	_ = q.rdb.SRem(ctx, q.dedupKey, strconv.FormatUint(uint64(job.DocID), 10)).Err()
	q.finishIndexBuild(job.DocID, dbmodel.DocumentStatusReady, "")
	logger.S().Infof("[rag] index queue done doc_id=%d attempt=%d", job.DocID, job.Attempt)
}

func (q *IndexQueue) onFailure(raw string, job IndexJob, token string, err error) {
	ctx, cancel := q.redisOpCtx()
	_ = q.rdb.LRem(ctx, q.activeKey, 1, raw).Err()
	q.releaseLease(job.DocID, token)
	member := strconv.FormatUint(uint64(job.DocID), 10)

	if errors.Is(err, errDocGone) {
		_ = q.rdb.SRem(ctx, q.dedupKey, member).Err()
		cancel()
		return
	}

	if !isRetryableIndexErr(err) {
		logger.S().Errorf("[rag] index queue permanent fail doc_id=%d attempt=%d err=%v", job.DocID, job.Attempt, err)
		q.deadLetter(ctx, cancel, member, job, err)
		return
	}

	maxRetries := q.cfg.IndexMaxRetries
	if maxRetries < 0 {
		maxRetries = 0
	}
	if job.Attempt < maxRetries {
		_ = q.docRepo.UpdateStatus(job.DocID, dbmodel.DocumentStatusPending, 0, err.Error())
		_ = q.docRepo.NoteIndexBuildError(job.DocID, err.Error())
		retry := IndexJob{DocID: job.DocID, Attempt: job.Attempt + 1, Error: err.Error()}
		payload, merr := json.Marshal(retry)
		if merr != nil {
			logger.S().Errorf("[rag] index queue marshal retry failed doc_id=%d err=%v", job.DocID, merr)
			q.finishIndexBuild(job.DocID, dbmodel.DocumentStatusFailed, err.Error())
			_ = q.rdb.SRem(ctx, q.dedupKey, member).Err()
			cancel()
			return
		}
		cancel()
		backoff := indexRetryBackoff(retry.Attempt, q.cfg.IndexRetryBackoffSeconds)
		logger.S().Warnf("[rag] index queue retry doc_id=%d attempt=%d/%d backoff=%s err=%v",
			job.DocID, retry.Attempt, maxRetries, backoff, err)
		q.waitRetryBackoff(backoff)
		pushCtx, pushCancel := q.redisOpCtx()
		defer pushCancel()
		if perr := q.rdb.LPush(pushCtx, q.queueKey, string(payload)).Err(); perr != nil {
			logger.S().Errorf("[rag] index queue requeue failed doc_id=%d err=%v", job.DocID, perr)
			q.finishIndexBuild(job.DocID, dbmodel.DocumentStatusFailed, err.Error())
			_ = q.rdb.SRem(pushCtx, q.dedupKey, member).Err()
			return
		}
		return
	}

	q.deadLetter(ctx, cancel, member, job, err)
}

func (q *IndexQueue) finishIndexBuild(docID uint, status dbmodel.DocumentStatus, errMsg string) {
	if q == nil || q.docRepo == nil || docID == 0 {
		return
	}
	if err := q.docRepo.FinishIndexBuild(docID, status, errMsg); err != nil {
		logger.S().Errorf("[rag] finish index build doc_id=%d err=%v", docID, err)
	}
}

func (q *IndexQueue) deadLetter(ctx context.Context, cancel context.CancelFunc, member string, job IndexJob, err error) {
	msg := ""
	if err != nil {
		msg = err.Error()
	}
	if err == nil || !errors.Is(err, context.Canceled) {
		q.finishIndexBuild(job.DocID, dbmodel.DocumentStatusFailed, msg)
	}
	dlqJob := IndexJob{DocID: job.DocID, Attempt: job.Attempt, Error: msg}
	if payload, merr := json.Marshal(dlqJob); merr == nil {
		_ = q.rdb.LPush(ctx, q.dlqKey, string(payload)).Err()
	}
	_ = q.rdb.SRem(ctx, q.dedupKey, member).Err()
	cancel()
	logger.S().Errorf("[rag] index queue dead-letter doc_id=%d attempt=%d err=%v", job.DocID, job.Attempt, err)
}

type permanentIndexError interface {
	Permanent() bool
}

func isPermanentErr(err error) bool {
	if parser.IsPermanent(err) {
		return true
	}
	var marked permanentIndexError
	return errors.As(err, &marked) && marked.Permanent()
}

func isRetryableIndexErr(err error) bool {
	if err == nil || errors.Is(err, errDocGone) {
		return false
	}
	if isPermanentErr(err) {
		return false
	}
	msg := strings.ToLower(err.Error())
	switch {
	case strings.Contains(msg, "parse file:"):
		return false
	case strings.Contains(msg, "split document:"):
		return false
	default:
		return true
	}
}

func (q *IndexQueue) waitRetryBackoff(d time.Duration) {
	q.mu.Lock()
	runCtx := q.runCtx
	q.mu.Unlock()
	if runCtx == nil {
		q.sleep(context.Background(), d)
		return
	}
	q.sleep(runCtx, d)
}

func (q *IndexQueue) sleep(ctx context.Context, d time.Duration) {
	if d <= 0 {
		return
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}

func indexRetryBackoff(attempt, baseSeconds int) time.Duration {
	if baseSeconds <= 0 {
		baseSeconds = 5
	}
	shift := attempt - 1
	if shift < 0 {
		shift = 0
	}
	if shift > 5 {
		shift = 5
	}
	return time.Duration(baseSeconds<<shift) * time.Second
}

func parseIndexJob(raw string) (IndexJob, error) {
	var job IndexJob
	if err := json.Unmarshal([]byte(raw), &job); err != nil {
		return IndexJob{}, err
	}
	if job.DocID == 0 {
		return IndexJob{}, fmt.Errorf("missing doc_id")
	}
	return job, nil
}
