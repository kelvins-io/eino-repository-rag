package rag

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"

	"github.com/kelvins-io/eino-repository-rag/internal/config"
)

func testIndexQueue(t *testing.T, mr *miniredis.Miniredis) *IndexQueue {
	t.Helper()
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	cfg := &config.Config{}
	cfg.RAG.IndexQueueKey = "kb:index:queue"
	cfg.RAG.IndexActiveKey = "kb:index:active"
	cfg.RAG.IndexDLQKey = "kb:index:dlq"
	cfg.RAG.IndexDedupKey = "kb:index:queued"
	cfg.RAG.IndexLockKeyPrefix = "kb:index:lock:"
	cfg.RAG.IndexLockTTLSeconds = 30
	cfg.RAG.IndexWorkers = 1
	cfg.RAG.IndexJobTimeoutMinutes = 1
	cfg.RAG.IndexMaxRetries = 3
	cfg.RAG.IndexRetryBackoffSeconds = 1
	q := NewIndexQueue(cfg, rdb, nil, nil)
	q.blockTimeout = 100 * time.Millisecond
	return q
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("condition not met before timeout")
}

func TestTwoQueuesIndexDocOnce(t *testing.T) {
	mr := miniredis.RunT(t)
	q1 := testIndexQueue(t, mr)
	q2 := testIndexQueue(t, mr)
	release := make(chan struct{})
	var closeRelease sync.Once
	closeOnce := func() { closeRelease.Do(func() { close(release) }) }
	t.Cleanup(func() {
		q1.Stop()
		q2.Stop()
	})
	t.Cleanup(closeOnce)

	var n atomic.Int32
	entered := make(chan struct{})
	var once sync.Once
	fn := func(ctx context.Context, job IndexJob) error {
		if err := ensureIndexLease(ctx); err != nil {
			return err
		}
		n.Add(1)
		once.Do(func() { close(entered) })
		<-release
		return nil
	}
	q1.processFn = fn
	q2.processFn = fn

	ctx := context.Background()
	if err := q1.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if err := q2.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if err := q1.Enqueue(ctx, 8); err != nil {
		t.Fatal(err)
	}

	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("index did not start")
	}
	if err := q2.reclaimActive(ctx); err != nil {
		t.Fatal(err)
	}
	if n.Load() != 1 {
		t.Fatalf("calls=%d", n.Load())
	}
	if got, err := q1.rdb.LLen(ctx, q1.queueKey).Result(); err != nil || got != 0 {
		t.Fatalf("queue len=%d err=%v", got, err)
	}
	if got, err := q1.rdb.LLen(ctx, q1.activeKey).Result(); err != nil || got != 1 {
		t.Fatalf("active len=%d err=%v", got, err)
	}
	closeOnce()
	waitFor(t, func() bool {
		qn, _ := q1.rdb.LLen(ctx, q1.queueKey).Result()
		an, _ := q1.rdb.LLen(ctx, q1.activeKey).Result()
		ok, _ := q1.rdb.SIsMember(ctx, q1.dedupKey, "8").Result()
		return n.Load() == 1 && qn == 0 && an == 0 && !ok
	})
}

func TestReclaimSkipsLiveLease(t *testing.T) {
	mr := miniredis.RunT(t)
	q1 := testIndexQueue(t, mr)
	q2 := testIndexQueue(t, mr)
	ctx := context.Background()
	raw := `{"doc_id":4,"attempt":0}`
	if err := q1.rdb.LPush(ctx, q1.activeKey, raw).Err(); err != nil {
		t.Fatal(err)
	}
	if err := q1.rdb.SetNX(ctx, q1.lockKey(4), "owner", time.Minute).Err(); err != nil {
		t.Fatal(err)
	}
	if err := q1.reclaimActive(ctx); err != nil {
		t.Fatal(err)
	}
	if err := q2.reclaimActive(ctx); err != nil {
		t.Fatal(err)
	}
	if got, _ := q1.rdb.LLen(ctx, q1.activeKey).Result(); got != 1 {
		t.Fatalf("active=%d", got)
	}
	if got, _ := q1.rdb.LLen(ctx, q1.queueKey).Result(); got != 0 {
		t.Fatalf("queue=%d", got)
	}
}

