package siliconflow

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"go.uber.org/zap"

	"github.com/kelvins-io/eino-repository-rag/internal/logger"
)

const (
	plazaBodyLimit = 8 << 20
	plazaUserAgent = "eino-repository-rag"
)

var (
	// ErrUnavailable 广场拉取失败且本地还没有可用列表。
	ErrUnavailable = errors.New("模型列表暂不可用，请稍后重试")

	errPlazaUnparsed = errors.New("模型广场页面未包含模型列表")
	errNoQAModels    = errors.New("模型广场没有同时支持标准问答和 Agent 的免费模型")
)

// Snapshot 当前缓存的可选模型。
type Snapshot struct {
	Models    []Model `json:"models"`
	FetchedAt string  `json:"fetched_at,omitempty"`
}

// Catalog 缓存硅基流动模型广场中可用于问答的免费模型，并在每天北京时间 0 点刷新。
type Catalog struct {
	url     string
	client  *http.Client
	now     func() time.Time
	refresh func(ctx context.Context, url string) ([]Model, error)

	mu        sync.Mutex
	models    []Model
	byID      map[string]struct{}
	fetchedAt time.Time
}

func NewCatalog(url string, timeout time.Duration) *Catalog {
	if strings.TrimSpace(url) == "" {
		url = DefaultPlazaURL
	}
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	c := &Catalog{
		url: strings.TrimSpace(url),
		client: &http.Client{
			Timeout: timeout,
		},
		now: time.Now,
	}
	c.refresh = c.fetch
	return c
}

// Run 启动时拉取一次，之后每个北京时间 0 点再拉取。失败时保留上一份列表。
func (c *Catalog) Run(ctx context.Context) {
	if c == nil {
		return
	}
	c.refreshAndLog(ctx)
	for {
		wait := time.Until(nextMidnight(c.now(), beijingLocation()))
		if wait <= 0 {
			wait = time.Minute
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
			c.refreshAndLog(ctx)
		}
	}
}

func (c *Catalog) refreshAndLog(ctx context.Context) {
	if err := c.Refresh(ctx); err != nil {
		logger.L().Warn("refresh siliconflow chat models failed", zap.Error(err))
		return
	}
	snap := c.Snapshot()
	logger.L().Info("siliconflow chat models refreshed",
		zap.Int("count", len(snap.Models)),
		zap.String("fetched_at", snap.FetchedAt),
	)
}

// Refresh 立即拉取并替换缓存。拉取或解析失败时不改已有缓存。
func (c *Catalog) Refresh(ctx context.Context) error {
	if c == nil {
		return ErrUnavailable
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	fetch := c.refresh
	if fetch == nil {
		fetch = c.fetch
	}
	models, err := fetch(ctx, c.url)
	if err != nil {
		return err
	}
	byID := make(map[string]struct{}, len(models))
	copied := make([]Model, len(models))
	copy(copied, models)
	for _, model := range copied {
		byID[model.ID] = struct{}{}
	}
	c.models = copied
	c.byID = byID
	c.fetchedAt = c.now()
	return nil
}

// List 在尚无缓存时先拉取，再返回当前列表。
func (c *Catalog) List(ctx context.Context) (Snapshot, error) {
	if c == nil {
		return Snapshot{}, ErrUnavailable
	}
	if err := c.ensure(ctx); err != nil {
		return Snapshot{}, err
	}
	return c.Snapshot(), nil
}

// Snapshot 返回当前缓存。未成功拉取过时 Models 为空。
func (c *Catalog) Snapshot() Snapshot {
	if c == nil {
		return Snapshot{Models: []Model{}}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.snapshotLocked()
}

func (c *Catalog) snapshotLocked() Snapshot {
	out := make([]Model, len(c.models))
	copy(out, c.models)
	snap := Snapshot{Models: out}
	if !c.fetchedAt.IsZero() {
		snap.FetchedAt = c.fetchedAt.In(beijingLocation()).Format(time.RFC3339)
	}
	if snap.Models == nil {
		snap.Models = []Model{}
	}
	return snap
}

// Allows 报告模型 id 是否在当前免费问答列表中。
func (c *Catalog) Allows(id string) bool {
	if c == nil {
		return false
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	_, ok := c.byID[id]
	return ok
}

// Check 校验请求里的模型。空字符串表示沿用配置中的默认对话模型。
func (c *Catalog) Check(ctx context.Context, id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil
	}
	if c == nil {
		return ErrUnavailable
	}
	if err := c.ensure(ctx); err != nil {
		return err
	}
	if !c.Allows(id) {
		return fmt.Errorf("无效的对话模型")
	}
	return nil
}

func (c *Catalog) ensure(ctx context.Context) error {
	c.mu.Lock()
	ready := !c.fetchedAt.IsZero()
	c.mu.Unlock()
	if ready {
		return nil
	}
	if err := c.Refresh(ctx); err != nil {
		c.mu.Lock()
		ready = !c.fetchedAt.IsZero()
		c.mu.Unlock()
		if ready {
			return nil
		}
		if errors.Is(err, ErrUnavailable) {
			return err
		}
		return fmt.Errorf("%w", ErrUnavailable)
	}
	return nil
}

func (c *Catalog) fetch(ctx context.Context, url string) ([]Model, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", plazaUserAgent)
	req.Header.Set("Accept", "text/html,application/json")
	client := c.client
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, plazaBodyLimit))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("模型广场返回 HTTP %d", resp.StatusCode)
	}
	models, err := ParseQAModels(string(body))
	if err != nil {
		return nil, err
	}
	return models, nil
}

func beijingLocation() *time.Location {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return time.FixedZone("CST", 8*60*60)
	}
	return loc
}

// nextMidnight 返回 now 之后的下一个北京时间 0 点。
func nextMidnight(now time.Time, loc *time.Location) time.Time {
	if loc == nil {
		loc = beijingLocation()
	}
	local := now.In(loc)
	start := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc)
	return start.Add(24 * time.Hour)
}
