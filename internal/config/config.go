package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

type Config struct {
	Server      ServerConfig      `yaml:"server"`
	Log         LogConfig         `yaml:"log"`
	JWT         JWTConfig         `yaml:"jwt"`
	Postgres    PostgresConfig    `yaml:"postgres"`
	Redis       RedisConfig       `yaml:"redis"`
	VectorIndex VectorIndexConfig `yaml:"vector_index"`
	Milvus      MilvusConfig      `yaml:"milvus"`
	Chat        ChatConfig        `yaml:"chat"`
	Embedding   EmbeddingConfig   `yaml:"embedding"`
	RAG         RAGConfig         `yaml:"rag"`
	Rerank      RerankConfig      `yaml:"rerank"`
	ASR         ASRConfig         `yaml:"asr"`
	TTS         TTSConfig         `yaml:"tts"`
	Memory      MemoryConfig      `yaml:"memory"`
	Agent       AgentConfig       `yaml:"agent"`
	Sync        SyncConfig        `yaml:"sync"`
	MCP         MCPConfig         `yaml:"mcp"`
}

// MCPConfig Model Context Protocol 入口（HTTP /mcp；stdio 见 cmd/mcp）。
type MCPConfig struct {
	// Enabled 为 nil 时默认开启 HTTP /mcp；显式 false 关闭。
	Enabled *bool `yaml:"enabled"`
}

// IsEnabled 返回是否挂载 HTTP MCP。
func (c MCPConfig) IsEnabled() bool {
	if c.Enabled == nil {
		return true
	}
	return *c.Enabled
}

// SyncConfig 链接文档增量同步（Cron + Webhook）
type SyncConfig struct {
	// Enabled 为 false 时不启动 Cron；手动 sync / Webhook 仍可用（Webhook 需配置 secret）
	Enabled bool `yaml:"enabled"`
	// IntervalMinutes Cron 轮询间隔；0 表示默认 30
	IntervalMinutes int `yaml:"interval_minutes"`
	// BatchSize 每轮最多探测文档数；0 表示默认 20
	BatchSize int `yaml:"batch_size"`
	// WebhookSecret HMAC-SHA256 密钥；空则 Webhook 路由返回 503。可用 SYNC_WEBHOOK_SECRET 覆盖
	WebhookSecret string `yaml:"webhook_secret"`
	// InflightTTLSeconds 同一文档同步去重 TTL；0 表示默认 60
	InflightTTLSeconds int `yaml:"inflight_ttl_seconds"`
}

// AgentConfig ReAct Agent 问答（多步检索）
type AgentConfig struct {
	// Enabled 为 true 时注册 POST /api/v1/chat/agent
	Enabled bool `yaml:"enabled"`
	// MaxSteps 约等于允许的「模型+工具」轮次上限；内部映射为 compose MaxRunSteps = MaxSteps*3
	MaxSteps int `yaml:"max_steps"`
	// ToolTopK knowledge_retrieve 每次召回条数；0 表示使用 rag.top_k
	ToolTopK int `yaml:"tool_top_k"`
}

// JWTConfig 登录签发配置
type JWTConfig struct {
	// Secret HS256 签名密钥；生产环境务必通过 JWT_SECRET 覆盖
	Secret string `yaml:"secret"`
	// ExpireHours token 有效期（小时）
	ExpireHours int `yaml:"expire_hours"`
	// Issuer 签发者标识
	Issuer string `yaml:"issuer"`
}

// LogConfig zap 日志配置
type LogConfig struct {
	// Level: debug | info | warn | error
	Level string `yaml:"level"`
	// Encoding: json | console
	Encoding string `yaml:"encoding"`
	// OutputPaths 输出路径，如 stdout / 文件路径。文件会按本地日期轮转。
	OutputPaths []string `yaml:"output_paths"`
	// ErrorOutputPaths 错误输出路径
	ErrorOutputPaths []string `yaml:"error_output_paths"`
	// RotateDaily 文件输出是否按本地日期轮转；nil 表示默认开启。stdout/stderr 不轮转。
	RotateDaily *bool `yaml:"rotate_daily"`
	// MaxAgeDays 归档保留天数。0 表示默认 30 天；负数表示不删除过期归档。
	MaxAgeDays int `yaml:"max_age_days"`
}

// VectorIndexProvider 向量索引后端
const (
	VectorIndexRedis      = "redis"
	VectorIndexMilvusLite = "milvus_lite"
)

type VectorIndexConfig struct {
	// Provider: redis | milvus_lite
	Provider string `yaml:"provider"`
}

type MilvusConfig struct {
	// Address Milvus Lite / Standalone gRPC 地址，默认 localhost:19530
	Address    string `yaml:"address"`
	Username   string `yaml:"username"`
	Password   string `yaml:"password"`
	Collection string `yaml:"collection"`
	// MetricType: COSINE | L2 | IP
	MetricType string `yaml:"metric_type"`
	// Dimension 向量维度，应与 embedding.dimensions 一致；为 0 时回退 embedding.dimensions
	Dimension int `yaml:"dimension"`
	// ConnectTimeoutSeconds gRPC 建连超时；0 表示 10s
	ConnectTimeoutSeconds int `yaml:"connect_timeout_seconds"`
	// InitTimeoutSeconds 创建 Indexer/Retriever（含 LoadCollection）超时；0 表示 60s
	InitTimeoutSeconds int `yaml:"init_timeout_seconds"`
}

type ServerConfig struct {
	Addr string `yaml:"addr"`
	Mode string `yaml:"mode"`
}

type PostgresConfig struct {
	Host     string `yaml:"host"`
	Port     int    `yaml:"port"`
	User     string `yaml:"user"`
	Password string `yaml:"password"`
	DBName   string `yaml:"dbname"`
	SSLMode  string `yaml:"sslmode"`
	// ConnectTimeoutSeconds 建连超时（DSN connect_timeout）；0 表示 10s
	ConnectTimeoutSeconds int `yaml:"connect_timeout_seconds"`
}