func TestReclaimExpiredLeaseOnce(t *testing.T) {
	mr := miniredis.RunT(t)
	q1 := testIndexQueue(t, mr)
	q2 := testIndexQueue(t, mr)
	ctx := context.Background()
	raw := `{"doc_id":7,"attempt":0}`
	if err := q1.rdb.LPush(ctx, q1.activeKey, raw).Err(); err != nil {
		t.Fatal(err)
	}
	if err := q1.rdb.SetNX(ctx, q1.lockKey(7), "dead", time.Second).Err(); err != nil {
		t.Fatal(err)
	}
	if err := q1.reclaimActive(ctx); err != nil {
		t.Fatal(err)
	}
	if got, _ := q1.rdb.LLen(ctx, q1.activeKey).Result(); got != 1 {
		t.Fatalf("active before expiry=%d", got)
	}
	mr.FastForward(2 * time.Second)

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		if err := q1.reclaimActive(ctx); err != nil {
			t.Errorf("reclaim q1: %v", err)
		}
	}()
	go func() {
		defer wg.Done()
		if err := q2.reclaimActive(ctx); err != nil {
			t.Errorf("reclaim q2: %v", err)
		}
	}()
	wg.Wait()
	if got, _ := q1.rdb.LLen(ctx, q1.queueKey).Result(); got != 1 {
		t.Fatalf("queue=%d", got)
	}
	if got, _ := q1.rdb.LLen(ctx, q1.activeKey).Result(); got != 0 {
		t.Fatalf("active=%d", got)
	}

	var n atomic.Int32
	fn := func(context.Context, IndexJob) error {
		n.Add(1)
		return nil
	}
	q1.processFn = fn
	q2.processFn = fn
	t.Cleanup(func() {
		q1.Stop()
		q2.Stop()
	})
	if err := q1.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if err := q2.Start(ctx); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return n.Load() == 1 })
	time.Sleep(150 * time.Millisecond)
	if n.Load() != 1 {
		t.Fatalf("calls=%d", n.Load())
	}
}

func TestRebuildDedupKeepsQueueAndExtraMember(t *testing.T) {
	mr := miniredis.RunT(t)
	q1 := testIndexQueue(t, mr)
	q2 := testIndexQueue(t, mr)
	ctx := context.Background()
	if err := q1.rdb.SAdd(ctx, q1.dedupKey, "99", "1").Err(); err != nil {
		t.Fatal(err)
	}
	raw := `{"doc_id":1,"attempt":0}`
	if err := q1.rdb.LPush(ctx, q1.queueKey, raw).Err(); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		if err := q1.rebuildDedup(ctx); err != nil {
			t.Errorf("rebuild q1: %v", err)
		}
	}()
	go func() {
		defer wg.Done()
		if err := q2.rebuildDedup(ctx); err != nil {
			t.Errorf("rebuild q2: %v", err)
		}
	}()
	wg.Wait()
	if got, _ := q1.rdb.LLen(ctx, q1.queueKey).Result(); got != 1 {
		t.Fatalf("queue=%d", got)
	}
	if ok, _ := q1.rdb.SIsMember(ctx, q1.dedupKey, "99").Result(); !ok {
		t.Fatal("extra dedup member was deleted")
	}
	if ok, _ := q1.rdb.SIsMember(ctx, q1.dedupKey, "1").Result(); !ok {
		t.Fatal("queued doc missing from dedup")
	}

	wg.Add(2)
	go func() {
		defer wg.Done()
		_ = q1.Enqueue(ctx, 1)
	}()
	go func() {
		defer wg.Done()
		_ = q2.Enqueue(ctx, 1)
	}()
	wg.Wait()
	if got, _ := q1.rdb.LLen(ctx, q1.queueKey).Result(); got != 1 {
		t.Fatalf("queue after enqueue=%d", got)
	}
}

func TestDropDuplicateLeavesSingleCopy(t *testing.T) {
	mr := miniredis.RunT(t)
	q := testIndexQueue(t, mr)
	ctx := context.Background()
	a := `{"doc_id":1,"attempt":0,"nonce":"a"}`
	b := `{"doc_id":1,"attempt":0,"nonce":"b"}`
	other := `{"doc_id":12,"attempt":0,"nonce":"c"}`
	if err := q.rdb.LPush(ctx, q.activeKey, a, b, other).Err(); err != nil {
		t.Fatal(err)
	}
	if err := q.rdb.SetNX(ctx, q.lockKey(1), "owner", time.Minute).Err(); err != nil {
		t.Fatal(err)
	}
	dropped, err := q.dropDuplicate(ctx, a, 1)
	if err != nil {
		t.Fatal(err)
	}
	if !dropped {
		t.Fatal("expected duplicate to be dropped")
	}
	left, err := q.rdb.LRange(ctx, q.activeKey, 0, -1).Result()
	if err != nil {
		t.Fatal(err)
	}
	if len(left) != 2 {
		t.Fatalf("active=%v", left)
	}
	seen := map[string]bool{}
	for _, raw := range left {
		seen[raw] = true
	}
	if seen[a] || !seen[b] || !seen[other] {
		t.Fatalf("active=%v", left)
	}

	only := `{"doc_id":5,"attempt":0,"nonce":"only"}`
	if err := q.rdb.LPush(ctx, q.activeKey, only).Err(); err != nil {
		t.Fatal(err)
	}
	if err := q.rdb.SetNX(ctx, q.lockKey(5), "owner", time.Minute).Err(); err != nil {
		t.Fatal(err)
	}
	dropped, err = q.dropDuplicate(ctx, only, 5)
	if err != nil {
		t.Fatal(err)
	}
	if dropped {
		t.Fatal("only copy should stay in active")
	}
	found := false
	left, _ = q.rdb.LRange(ctx, q.activeKey, 0, -1).Result()
	for _, raw := range left {
		if raw == only {
			found = true
		}
	}
	if !found {
		t.Fatalf("only copy missing: %v", left)
	}
}

