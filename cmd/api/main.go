package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	stdlog "log"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	mcpserver "github.com/raykavin/gomcp/server"
	"github.com/raykavin/nexus/internal/config"
	"github.com/raykavin/nexus/internal/logger"
	"github.com/raykavin/nexus/internal/port"
	"github.com/raykavin/nexus/internal/streaming"
	"github.com/raykavin/nexus/internal/tools"
	"github.com/raykavin/nexus/pkg/telemetry"

	"github.com/google/uuid"
	"github.com/raykavin/gorag/engine"

	"github.com/gin-gonic/gin"
)

// Constants

const (
	appName         = "ai-chatbot"
	appVersion      = "1.0.0"
	startupTimeout  = 2 * time.Minute
	shutdownTimeout = 30 * time.Second
)

// CLI flags

var (
	configFile  = flag.String("config", "config.yaml", "Path to the configuration file, supports: (YAML, YML, TOML, JSON)")
	watchConfig = flag.Bool("watch-config", false, "Watch configuration file for changes")
)

// Entry point
func main() {
	flag.Parse()

	cfg, err := config.Load(*configFile, *watchConfig)
	if err != nil {
		stdlog.Fatalf("failed loading config: %v", err)
	}

	log, err := setupLogger(cfg.GetLogLevel())
	if err != nil {
		stdlog.Fatalf("failed creating logger: %v", err)
	}

	ctx, stop := listenOSInterrupt()
	defer stop()

	if err := run(ctx, cfg, log); err != nil {
		log.WithError(err).Fatal("Application stopped with error")
	}
}

// Application lifecycle
func run(ctx context.Context, cfg port.ConfigProvider, log port.Logger) error {
	adapters := registeredLLMAdapters()

	if err := ensureProviderSystemPrompts(cfg, adapters); err != nil {
		return fmt.Errorf("failed to ensure system prompt files: %w", err)
	}
	logServerTimeoutWarnings(cfg.GetServer(), log)

	tel, err := initTelemetry(ctx, cfg, log)
	if err != nil {
		return err
	}
	if tel != nil {
		defer tel.shutdownFunc()
	}

	agentInstance, mcpSrv, ragEngine, err := buildAgent(ctx, cfg, adapters, log)
	if err != nil {
		return err
	}

	router := buildRouter(cfg, agentInstance, streaming.NewStreamer(agentInstance.LLM()), log, tel.runtime)
	httpSrv := buildHTTPServer(cfg.GetServer(), router)

	rootCtx, cancelRoot := context.WithCancel(context.Background())
	defer cancelRoot()

	startMCPServerIfEnabled(rootCtx, mcpSrv, cfg, log)

	httpErrCh := make(chan error, 1)
	go func() {
		logStartup(log, cfg, ragEngine, tel.runtime)
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			httpErrCh <- err
		}
	}()

	metricsErrCh := startMetricsServer(tel.runtime, log)

	select {
	case <-ctx.Done():
		log.Info("Shutdown signal received")
	case err := <-httpErrCh:
		cancelRoot()
		return fmt.Errorf("http server error: %w", err)
	case err := <-metricsErrCh:
		cancelRoot()
		return fmt.Errorf("metrics server error: %w", err)
	}

	cancelRoot()
	return shutdown(httpSrv, mcpSrv, log)
}

// Startup log

func logStartup(
	log port.Logger,
	cfg port.ConfigProvider,
	ragEngine *engine.RAGEngine,
	tel *telemetry.Runtime,
) {
	llmRoutingCfg := cfg.GetLLMRouting()
	lbCfg := llmRoutingCfg.GetLoadBalancing()
	ragCfg := cfg.GetRAG()
	ragEnabled := ragCfg.IsEnabled()
	ragChunks := 0
	if ragEngine != nil {
		ragChunks = ragEngine.ChunksLoaded()
	}
	qdrantCollection := ""
	if ragEnabled {
		qdrantCollection = ragCfg.GetQdrantCollection()
	}

	metricsAddr := ""
	if tel != nil {
		metricsAddr = tel.MetricsAddress()
	}
	ollamaModel := ""
	if provider := cfg.GetLLMProvider(string(port.LLMProviderOllama)); provider != nil {
		ollamaModel = provider.GetModel()
	}
	openAIModel := ""
	if provider := cfg.GetLLMProvider(string(port.LLMProviderOpenAI)); provider != nil {
		openAIModel = provider.GetModel()
	}
	openRouterModel := ""
	if provider := cfg.GetLLMProvider(string(port.LLMProviderOpenRouter)); provider != nil {
		openRouterModel = provider.GetModel()
	}

	log.WithField("port", cfg.GetServer().GetPort()).
		WithField("ollama_model", ollamaModel).
		WithField("openai_model", openAIModel).
		WithField("openrouter_model", openRouterModel).
		WithField("llm_routing_priority", strings.Join(llmRoutingCfg.GetPriority(), ",")).
		WithField("llm_routing_default_embedder", llmRoutingCfg.GetDefaultEmbedder()).
		WithField("llm_routing_capabilities", fmt.Sprintf("%v", buildRoutingCapabilitiesMap(cfg, registeredLLMAdapters()))).
		WithField("llm_routing_pinning_session", strconv.FormatBool(llmRoutingCfg.IsPinningSession())).
		WithField("llm_routing_load_balancing_enabled", strconv.FormatBool(lbCfg.IsEnabled())).
		WithField("llm_routing_load_balancing_mode", lbCfg.GetMode()).
		WithField("llm_routing_load_balancing_timeout", lbCfg.GetTimeout().String()).
		WithField("llm_routing_load_balancing_sessions", lbCfg.GetSessions()).
		WithField("goroutines", runtime.NumGoroutine()).
		WithField("rag_enabled", strconv.FormatBool(ragEnabled)).
		WithField("rag_chunks", ragChunks).
		WithField("mcp_enabled", strconv.FormatBool(cfg.GetMCP().IsServerEnabled())).
		WithField("telemetry_enabled", strconv.FormatBool(tel != nil)).
		WithField("qdrant_collection", qdrantCollection).
		WithField("telemetry_metrics_addr", metricsAddr).
		Debug("Starting HTTP server")
}