func (c PostgresConfig) DSN() string {
	timeout := c.ConnectTimeoutSeconds
	if timeout <= 0 {
		timeout = 10
	}
	return fmt.Sprintf(
		"host=%s port=%d user=%s password=%s dbname=%s sslmode=%s connect_timeout=%d",
		c.Host, c.Port, c.User, c.Password, c.DBName, c.SSLMode, timeout,
	)
}

func (c PostgresConfig) ConnectTimeout() time.Duration {
	return secondsOr(c.ConnectTimeoutSeconds, 10)
}

type RedisConfig struct {
	Addr        string `yaml:"addr"`
	Password    string `yaml:"password"`
	DB          int    `yaml:"db"`
	IndexName   string `yaml:"index_name"`
	KeyPrefix   string `yaml:"key_prefix"`
	VectorField string `yaml:"vector_field"`
	VectorDim   int    `yaml:"vector_dim"`
	// DialTimeoutSeconds 建连超时；0 表示 5s
	DialTimeoutSeconds int `yaml:"dial_timeout_seconds"`
	// ReadTimeoutSeconds 命令读超时；0 表示 5s
	ReadTimeoutSeconds int `yaml:"read_timeout_seconds"`
	// WriteTimeoutSeconds 命令写超时；0 表示与 read_timeout_seconds 相同
	WriteTimeoutSeconds int `yaml:"write_timeout_seconds"`
}

func (c RedisConfig) DialTimeout() time.Duration {
	return secondsOr(c.DialTimeoutSeconds, 5)
}

func (c RedisConfig) ReadTimeout() time.Duration {
	return secondsOr(c.ReadTimeoutSeconds, 5)
}

func (c RedisConfig) WriteTimeout() time.Duration {
	if c.WriteTimeoutSeconds > 0 {
		return time.Duration(c.WriteTimeoutSeconds) * time.Second
	}
	return c.ReadTimeout()
}

func (c RedisConfig) PingTimeout() time.Duration {
	t := c.DialTimeout() + c.ReadTimeout()
	if t < 5*time.Second {
		return 5 * time.Second
	}
	return t
}

func (c MilvusConfig) ConnectTimeout() time.Duration {
	return secondsOr(c.ConnectTimeoutSeconds, 10)
}

func (c MilvusConfig) InitTimeout() time.Duration {
	return secondsOr(c.InitTimeoutSeconds, 60)
}

// ChatConfig OpenAI 兼容对话模型（OpenAI / DeepSeek / SiliconFlow / 通义等 /chat/completions）
type ChatConfig struct {
	APIKey      string  `yaml:"api_key"`
	Model       string  `yaml:"model"`
	BaseURL     string  `yaml:"base_url"`
	MaxTokens   int     `yaml:"max_tokens"`
	Temperature float32 `yaml:"temperature"`
	// TimeoutSeconds 对话/Agent/摘要等 LLM HTTP 超时；0 表示 120s
	TimeoutSeconds int `yaml:"timeout_seconds"`
	// PlazaURL 硅基流动模型广场页面。空则使用公开广场，每天北京时间 0 点拉取免费且支持工具调用的对话模型。
	PlazaURL string `yaml:"model_plaza_url"`
	// PlazaTimeoutSeconds 拉取模型广场的 HTTP 超时；0 表示 20s
	PlazaTimeoutSeconds int `yaml:"model_plaza_timeout_seconds"`
}

type EmbeddingConfig struct {
	APIKey     string `yaml:"api_key"`
	Model      string `yaml:"model"`
	BaseURL    string `yaml:"base_url"`
	Dimensions int    `yaml:"dimensions"`
	// TimeoutSeconds 单次 embedding HTTP 超时；0 表示 120s
	TimeoutSeconds int `yaml:"timeout_seconds"`
	// BatchSize 单次请求的文本条数；Milvus 会把整篇文档一次性 Embed，需在客户端拆批。0 表示 16
	BatchSize int `yaml:"batch_size"`
	// MaxRetries 单批 embedding 瞬时失败（超时/429/5xx）重试次数（不含首次）；0 表示 2
	MaxRetries int `yaml:"max_retries"`
	// MaxConcurrency 全局并发 embedding 请求数，避免多 worker 打满 SiliconFlow。0 表示 2
	MaxConcurrency int `yaml:"max_concurrency"`
}

// StorageConfig 文档原始文件存储（local 目录或 S3 兼容 OSS）。
type StorageConfig struct {
	// Provider: local | oss（亦接受 s3 / minio）
	Provider  string `yaml:"provider"`
	Endpoint  string `yaml:"endpoint"`
	AccessKey string `yaml:"access_key"`
	SecretKey string `yaml:"secret_key"`
	Bucket    string `yaml:"bucket"`
	Region    string `yaml:"region"`
	UseSSL    bool   `yaml:"use_ssl"`
	// ForcePathStyle MinIO 等需 path-style；保留字段便于配置显式声明
	ForcePathStyle bool `yaml:"force_path_style"`
}