func TestReleaseAndRenewLeaseToken(t *testing.T) {
	mr := miniredis.RunT(t)
	q := testIndexQueue(t, mr)
	ctx := context.Background()
	ok, err := q.acquireLease(ctx, 3, "token-a")
	if err != nil || !ok {
		t.Fatalf("acquire ok=%v err=%v", ok, err)
	}
	mr.FastForward(10 * time.Second)
	before := mr.TTL(q.lockKey(3))
	renewed, err := q.renewLease(ctx, 3, "token-a")
	if err != nil || !renewed {
		t.Fatalf("renew ok=%v err=%v", renewed, err)
	}
	after := mr.TTL(q.lockKey(3))
	if after <= before {
		t.Fatalf("ttl before=%s after=%s", before, after)
	}
	if ok, err := q.renewLease(ctx, 3, "token-b"); err != nil || ok {
		t.Fatalf("foreign renew ok=%v err=%v", ok, err)
	}
	q.releaseLease(3, "token-b")
	if got, _ := q.rdb.Get(ctx, q.lockKey(3)).Result(); got != "token-a" {
		t.Fatalf("lock=%q", got)
	}
	q.releaseLease(3, "token-a")
	if _, err := q.rdb.Get(ctx, q.lockKey(3)).Result(); err != redis.Nil {
		t.Fatalf("lock still present err=%v", err)
	}
}

func TestGuardIndexLeaseMismatch(t *testing.T) {
	mr := miniredis.RunT(t)
	q := testIndexQueue(t, mr)
	ctx := context.Background()
	if err := q.rdb.SetNX(ctx, q.lockKey(4), "token-b", time.Minute).Err(); err != nil {
		t.Fatal(err)
	}
	p := &Pipeline{}
	err := p.guardIndexLease(withIndexLease(ctx, q, 4, "token-a"), 4)
	if err != errLeaseLost {
		t.Fatalf("err=%v", err)
	}
	if err := p.guardIndexLease(withIndexLease(ctx, q, 4, "token-b"), 4); err != nil {
		t.Fatal(err)
	}
	if err := p.guardIndexLease(ctx, 4); err != nil {
		t.Fatal(err)
	}
}

func TestLeaseLossLeavesActive(t *testing.T) {
	mr := miniredis.RunT(t)
	q := testIndexQueue(t, mr)
	q.cfg.IndexLockTTLSeconds = 1
	ctx := context.Background()
	var n atomic.Int32
	lost := make(chan struct{})
	var once sync.Once
	q.processFn = func(jobCtx context.Context, job IndexJob) error {
		n.Add(1)
		if err := q.rdb.Del(context.Background(), q.lockKey(job.DocID)).Err(); err != nil {
			return err
		}
		<-jobCtx.Done()
		once.Do(func() { close(lost) })
		return jobCtx.Err()
	}
	t.Cleanup(q.Stop)
	if err := q.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if err := q.Enqueue(ctx, 9); err != nil {
		t.Fatal(err)
	}
	select {
	case <-lost:
	case <-time.After(3 * time.Second):
		t.Fatal("lease was not lost")
	}
	q.Stop()
	if n.Load() != 1 {
		t.Fatalf("calls=%d", n.Load())
	}
	if got, _ := q.rdb.LLen(ctx, q.activeKey).Result(); got != 1 {
		t.Fatalf("active=%d", got)
	}
	if got, _ := q.rdb.LLen(ctx, q.queueKey).Result(); got != 0 {
		t.Fatalf("queue=%d", got)
	}
	if ok, _ := q.rdb.SIsMember(ctx, q.dedupKey, "9").Result(); !ok {
		t.Fatal("dedup cleared after lease loss")
	}
}