// Shutdown drains active connections and stops all subsystems.
// HTTP and MCP servers are stopped concurrently so both share the full
// shutdownTimeout. The Python worker pool is stopped after HTTP drains,
// ensuring no in-flight tool calls are killed mid-execution.
func shutdown(httpSrv *http.Server, mcpSrv *mcpserver.MCPServer, log port.Logger) error {
	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()

	var (
		mu   sync.Mutex
		errs error
	)
	addErr := func(err error) {
		mu.Lock()
		errs = errors.Join(errs, err)
		mu.Unlock()
	}

	var wg sync.WaitGroup

	wg.Add(1)
	go func() {
		defer wg.Done()
		log.Info("Stopping HTTP server")
		if err := httpSrv.Shutdown(shutdownCtx); err != nil {
			log.WithError(err).Error("HTTP server shutdown error")
			addErr(err)
		}
	}()

	if mcpSrv != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			log.Info("Stopping MCP server")
			if err := mcpSrv.Shutdown(shutdownCtx); err != nil {
				log.WithError(err).Error("MCP server shutdown error")
				addErr(err)
			}
		}()
	}

	wg.Wait()

	// Stop the Python worker pool after HTTP drains so no in-flight tool
	// calls are interrupted.
	tools.ShutdownGlobalPool()

	log.Info("Shutdown complete")
	return errs
}

// Middleware

// corsMiddleware sets CORS headers. When allowedOrigins is empty or contains
// "*", all origins are permitted. Otherwise only listed origins are reflected.
func corsMiddleware(allowedOrigins ...string) gin.HandlerFunc {
	allowAll := len(allowedOrigins) == 0
	originSet := make(map[string]struct{}, len(allowedOrigins))
	for _, o := range allowedOrigins {
		if o == "*" {
			allowAll = true
			break
		}
		originSet[o] = struct{}{}
	}

	return func(c *gin.Context) {
		origin := c.Request.Header.Get("Origin")
		if allowAll {
			c.Header("Access-Control-Allow-Origin", "*")
		} else if _, ok := originSet[origin]; ok {
			c.Header("Access-Control-Allow-Origin", origin)
			c.Header("Vary", "Origin")
		}
		c.Header("Access-Control-Allow-Methods", "GET,POST,OPTIONS")
		c.Header("Access-Control-Allow-Headers", "Content-Type,Authorization,X-Request-ID")
		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	}
}

// bodySizeLimitMiddleware caps incoming request bodies at maxBytes.
// Requests exceeding the limit are rejected with 413 by the framework.
func bodySizeLimitMiddleware(maxBytes int64) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBytes)
		c.Next()
	}
}

func requestIDMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		requestID := uuid.NewString()
		c.Set("request_id", requestID)
		c.Writer.Header().Set("X-Request-ID", requestID)
		c.Next()
	}
}

func loggingMiddleware(log port.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		log.WithField("method", c.Request.Method).
			WithField("path", c.Request.URL.Path).
			WithField("status", c.Writer.Status()).
			WithField("latency_ms", time.Since(start).Milliseconds()).
			WithField("request_id", c.GetString("request_id")).
			Info("HTTP Request")
	}
}

// Utilities
func setupLogger(level string) (port.Logger, error) {
	l, err := logger.New(&logger.Config{
		Level:          level,
		DateTimeLayout: "02/01/2006 15:04:05",
		Colored:        true,
		JSONFormat:     false,
		WriteToFile:    false,
	})
	if err != nil {
		return nil, fmt.Errorf("failed initializing log: %w", err)
	}
	return &logger.LoggerAdapter{ZerologExtension: l}, nil
}

func listenOSInterrupt() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGINT, syscall.SIGTERM)
}

func logServerTimeoutWarnings(srvCfg port.ServerConfigProvider, log port.Logger) {
	if wt := srvCfg.GetWriteTimeout(); wt > 0 && srvCfg.GetRequestTimeout() > wt {
		log.WithField("write_timeout", wt.String()).
			WithField("request_timeout", srvCfg.GetRequestTimeout().String()).
			Warn("server timeout mismatch may abort long non-streaming responses")
	}
}

func isClosedError(err error) bool {
	return strings.Contains(strings.ToLower(err.Error()), "closed")
}
