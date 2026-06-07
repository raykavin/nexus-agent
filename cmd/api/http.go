package main

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/raykavin/nexus/internal/agent"
	"github.com/raykavin/nexus/internal/handlers"
	"github.com/raykavin/nexus/internal/port"
	"github.com/raykavin/nexus/internal/streaming"
	"github.com/raykavin/nexus/pkg/telemetry"
)

// HTTP server & router

func buildRouter(
	cfg port.ConfigProvider,
	agentInstance *agent.Agent,
	streamer *streaming.Streamer,
	log port.Logger,
	tel *telemetry.Runtime,
) *gin.Engine {
	gin.SetMode(gin.ReleaseMode)
	router := gin.New()
	router.Use(gin.Recovery())
	router.Use(rateLimitMiddleware())
	router.Use(corsMiddleware(cfg.GetServer().GetAllowedOrigins()...))
	router.Use(requestIDMiddleware())
	if maxBody := cfg.GetServer().GetMaxBodyBytes(); maxBody > 0 {
		router.Use(bodySizeLimitMiddleware(maxBody))
	}

	if tel != nil {
		router.Use(tel.TracingMiddleware())
		router.Use(tel.HTTPMetricsMiddleware())
	}
	router.Use(loggingMiddleware(log))

	router.POST("/chat", handlers.ChatHandler(cfg.GetServer(), agentInstance, log))
	router.POST("/chat/stream", handlers.StreamHandler(cfg.GetServer(), streamer, agentInstance, log))
	router.GET("/health", handlers.HealthHandler(cfg, agentInstance))
	router.GET("/health/live", handlers.LiveHandler())
	router.GET("/health/ready", handlers.ReadyHandler(agentInstance))
	router.GET("/metrics", handlers.MetricsHandler(agentInstance))
	router.POST("/knowledge/ingest", handlers.IngestHandler(cfg.GetServer(), agentInstance, log))

	if cfg.GetApproval().IsEnabled() {
		approvalStore := agent.DefaultApprovalStore()
		router.GET("/tools/approvals", handlers.PendingApprovalsHandler(approvalStore))
		router.POST("/tools/approvals/:id/approve", handlers.ApproveHandler(approvalStore))
		router.POST("/tools/approvals/:id/reject", handlers.RejectHandler(approvalStore))
	}

	return router
}

func buildHTTPServer(srvCfg port.ServerConfigProvider, handler http.Handler) *http.Server {
	return &http.Server{
		Addr:         ":" + strconv.Itoa(int(srvCfg.GetPort())),
		Handler:      handler,
		ReadTimeout:  srvCfg.GetReadTimeout(),
		WriteTimeout: srvCfg.GetWriteTimeout(),
		IdleTimeout:  srvCfg.GetIdleTimeout(),
	}
}