type RAGConfig struct {
	ChunkSize   int    `yaml:"chunk_size"`
	OverlapSize int    `yaml:"overlap_size"`
	TopK        int    `yaml:"top_k"`
	UploadDir   string `yaml:"upload_dir"`
	// Storage 文档落盘后端；provider 为空时默认 local
	Storage StorageConfig `yaml:"storage"`
	// MaxUploadFileSizeMB 单个上传文件大小上限（MB）；0 表示默认 50
	MaxUploadFileSizeMB int `yaml:"max_upload_file_size_mb"`
	// MaxUploadFiles 单次导入最多文件数；0 表示默认 20
	MaxUploadFiles int `yaml:"max_upload_files"`
	// HybridEnabled 启用稠密向量 + BM25 稀疏检索，经 RRF 融合
	HybridEnabled bool `yaml:"hybrid_enabled"`
	// CandidateK Hybrid/Rerank 前每路召回候选数；0 表示 top_k*4
	CandidateK int `yaml:"candidate_k"`
	// RRFK Reciprocal Rank Fusion 常数，经典默认 60
	RRFK int `yaml:"rrf_k"`
	// BM25IndexName Redis 全文索引名（milvus 模式作 sidecar；redis 模式可复用向量索引）
	BM25IndexName string `yaml:"bm25_index_name"`
	// BM25KeyPrefix milvus sidecar 文本索引的 key 前缀
	BM25KeyPrefix string `yaml:"bm25_key_prefix"`

	// IndexWorkers 索引队列并发 worker 数
	IndexWorkers int `yaml:"index_workers"`
	// IndexMaxRetries 单文档索引失败最大重试次数（不含首次）
	IndexMaxRetries int `yaml:"index_max_retries"`
	// IndexJobTimeoutMinutes 单个索引任务超时（分钟）
	IndexJobTimeoutMinutes int `yaml:"index_job_timeout_minutes"`
	// IndexRetryBackoffSeconds 索引失败重试的基础等待；实际等待 = base * 2^(attempt-1)，0 表示 5s
	IndexRetryBackoffSeconds int `yaml:"index_retry_backoff_seconds"`
	// IndexQueueKey Redis 等待队列 List
	IndexQueueKey string `yaml:"index_queue_key"`
	// IndexActiveKey Redis 在途队列 List（BLMOVE 目标，用于崩溃回灌）
	IndexActiveKey string `yaml:"index_active_key"`
	// IndexDLQKey Redis 死信队列 List
	IndexDLQKey string `yaml:"index_dlq_key"`
	// IndexDedupKey Redis 去重 Set（排队/执行中的 doc_id）
	IndexDedupKey string `yaml:"index_dedup_key"`
	// IndexLockTTLSeconds 文档索引租约秒数；执行中按 TTL/3 续期。0 表示 30 秒。
	// 持有者崩溃后，其他实例最多等待该时长再回灌。
	IndexLockTTLSeconds int `yaml:"index_lock_ttl_seconds"`
	// IndexLockKeyPrefix 文档索引租约键前缀，完整键为 prefix + doc_id
	IndexLockKeyPrefix string `yaml:"index_lock_key_prefix"`

	// QueryExpandEnabled 启用 LLM Query 改写 / 多路召回（原 query + N 条改写后分别检索再 RRF）
	QueryExpandEnabled bool `yaml:"query_expand_enabled"`
	// QueryExpandN 额外改写条数（不含原 query）；0 表示默认 2
	QueryExpandN int `yaml:"query_expand_n"`
	// QueryExpandTimeoutSeconds 改写 LLM 超时；0 表示 20s
	QueryExpandTimeoutSeconds int `yaml:"query_expand_timeout_seconds"`

	// HyDEEnabled 用 LLM 生成假想答案再 embed 检索，作为额外召回一路（与原问/改写 RRF）
	HyDEEnabled bool `yaml:"hyde_enabled"`
	// HyDETimeoutSeconds HyDE 生成超时；0 表示复用 query_expand_timeout_seconds
	HyDETimeoutSeconds int `yaml:"hyde_timeout_seconds"`

	// MMREnabled 对融合候选做 Maximal Marginal Relevance 多样性选择
	MMREnabled bool `yaml:"mmr_enabled"`
	// MMRLambda 相关性权重 ∈[0,1]；越大越偏原排序/相关，越小越偏多样。0 表示默认 0.5
	MMRLambda float64 `yaml:"mmr_lambda"`

	// NeighborExpandEnabled 命中 chunk 后按同文档 chunk_index 邻域拼上下文（小块检索大上下文）
	NeighborExpandEnabled bool `yaml:"neighbor_expand_enabled"`
	// NeighborWindow 左右各扩展的 chunk 数；0 表示默认 1
	NeighborWindow int `yaml:"neighbor_window"`

	// QueryDecomposeEnabled 子问题分解：对比/多跳题拆成子查询分路召回再 RRF
	QueryDecomposeEnabled bool `yaml:"query_decompose_enabled"`
	// QueryDecomposeN 子问题条数上限；0 表示默认 3
	QueryDecomposeN int `yaml:"query_decompose_n"`
	// QueryDecomposeTimeoutSeconds 分解 LLM 超时；0 表示复用 query_expand_timeout_seconds
	QueryDecomposeTimeoutSeconds int `yaml:"query_decompose_timeout_seconds"`

	// QueryRoutingEnabled 按意图路由：决定是否启用 expand / decompose / hyde / hybrid
	QueryRoutingEnabled bool `yaml:"query_routing_enabled"`
	// QueryRoutingTimeoutSeconds 路由 LLM 超时；0 表示 10s
	QueryRoutingTimeoutSeconds int `yaml:"query_routing_timeout_seconds"`

	// MultiVectorEnabled 索引时额外写入标题/摘要向量，检索时与正文向量 RRF（需重索引生效）
	MultiVectorEnabled bool `yaml:"multi_vector_enabled"`

	// RecencyBoostEnabled 按 updated_at/indexed_at 对融合分做时效加权
	RecencyBoostEnabled bool `yaml:"recency_boost_enabled"`
	// RecencyWeight 时效加成强度；score' = score * (1 + weight * decay)；0 表示默认 0.3
	RecencyWeight float64 `yaml:"recency_weight"`
	// RecencyHalfLifeDays 半衰期（天）；年龄每过 half_life，decay 约减半；0 表示默认 30
	RecencyHalfLifeDays float64 `yaml:"recency_half_life_days"`

	// StructureSplitEnabled 按页/工作表/标题做结构切分，超长段再 Recursive
	StructureSplitEnabled bool `yaml:"structure_split_enabled"`
	// CitationValidateEnabled 生成后校验 [n] 是否落在 sources 范围内，清洗幻觉引用
	CitationValidateEnabled bool `yaml:"citation_validate_enabled"`
	// CitationFilterSources 校验后仅在 done 事件中保留被引用的 sources（默认 false，保留全部召回）
	CitationFilterSources bool `yaml:"citation_filter_sources"`

	// OCR 扫描 PDF / 图片 / 无文字 PPTX·DOCX（外部 Vision OCR，如 SiliconFlow DeepSeek-OCR）
	OCR OCRConfig `yaml:"ocr"`
}

