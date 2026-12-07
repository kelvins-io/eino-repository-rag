package main

import (
	"context"
	"flag"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/joho/godotenv"
	"go.uber.org/zap"

	"github.com/kelvins-io/eino-repository-rag/internal/asr"
	"github.com/kelvins-io/eino-repository-rag/internal/auth"
	"github.com/kelvins-io/eino-repository-rag/internal/config"
	"github.com/kelvins-io/eino-repository-rag/internal/handler"
	"github.com/kelvins-io/eino-repository-rag/internal/logger"
	ragmcp "github.com/kelvins-io/eino-repository-rag/internal/mcp"
	"github.com/kelvins-io/eino-repository-rag/internal/memory"
	"github.com/kelvins-io/eino-repository-rag/internal/rag"
	"github.com/kelvins-io/eino-repository-rag/internal/repository"
	"github.com/kelvins-io/eino-repository-rag/internal/server"
	"github.com/kelvins-io/eino-repository-rag/internal/service"
	"github.com/kelvins-io/eino-repository-rag/internal/siliconflow"
	"github.com/kelvins-io/eino-repository-rag/internal/tts"
)

func main() {
	defer logger.Sync()

	configPath := flag.String("config", "configs/config.yaml", "config file path")
	flag.Parse()

	_ = godotenv.Load()

	cfg, err := config.Load(*configPath)
	if err != nil {
		logger.L().Fatal("load config failed", zap.Error(err))
	}

	if err := logger.Init(logger.Config{
		Level:            cfg.Log.Level,
		Encoding:         cfg.Log.Encoding,
		OutputPaths:      cfg.Log.OutputPaths,
		ErrorOutputPaths: cfg.Log.ErrorOutputPaths,
		RotateDaily:      cfg.Log.RotateDaily != nil && *cfg.Log.RotateDaily,
		MaxAgeDays:       cfg.Log.MaxAgeDays,
	}); err != nil {
		logger.L().Fatal("init logger failed", zap.Error(err))
	}

	db, err := repository.NewPostgres(cfg.Postgres)
	if err != nil {
		logger.L().Fatal("connect postgres failed", zap.Error(err))
	}

	tenantRepo := repository.NewTenantRepo(db)
	defTenant, err := tenantRepo.EnsureDefault()
	if err != nil {
		logger.L().Fatal("ensure default tenant failed", zap.Error(err))
	}
	userRepo := repository.NewUserRepo(db)
	tokenMgr := auth.NewTokenManager(cfg.JWT)
	authSvc := service.NewAuthService(tenantRepo, userRepo, tokenMgr)
	authSvc.SetUploadSizeCeiling(cfg.RAG.MaxUploadFileSizeMB)
	if err := authSvc.EnsureTenantAdmin(defTenant); err != nil {
		logger.L().Fatal("ensure default tenant admin failed", zap.Error(err))
	}
	if err := authSvc.EnsureGuestLogin(); err != nil {
		logger.L().Fatal("ensure guest login failed", zap.Error(err))
	}
	authHandler := handler.NewAuthHandler(authSvc)

	// Redis：Protocol=2 + UnstableResp3 是向量检索前置条件
	rdb := config.RedisClient(cfg.Redis)
	ctx, cancel := context.WithTimeout(context.Background(), cfg.Redis.PingTimeout())
	defer cancel()
	if err := rdb.Ping(ctx).Err(); err != nil {
		logger.L().Fatal("redis ping failed", zap.Error(err))
	}

	docRepo := repository.NewDocumentRepo(db)
	kbRepo := repository.NewKnowledgeBaseRepo(db)
	dirRepo := repository.NewDirectoryRepo(db)
	convRepo := repository.NewConversationRepo(db)
	msgRepo := repository.NewMessageRepo(db)

	memMgr := memory.NewManager(rdb, msgRepo, convRepo, cfg.Memory)
	memMgr.SetTenantRepo(tenantRepo)
	memMgr.SetUserMemoryRepo(repository.NewUserMemoryRepo(db))
	memMgr.SetUserProfileRepo(repository.NewUserProfileRepo(db))

	pipeline, err := rag.NewPipeline(context.Background(), cfg, rdb, docRepo, memMgr)
	if err != nil {
		logger.L().Fatal("init rag pipeline failed", zap.Error(err))
	}
	chatCatalog := siliconflow.NewCatalog(cfg.Chat.PlazaURL, time.Duration(cfg.Chat.PlazaTimeoutSeconds)*time.Second)
	pipeline.SetChatAllowlist(chatCatalog)

	queueCtx, queueCancel := context.WithCancel(context.Background())
	defer queueCancel()

	svc := service.NewKnowledgeService(docRepo, kbRepo, dirRepo, msgRepo, userRepo, tenantRepo, memMgr, pipeline)
	svc.SetSpeechUsage(repository.NewSpeechUsageRepo(db))
	svc.SetRedis(rdb)
	svc.SetSyncConfig(cfg.Sync)
	retrievalRepo := repository.NewRetrievalRepo(db)
	pipeline.SetRetrievalRepo(retrievalRepo)
	svc.SetRetrievalRepo(retrievalRepo)
	svc.SetRecallK(cfg.RAG.TopK)
	svc.SetFeedbackRepo(repository.NewFeedbackRepo(db))
	pipeline.SetRemoteMaterializer(svc)
	if err := pipeline.StartIndexQueue(queueCtx); err != nil {
		logger.L().Fatal("start index queue failed", zap.Error(err))
	}
	kh := handler.NewKnowledgeHandler(svc, cfg.RAG)
	kh.WithSyncWebhookSecret(cfg.Sync.WebhookSecret)
	kh.WithChatCatalog(chatCatalog)
	if cfg.ASR.Enabled {
		kh.WithASR(asr.NewClient(cfg.ASR), cfg.ASR.MaxAudioBytes())
	}
	if cfg.TTS.Enabled {
		kh.WithTTS(tts.NewClient(cfg.TTS))
	}
	var mcpHTTP http.Handler
	if cfg.MCP.IsEnabled() {
		mcpSrv := ragmcp.NewServer(ragmcp.Deps{
			Knowledge:      svc,
			Auth:           authSvc,
			AgentEnabled:   cfg.Agent.Enabled,
			MaxUploadFiles: cfg.RAG.MaxUploadFiles,
		})
		mcpHTTP = ragmcp.NewHTTPHandler(mcpSrv)
		logger.L().Info("MCP Streamable HTTP enabled", zap.String("path", "/mcp"))
	}
	router := server.NewRouter(cfg.Server.Mode, kh, authHandler, tokenMgr, cfg.Agent.Enabled, mcpHTTP)
	router.MaxMultipartMemory = cfg.RAG.MaxUploadFileSizeBytes()

	go chatCatalog.Run(queueCtx)
	if cfg.Sync.Enabled {
		go runLinkSyncCron(queueCtx, svc, cfg.Sync)
	}

	go func() {
		logger.L().Info("eino knowledge base RAG listening", zap.String("addr", cfg.Server.Addr))
		if err := router.Run(cfg.Server.Addr); err != nil {
			logger.L().Fatal("server stopped", zap.Error(err))
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit
	logger.L().Info("shutting down...")
	queueCancel()
	pipeline.StopIndexQueue()
	_ = rdb.Close()
}

func runLinkSyncCron(ctx context.Context, svc *service.KnowledgeService, cfg config.SyncConfig) {
	interval := time.Duration(cfg.IntervalMinutes) * time.Minute
	if interval <= 0 {
		interval = 30 * time.Minute
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	logger.L().Info("link sync cron started",
		zap.Duration("interval", interval),
		zap.Int("batch_size", cfg.BatchSize),
	)
	for {
		select {
		case <-ctx.Done():
			logger.L().Info("link sync cron stopped")
			return
		case <-ticker.C:
			result, err := svc.SyncDue(ctx, cfg.BatchSize)
			if err != nil {
				logger.L().Warn("link sync cron failed", zap.Error(err))
				continue
			}
			if result != nil && (result.Changed > 0 || result.Skipped > 0) {
				logger.L().Info("link sync cron done",
					zap.Int("changed", result.Changed),
					zap.Int("unchanged", result.Unchanged),
					zap.Int("skipped", result.Skipped),
				)
			}
		}
	}
}
