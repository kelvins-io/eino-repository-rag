package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/joho/godotenv"
	mcpserver "github.com/mark3labs/mcp-go/server"
	"go.uber.org/zap"

	"github.com/kelvins-io/eino-repository-rag/internal/auth"
	"github.com/kelvins-io/eino-repository-rag/internal/config"
	"github.com/kelvins-io/eino-repository-rag/internal/logger"
	ragmcp "github.com/kelvins-io/eino-repository-rag/internal/mcp"
	"github.com/kelvins-io/eino-repository-rag/internal/memory"
	"github.com/kelvins-io/eino-repository-rag/internal/rag"
	"github.com/kelvins-io/eino-repository-rag/internal/repository"
	"github.com/kelvins-io/eino-repository-rag/internal/service"
)

func main() {
	defer logger.Sync()

	configPath := flag.String("config", "configs/config.yaml", "config file path")
	flag.Parse()

	_ = godotenv.Load()

	cfg, err := config.Load(*configPath)
	if err != nil {
		fatalf("load config failed: %v", err)
	}

	// stdio 下禁止写 stdout，避免污染 MCP JSON-RPC
	logCfg := logger.Config{
		Level:            cfg.Log.Level,
		Encoding:         cfg.Log.Encoding,
		OutputPaths:      []string{"stderr"},
		ErrorOutputPaths: []string{"stderr"},
		RotateDaily:      cfg.Log.RotateDaily != nil && *cfg.Log.RotateDaily,
		MaxAgeDays:       cfg.Log.MaxAgeDays,
	}
	if err := logger.Init(logCfg); err != nil {
		fatalf("init logger failed: %v", err)
	}

	if err := os.MkdirAll(cfg.RAG.UploadDir, 0o755); err != nil {
		logger.L().Fatal("create upload dir failed", zap.Error(err))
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

	rdb := config.RedisClient(cfg.Redis)
	pingCtx, pingCancel := context.WithTimeout(context.Background(), cfg.Redis.PingTimeout())
	if err := rdb.Ping(pingCtx).Err(); err != nil {
		pingCancel()
		logger.L().Fatal("redis ping failed", zap.Error(err))
	}
	pingCancel()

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

	principal, err := resolvePrincipal(authSvc, tokenMgr)
	if err != nil {
		logger.L().Fatal("resolve MCP identity failed", zap.Error(err))
	}
	logger.L().Info("MCP stdio identity ready",
		zap.String("user_id", principal.UserID),
		zap.String("username", principal.Username),
		zap.String("tenant_code", principal.TenantCode),
	)

	mcpSrv := ragmcp.NewServer(ragmcp.Deps{
		Knowledge:      svc,
		Auth:           authSvc,
		AgentEnabled:   cfg.Agent.Enabled,
		MaxUploadFiles: cfg.RAG.MaxUploadFiles,
	})

	go func() {
		quit := make(chan os.Signal, 1)
		signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
		<-quit
		logger.L().Info("shutting down MCP stdio...")
		queueCancel()
		pipeline.StopIndexQueue()
		_ = rdb.Close()
	}()

	err = mcpserver.ServeStdio(mcpSrv, mcpserver.WithStdioContextFunc(func(ctx context.Context) context.Context {
		return ragmcp.WithPrincipal(ctx, principal)
	}))
	if err != nil {
		logger.L().Fatal("MCP stdio stopped", zap.Error(err))
	}
}

func resolvePrincipal(authSvc *service.AuthService, tm *auth.TokenManager) (ragmcp.Principal, error) {
	if token := strings.TrimSpace(os.Getenv("RAG_MCP_TOKEN")); token != "" {
		claims, err := tm.Parse(token)
		if err != nil {
			return ragmcp.Principal{}, fmt.Errorf("RAG_MCP_TOKEN 无效: %w", err)
		}
		return ragmcp.PrincipalFromClaims(claims), nil
	}
	tenant := strings.TrimSpace(os.Getenv("RAG_MCP_TENANT"))
	username := strings.TrimSpace(os.Getenv("RAG_MCP_USERNAME"))
	password := os.Getenv("RAG_MCP_PASSWORD")
	if tenant == "" || username == "" || password == "" {
		return ragmcp.Principal{}, fmt.Errorf("请设置 RAG_MCP_TOKEN，或 RAG_MCP_TENANT + RAG_MCP_USERNAME + RAG_MCP_PASSWORD")
	}
	res, err := authSvc.Login(service.LoginInput{
		TenantCode: tenant,
		Username:   username,
		Password:   password,
	})
	if err != nil {
		return ragmcp.Principal{}, err
	}
	claims, err := tm.Parse(res.Token)
	if err != nil {
		return ragmcp.Principal{}, fmt.Errorf("登录后解析 token 失败: %w", err)
	}
	return ragmcp.PrincipalFromClaims(claims), nil
}

func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}