// OCRConfig 文档解析 OCR（OpenAI 兼容 /chat/completions 视觉模型）
type OCRConfig struct {
	Enabled bool `yaml:"enabled"`
	// APIKey 为空时回退 embedding.api_key
	APIKey string `yaml:"api_key"`
	// BaseURL 为空时回退 embedding.base_url，如 https://api.siliconflow.cn/v1
	BaseURL string `yaml:"base_url"`
	// Model 视觉 OCR 模型，默认 deepseek-ai/DeepSeek-OCR
	Model string `yaml:"model"`
	// Prompt 识别提示词，默认 Free OCR.
	Prompt string `yaml:"prompt"`
	// TimeoutSeconds HTTP 超时；0 表示 120s
	TimeoutSeconds int `yaml:"timeout_seconds"`
	// MaxTokens 生成上限；0 表示 4096
	MaxTokens int `yaml:"max_tokens"`
}

func (c OCRConfig) Timeout() time.Duration {
	return secondsOr(c.TimeoutSeconds, 120)
}

// MaxUploadFileSizeBytes 单个上传文件字节上限
func (c RAGConfig) MaxUploadFileSizeBytes() int64 {
	return int64(c.MaxUploadFileSizeMB) * 1024 * 1024
}

// MaxUploadBodyBytes 单次 multipart 请求体上限（按「单文件上限 × 文件数」估算，另加 1MiB 表单开销）
func (c RAGConfig) MaxUploadBodyBytes() int64 {
	return c.MaxUploadFileSizeBytes()*int64(c.MaxUploadFiles) + 1024*1024
}

// RerankConfig Cross-Encoder / API 重排（OpenAI 兼容，如 SiliconFlow）
type RerankConfig struct {
	Enabled bool   `yaml:"enabled"`
	APIKey  string `yaml:"api_key"`
	Model   string `yaml:"model"`
	BaseURL string `yaml:"base_url"`
	// TopN 重排后保留条数；0 表示使用 rag.top_k
	TopN int `yaml:"top_n"`
	// TimeoutSeconds HTTP 超时；0 表示 30s
	TimeoutSeconds int `yaml:"timeout_seconds"`
}

// ASRConfig 语音转写（OpenAI 兼容 /audio/transcriptions，如 SiliconFlow SenseVoice）
type ASRConfig struct {
	Enabled bool   `yaml:"enabled"`
	APIKey  string `yaml:"api_key"`
	Model   string `yaml:"model"`
	BaseURL string `yaml:"base_url"`
	// Language 识别语言，如 zh；空则由上游自动检测
	Language string `yaml:"language"`
	// Prompt 热词 / 领域提示，会与请求里的 prompt 拼接
	Prompt string `yaml:"prompt"`
	// TimeoutSeconds HTTP 超时；0 表示 60s
	TimeoutSeconds int `yaml:"timeout_seconds"`
	// MaxAudioMB 上传音频大小上限；0 表示 8
	MaxAudioMB int `yaml:"max_audio_mb"`
}

func (c ASRConfig) Timeout() time.Duration {
	return secondsOr(c.TimeoutSeconds, 60)
}

func (c ASRConfig) MaxAudioBytes() int64 {
	mb := c.MaxAudioMB
	if mb <= 0 {
		mb = 8
	}
	return int64(mb) * 1024 * 1024
}

// TTSConfig 问答结果语音合成（OpenAI 兼容 /audio/speech，如 SiliconFlow CosyVoice）
type TTSConfig struct {
	Enabled bool   `yaml:"enabled"`
	APIKey  string `yaml:"api_key"`
	Model   string `yaml:"model"`
	BaseURL string `yaml:"base_url"`
	// Voice 音色名，如 anna；不含 ":" 时会拼成 model:voice
	Voice string `yaml:"voice"`
	// TimeoutSeconds HTTP 超时；0 表示 60s
	TimeoutSeconds int `yaml:"timeout_seconds"`
	// MaxChars 单次朗读最大字符数；0 表示 4000
	MaxChars int `yaml:"max_chars"`
}

func (c TTSConfig) Timeout() time.Duration {
	return secondsOr(c.TimeoutSeconds, 60)
}

type MemoryConfig struct {
	ShortTermTTLMinutes  int `yaml:"short_term_ttl_minutes"`
	ShortTermMaxMessages int `yaml:"short_term_max_messages"`
	LongTermMaxMessages  int `yaml:"long_term_max_messages"`
	// ContextTokenBudget 注入 prompt 的历史上下文 token 预算（含摘要）；0 表示不限制
	ContextTokenBudget int `yaml:"context_token_budget"`
	// KeepRecentMessages 始终保留的最近原文轮数（摘要时不折叠）
	KeepRecentMessages int `yaml:"keep_recent_messages"`
	// SummaryEnabled 是否启用超出窗口时的历史摘要
	SummaryEnabled bool `yaml:"summary_enabled"`
	// SummaryTriggerMessages 活跃历史超过该条数时，将更早部分折叠为摘要
	SummaryTriggerMessages int `yaml:"summary_trigger_messages"`
	// SummaryTimeoutSeconds 滚动摘要 LLM 调用超时；0 表示 30s
	SummaryTimeoutSeconds int `yaml:"summary_timeout_seconds"`

	// UserMemoryEnabled 总开关：用户级画像 + 跨会话摘要；nil 默认开启
	UserMemoryEnabled *bool `yaml:"user_memory_enabled"`
	// UserProfileEnabled 是否维护并注入用户画像；nil 默认开启
	UserProfileEnabled *bool `yaml:"user_profile_enabled"`
	// CrossSessionSummaryEnabled 是否维护并注入跨会话摘要；nil 默认开启
	CrossSessionSummaryEnabled *bool `yaml:"cross_session_summary_enabled"`
	// UserMemoryTTLMinutes Redis 用户记忆 TTL；0 表示 1440（24h）
	UserMemoryTTLMinutes int `yaml:"user_memory_ttl_minutes"`
	// UserMemoryTokenBudget 画像+跨会话合计注入 token 预算；0 表示 800
	UserMemoryTokenBudget int `yaml:"user_memory_token_budget"`
	// ProfileUpdateEveryNMerges 每 N 次跨会话合并后更新画像；0 表示 2
	ProfileUpdateEveryNMerges int `yaml:"profile_update_every_n_merges"`
}

func boolOrDefault(p *bool, def bool) bool {
	if p == nil {
		return def
	}
	return *p
}

func (c MemoryConfig) UserMemoryOn() bool {
	return boolOrDefault(c.UserMemoryEnabled, true)
}

func (c MemoryConfig) UserProfileOn() bool {
	return c.UserMemoryOn() && boolOrDefault(c.UserProfileEnabled, true)
}

func (c MemoryConfig) CrossSessionSummaryOn() bool {
	return c.UserMemoryOn() && boolOrDefault(c.CrossSessionSummaryEnabled, true)
}

func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}

	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}

	cfg.applyEnv()
	cfg.setDefaults()
	return &cfg, nil
}

func (c *Config) applyEnv() {
	if v := os.Getenv("CHAT_API_KEY"); v != "" {
		c.Chat.APIKey = v
	} else if v := os.Getenv("DEEPSEEK_API_KEY"); v != "" {
		// 兼容旧环境变量名
		c.Chat.APIKey = v
	}
	if v := strings.TrimSpace(os.Getenv("CHAT_MODEL_PLAZA_URL")); v != "" {
		c.Chat.PlazaURL = v
	}
	if v := os.Getenv("EMBEDDING_API_KEY"); v != "" {
		c.Embedding.APIKey = v
	}
	if v := os.Getenv("POSTGRES_HOST"); v != "" {
		c.Postgres.Host = v
	}
	if v := os.Getenv("POSTGRES_PORT"); v != "" {
		if p, err := strconv.Atoi(v); err == nil {
			c.Postgres.Port = p
		}
	}
	if v := os.Getenv("POSTGRES_USER"); v != "" {
		c.Postgres.User = v
	}
	if v := os.Getenv("POSTGRES_PASSWORD"); v != "" {
		c.Postgres.Password = v
	}
	if v := os.Getenv("POSTGRES_DB"); v != "" {
		c.Postgres.DBName = v
	}
	if v := os.Getenv("REDIS_ADDR"); v != "" {
		c.Redis.Addr = v
	}
	if v, ok := os.LookupEnv("REDIS_PASSWORD"); ok {
		c.Redis.Password = v
	}
	if v := os.Getenv("SERVER_ADDR"); v != "" {
		c.Server.Addr = v
	}
	if v := os.Getenv("VECTOR_INDEX_PROVIDER"); v != "" {
		c.VectorIndex.Provider = v
	}
	if v := os.Getenv("MILVUS_ADDRESS"); v != "" {
		c.Milvus.Address = v
	}
	if v := os.Getenv("RERANK_API_KEY"); v != "" {
		c.Rerank.APIKey = v
	}
	if v := os.Getenv("RERANK_BASE_URL"); v != "" {
		c.Rerank.BaseURL = v
	}
	if v := os.Getenv("RERANK_MODEL"); v != "" {
		c.Rerank.Model = v
	}
	if v := os.Getenv("ASR_API_KEY"); v != "" {
		c.ASR.APIKey = v
	}
	if v := os.Getenv("ASR_BASE_URL"); v != "" {
		c.ASR.BaseURL = v
	}
	if v := os.Getenv("ASR_MODEL"); v != "" {
		c.ASR.Model = v
	}
	if v := os.Getenv("TTS_API_KEY"); v != "" {
		c.TTS.APIKey = v
	}
	if v := os.Getenv("TTS_BASE_URL"); v != "" {
		c.TTS.BaseURL = v
	}
	if v := os.Getenv("TTS_MODEL"); v != "" {
		c.TTS.Model = v
	}
	if v := os.Getenv("TTS_VOICE"); v != "" {
		c.TTS.Voice = v
	}
	if v := os.Getenv("JWT_SECRET"); v != "" {
		c.JWT.Secret = v
	}
	if v := os.Getenv("SYNC_WEBHOOK_SECRET"); v != "" {
		c.Sync.WebhookSecret = v
	}
	if v := strings.TrimSpace(os.Getenv("SYNC_ENABLED")); v != "" {
		switch strings.ToLower(v) {
		case "1", "true", "yes", "on":
			c.Sync.Enabled = true
		case "0", "false", "no", "off":
			c.Sync.Enabled = false
		}
	}
	applyPositiveIntEnv(&c.Sync.IntervalMinutes, "SYNC_INTERVAL_MINUTES")
	applyPositiveIntEnv(&c.Sync.BatchSize, "SYNC_BATCH_SIZE")
	applyPositiveIntEnv(&c.Sync.InflightTTLSeconds, "SYNC_INFLIGHT_TTL_SECONDS")
	if v := os.Getenv("OCR_API_KEY"); v != "" {
		c.RAG.OCR.APIKey = v
	}
	if v := os.Getenv("OCR_BASE_URL"); v != "" {
		c.RAG.OCR.BaseURL = v
	}
	if v := os.Getenv("OCR_MODEL"); v != "" {
		c.RAG.OCR.Model = v
	}
	if os.Getenv("CHAT_TIMEOUT_SECONDS") != "" {
		applyPositiveIntEnv(&c.Chat.TimeoutSeconds, "CHAT_TIMEOUT_SECONDS")
	} else {
		applyPositiveIntEnv(&c.Chat.TimeoutSeconds, "DEEPSEEK_TIMEOUT_SECONDS") // 兼容旧环境变量名
	}
	applyPositiveIntEnv(&c.Embedding.TimeoutSeconds, "EMBEDDING_TIMEOUT_SECONDS")
	applyPositiveIntEnv(&c.Rerank.TimeoutSeconds, "RERANK_TIMEOUT_SECONDS")
	applyPositiveIntEnv(&c.ASR.TimeoutSeconds, "ASR_TIMEOUT_SECONDS")
	applyPositiveIntEnv(&c.ASR.MaxAudioMB, "ASR_MAX_AUDIO_MB")
	applyPositiveIntEnv(&c.TTS.TimeoutSeconds, "TTS_TIMEOUT_SECONDS")
	applyPositiveIntEnv(&c.TTS.MaxChars, "TTS_MAX_CHARS")
	applyPositiveIntEnv(&c.RAG.OCR.TimeoutSeconds, "OCR_TIMEOUT_SECONDS")
	applyPositiveIntEnv(&c.RAG.QueryExpandTimeoutSeconds, "QUERY_EXPAND_TIMEOUT_SECONDS")
	applyPositiveIntEnv(&c.Memory.SummaryTimeoutSeconds, "MEMORY_SUMMARY_TIMEOUT_SECONDS")
	applyPositiveIntEnv(&c.Postgres.ConnectTimeoutSeconds, "POSTGRES_CONNECT_TIMEOUT_SECONDS")
	applyPositiveIntEnv(&c.Redis.DialTimeoutSeconds, "REDIS_DIAL_TIMEOUT_SECONDS")
	applyPositiveIntEnv(&c.Redis.ReadTimeoutSeconds, "REDIS_READ_TIMEOUT_SECONDS")
	applyPositiveIntEnv(&c.Redis.WriteTimeoutSeconds, "REDIS_WRITE_TIMEOUT_SECONDS")
	applyPositiveIntEnv(&c.Milvus.ConnectTimeoutSeconds, "MILVUS_CONNECT_TIMEOUT_SECONDS")
	applyPositiveIntEnv(&c.Milvus.InitTimeoutSeconds, "MILVUS_INIT_TIMEOUT_SECONDS")
	applyPositiveIntEnv(&c.RAG.MaxUploadFileSizeMB, "MAX_UPLOAD_FILE_SIZE_MB")
	applyPositiveIntEnv(&c.RAG.MaxUploadFiles, "MAX_UPLOAD_FILES")
	if v := os.Getenv("STORAGE_PROVIDER"); v != "" {
		c.RAG.Storage.Provider = v
	}
	if v := os.Getenv("OSS_ENDPOINT"); v != "" {
		c.RAG.Storage.Endpoint = v
	}
	if v := os.Getenv("OSS_ACCESS_KEY"); v != "" {
		c.RAG.Storage.AccessKey = v
	}
	if v := os.Getenv("OSS_SECRET_KEY"); v != "" {
		c.RAG.Storage.SecretKey = v
	}
	if v := os.Getenv("OSS_BUCKET"); v != "" {
		c.RAG.Storage.Bucket = v
	}
	if v := os.Getenv("OSS_REGION"); v != "" {
		c.RAG.Storage.Region = v
	}
	if v := strings.TrimSpace(os.Getenv("OSS_USE_SSL")); v != "" {
		switch strings.ToLower(v) {
		case "1", "true", "yes", "on":
			c.RAG.Storage.UseSSL = true
		case "0", "false", "no", "off":
			c.RAG.Storage.UseSSL = false
		}
	}
	if v := strings.TrimSpace(os.Getenv("OSS_FORCE_PATH_STYLE")); v != "" {
		switch strings.ToLower(v) {
		case "1", "true", "yes", "on":
			c.RAG.Storage.ForcePathStyle = true
		case "0", "false", "no", "off":
			c.RAG.Storage.ForcePathStyle = false
		}
	}
}

func applyPositiveIntEnv(dst *int, key string) {
	if dst == nil {
		return
	}
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		return
	}
	*dst = n
}

func secondsOr(sec, fallback int) time.Duration {
	if sec <= 0 {
		sec = fallback
	}
	return time.Duration(sec) * time.Second
}

func (c *Config) setDefaults() {
	if c.Server.Addr == "" {
		c.Server.Addr = ":8080"
	}
	if c.Server.Mode == "" {
		c.Server.Mode = "release"
	}
	if c.Log.Level == "" {
		c.Log.Level = "info"
	}
	if c.Log.Encoding == "" {
		c.Log.Encoding = "console"
	}
	if len(c.Log.OutputPaths) == 0 {
		c.Log.OutputPaths = []string{"stdout"}
	}
	if len(c.Log.ErrorOutputPaths) == 0 {
		c.Log.ErrorOutputPaths = []string{"stderr"}
	}
	if c.Log.RotateDaily == nil {
		enabled := true
		c.Log.RotateDaily = &enabled
	}
	if c.Log.MaxAgeDays == 0 {
		c.Log.MaxAgeDays = 30
	}
	if c.JWT.Secret == "" {
		c.JWT.Secret = "eino-rag-dev-secret-change-me"
	}
	if c.JWT.ExpireHours <= 0 {
		c.JWT.ExpireHours = 72
	}
	if c.JWT.Issuer == "" {
		c.JWT.Issuer = "eino-repository-rag"
	}
	if c.Postgres.SSLMode == "" {
		c.Postgres.SSLMode = "disable"
	}
	if c.Postgres.ConnectTimeoutSeconds <= 0 {
		c.Postgres.ConnectTimeoutSeconds = 10
	}
	if c.Redis.IndexName == "" {
		c.Redis.IndexName = "kb_index"
	}
	if c.Redis.KeyPrefix == "" {
		c.Redis.KeyPrefix = "kb:doc:"
	}
	if c.Redis.VectorField == "" {
		c.Redis.VectorField = "content_vector"
	}
	if c.Redis.VectorDim == 0 {
		c.Redis.VectorDim = 1536
	}
	if c.Redis.DialTimeoutSeconds <= 0 {
		c.Redis.DialTimeoutSeconds = 5
	}
	if c.Redis.ReadTimeoutSeconds <= 0 {
		c.Redis.ReadTimeoutSeconds = 5
	}
	if c.Redis.WriteTimeoutSeconds <= 0 {
		c.Redis.WriteTimeoutSeconds = c.Redis.ReadTimeoutSeconds
	}
	if c.VectorIndex.Provider == "" {
		c.VectorIndex.Provider = VectorIndexRedis
	}
	if c.Milvus.Address == "" {
		c.Milvus.Address = "localhost:19530"
	}
	if c.Milvus.Collection == "" {
		c.Milvus.Collection = "kb_docs"
	}
	if c.Milvus.MetricType == "" {
		c.Milvus.MetricType = "COSINE"
	}
	if c.Milvus.ConnectTimeoutSeconds <= 0 {
		c.Milvus.ConnectTimeoutSeconds = 10
	}
	if c.Milvus.InitTimeoutSeconds <= 0 {
		c.Milvus.InitTimeoutSeconds = 60
	}
	if c.Chat.Model == "" {
		c.Chat.Model = "deepseek-ai/DeepSeek-V4-Flash"
	}
	if c.Chat.BaseURL == "" {
		c.Chat.BaseURL = "https://api.siliconflow.cn/v1"
	}
	if c.Chat.MaxTokens == 0 {
		c.Chat.MaxTokens = 2048
	}
	if c.Chat.TimeoutSeconds <= 0 {
		c.Chat.TimeoutSeconds = 120
	}
	if strings.TrimSpace(c.Chat.PlazaURL) == "" {
		c.Chat.PlazaURL = "https://cloud.siliconflow.cn/open/models"
	}
	if c.Chat.PlazaTimeoutSeconds <= 0 {
		c.Chat.PlazaTimeoutSeconds = 20
	}
	if c.Embedding.Model == "" {
		c.Embedding.Model = "text-embedding-3-small"
	}
	// Embedding.Dimensions 为 0 表示不向 API 传 dimensions（SiliconFlow 的 BAAI/bge-m3 等会因此返回 20015）
	if c.Embedding.TimeoutSeconds <= 0 {
		c.Embedding.TimeoutSeconds = 120
	}
	if c.Embedding.BatchSize <= 0 {
		c.Embedding.BatchSize = 16
	}
	if c.Embedding.MaxRetries <= 0 {
		c.Embedding.MaxRetries = 2
	}
	if c.Embedding.MaxConcurrency <= 0 {
		c.Embedding.MaxConcurrency = 2
	}
	if c.RAG.ChunkSize == 0 {
		c.RAG.ChunkSize = 800
	}
	if c.RAG.TopK == 0 {
		c.RAG.TopK = 5
	}
	if c.RAG.UploadDir == "" {
		c.RAG.UploadDir = "./storage/uploads"
	}
	if strings.TrimSpace(c.RAG.Storage.Provider) == "" {
		c.RAG.Storage.Provider = "local"
	}
	if c.RAG.MaxUploadFileSizeMB <= 0 {
		c.RAG.MaxUploadFileSizeMB = 50
	}
	if c.RAG.MaxUploadFiles <= 0 {
		c.RAG.MaxUploadFiles = 20
	}
	if c.RAG.RRFK <= 0 {
		c.RAG.RRFK = 60
	}
	if c.RAG.BM25IndexName == "" {
		c.RAG.BM25IndexName = "kb_bm25_index"
	}
	if c.RAG.BM25KeyPrefix == "" {
		c.RAG.BM25KeyPrefix = "kb:bm25:"
	}
	if c.RAG.IndexWorkers <= 0 {
		c.RAG.IndexWorkers = 2
	}
	if c.RAG.IndexMaxRetries <= 0 {
		c.RAG.IndexMaxRetries = 3
	}
	if c.RAG.IndexJobTimeoutMinutes <= 0 {
		c.RAG.IndexJobTimeoutMinutes = 10
	}
	if c.RAG.IndexRetryBackoffSeconds <= 0 {
		c.RAG.IndexRetryBackoffSeconds = 5
	}
	if c.RAG.IndexQueueKey == "" {
		c.RAG.IndexQueueKey = "kb:index:queue"
	}
	if c.RAG.IndexActiveKey == "" {
		c.RAG.IndexActiveKey = "kb:index:active"
	}
	if c.RAG.IndexDLQKey == "" {
		c.RAG.IndexDLQKey = "kb:index:dlq"
	}
	if c.RAG.IndexDedupKey == "" {
		c.RAG.IndexDedupKey = "kb:index:queued"
	}
	if c.RAG.IndexLockTTLSeconds <= 0 {
		c.RAG.IndexLockTTLSeconds = 30
	}
	if c.RAG.IndexLockKeyPrefix == "" {
		c.RAG.IndexLockKeyPrefix = "kb:index:lock:"
	}
	if c.RAG.QueryExpandN <= 0 {
		c.RAG.QueryExpandN = 2
	}
	if c.RAG.QueryExpandTimeoutSeconds <= 0 {
		c.RAG.QueryExpandTimeoutSeconds = 20
	}
	if c.RAG.HyDETimeoutSeconds <= 0 {
		c.RAG.HyDETimeoutSeconds = c.RAG.QueryExpandTimeoutSeconds
	}
	if c.RAG.MMRLambda <= 0 || c.RAG.MMRLambda > 1 {
		c.RAG.MMRLambda = 0.5
	}
	if c.RAG.NeighborWindow <= 0 {
		c.RAG.NeighborWindow = 1
	}
	if c.RAG.QueryDecomposeN <= 0 {
		c.RAG.QueryDecomposeN = 3
	}
	if c.RAG.QueryDecomposeTimeoutSeconds <= 0 {
		c.RAG.QueryDecomposeTimeoutSeconds = c.RAG.QueryExpandTimeoutSeconds
	}
	if c.RAG.QueryRoutingTimeoutSeconds <= 0 {
		c.RAG.QueryRoutingTimeoutSeconds = 10
	}
	if c.RAG.RecencyWeight <= 0 {
		c.RAG.RecencyWeight = 0.3
	}
	if c.RAG.RecencyHalfLifeDays <= 0 {
		c.RAG.RecencyHalfLifeDays = 30
	}
	if c.RAG.OCR.APIKey == "" {
		c.RAG.OCR.APIKey = c.Embedding.APIKey
	}
	if c.RAG.OCR.BaseURL == "" {
		c.RAG.OCR.BaseURL = c.Embedding.BaseURL
	}
	if c.RAG.OCR.Model == "" {
		c.RAG.OCR.Model = "deepseek-ai/DeepSeek-OCR"
	}
	if c.RAG.OCR.Prompt == "" {
		c.RAG.OCR.Prompt = "Free OCR."
	}
	if c.RAG.OCR.TimeoutSeconds <= 0 {
		c.RAG.OCR.TimeoutSeconds = 120
	}
	if c.RAG.OCR.MaxTokens <= 0 {
		c.RAG.OCR.MaxTokens = 4096
	}
	if c.Rerank.APIKey == "" {
		c.Rerank.APIKey = c.Embedding.APIKey
	}
	if c.Rerank.BaseURL == "" {
		c.Rerank.BaseURL = c.Embedding.BaseURL
	}
	if c.Rerank.Model == "" {
		c.Rerank.Model = "BAAI/bge-reranker-v2-m3"
	}
	if c.Rerank.TimeoutSeconds <= 0 {
		c.Rerank.TimeoutSeconds = 30
	}
	if c.ASR.APIKey == "" {
		c.ASR.APIKey = c.Embedding.APIKey
	}
	if c.ASR.BaseURL == "" {
		c.ASR.BaseURL = c.Embedding.BaseURL
	}
	if c.ASR.Model == "" {
		c.ASR.Model = "FunAudioLLM/SenseVoiceSmall"
	}
	if c.ASR.Language == "" {
		c.ASR.Language = "zh"
	}
	if c.ASR.TimeoutSeconds <= 0 {
		c.ASR.TimeoutSeconds = 60
	}
	if c.ASR.MaxAudioMB <= 0 {
		c.ASR.MaxAudioMB = 8
	}
	if c.TTS.APIKey == "" {
		c.TTS.APIKey = c.ASR.APIKey
	}
	if c.TTS.BaseURL == "" {
		c.TTS.BaseURL = c.ASR.BaseURL
	}
	if c.TTS.Model == "" {
		c.TTS.Model = "FunAudioLLM/CosyVoice2-0.5B"
	}
	if c.TTS.Voice == "" {
		c.TTS.Voice = "anna"
	}
	if c.TTS.TimeoutSeconds <= 0 {
		c.TTS.TimeoutSeconds = 60
	}
	if c.TTS.MaxChars <= 0 {
		c.TTS.MaxChars = 4000
	}
	if c.Memory.ShortTermTTLMinutes == 0 {
		c.Memory.ShortTermTTLMinutes = 60
	}
	if c.Memory.ShortTermMaxMessages == 0 {
		c.Memory.ShortTermMaxMessages = 20
	}
	if c.Memory.LongTermMaxMessages == 0 {
		c.Memory.LongTermMaxMessages = 50
	}
	if c.Memory.ContextTokenBudget == 0 {
		c.Memory.ContextTokenBudget = 3000
	}
	if c.Memory.KeepRecentMessages == 0 {
		c.Memory.KeepRecentMessages = 6
	}
	if c.Memory.SummaryTriggerMessages == 0 {
		c.Memory.SummaryTriggerMessages = 8
	}
	if c.Memory.SummaryTimeoutSeconds <= 0 {
		c.Memory.SummaryTimeoutSeconds = 30
	}
	if c.Memory.UserMemoryTTLMinutes <= 0 {
		c.Memory.UserMemoryTTLMinutes = 1440
	}
	if c.Memory.UserMemoryTokenBudget <= 0 {
		c.Memory.UserMemoryTokenBudget = 800
	}
	if c.Memory.ProfileUpdateEveryNMerges <= 0 {
		c.Memory.ProfileUpdateEveryNMerges = 2
	}
	if c.Agent.MaxSteps <= 0 {
		c.Agent.MaxSteps = 4
	}
	if c.Agent.ToolTopK <= 0 {
		c.Agent.ToolTopK = c.RAG.TopK
		if c.Agent.ToolTopK <= 0 {
			c.Agent.ToolTopK = 5
		}
	}
	if c.Sync.IntervalMinutes <= 0 {
		c.Sync.IntervalMinutes = 30
	}
	if c.Sync.BatchSize <= 0 {
		c.Sync.BatchSize = 20
	}
	if c.Sync.InflightTTLSeconds <= 0 {
		c.Sync.InflightTTLSeconds = 60
	}
}
