package main

import (
	"context"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/strings77wzq/golem/internal/agent"
	logger "github.com/strings77wzq/golem/internal/log"
	"github.com/strings77wzq/golem/internal/store"
	"github.com/strings77wzq/golem/internal/tool"
	gateway "github.com/strings77wzq/golem/internal/transport/http"
)

func newGatewayCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "gateway",
		GroupID: "agent",
		Short:   "Start the HTTP gateway server",
		Long:    "Start the HTTP gateway server for agent communication",
		RunE:    runGateway,
	}

	cmd.Flags().String("addr", "", "Listen address (overrides config, e.g. 127.0.0.1:18790)")
	cmd.Flags().Bool("no-tools", false, "Disable agent tools to allow multi-chunk SSE streaming")
	cmd.Flags().String("auth-token", "", "API token for authentication (overrides GOLEM_AUTH_TOKEN and config)")
	cmd.Flags().Int("rate-limit", 100, "Rate limit requests per second")

	return cmd
}

func runGateway(cmd *cobra.Command, _ []string) error {
	cfg, _, err := loadConfig(cmd)
	if err != nil {
		return err
	}

	log := logger.New(logger.DefaultOptions())
	b := agent.NewBus()
	b.SetOnDropped(func(topic string, count int) {
		log.Warn("bus message dropped", "topic", topic, "count", count)
	})

	var registry *tool.Registry
	if noTools, _ := cmd.Flags().GetBool("no-tools"); noTools {
		registry = tool.NewRegistry()
	} else {
		workspace, _ := os.Getwd()
		registry = buildTools(workspace)
	}

	factory := buildProviders(cfg)

	sqliteStore, err := openSessionStore(cmd)
	var sessionStore store.SessionStore
	if err != nil {
		log.Warn("SQLite session store unavailable, using in-memory", "err", err)
		sessionStore = store.NewMemoryStore()
	} else {
		defer sqliteStore.Close() //nolint:errcheck
		sessionStore = sqliteStore
	}

	ag := agent.New(b, registry, factory, sessionStore, log, cfg)

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	go ag.Start(ctx)

	serverCfg := gateway.DefaultServerConfig()
	serverCfg.Version = version
	if cfg.Gateway.Addr != "" {
		serverCfg.Addr = cfg.Gateway.Addr
	}
	if addrFlag := mustGetString(cmd, "addr"); addrFlag != "" {
		serverCfg.Addr = addrFlag
	}

	secCfg := gateway.DefaultSecurityConfig()
	authToken := mustGetString(cmd, "auth-token")
	if authToken == "" {
		authToken = os.Getenv("GOLEM_AUTH_TOKEN")
	}
	if authToken == "" {
		authToken = cfg.Gateway.AuthToken
	}
	if authToken != "" {
		secCfg.EnableAuth = true
		secCfg.AuthToken = authToken
	}

	if cmd.Flags().Changed("rate-limit") {
		rps, _ := cmd.Flags().GetInt("rate-limit")
		secCfg.EnableRateLimit = rps > 0
		if rps > 0 {
			secCfg.RateLimitRPS = float64(rps)
		}
	} else if cfg.Gateway.RateLimitRPS > 0 {
		secCfg.EnableRateLimit = true
		secCfg.RateLimitRPS = float64(cfg.Gateway.RateLimitRPS)
	}
	if cfg.Gateway.RateLimitBurst > 0 {
		secCfg.RateLimitBurst = cfg.Gateway.RateLimitBurst
	}

	if len(cfg.Gateway.AllowedOrigins) > 0 {
		secCfg.CORS = gateway.CORSConfig{
			AllowedOrigins: cfg.Gateway.AllowedOrigins,
			AllowedMethods: []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
			AllowedHeaders: []string{"Content-Type", "Authorization", "X-Request-ID"},
		}
	}

	server := gateway.NewServerWithSecurity(serverCfg, secCfg, ag, log)
	server.SetSessionStore(sessionStore)

	if len(cfg.ModelList) > 0 {
		models := make([]gateway.ModelListItem, 0, len(cfg.ModelList))
		for _, m := range cfg.ModelList {
			vendor := ""
			if parts := strings.SplitN(m.Model, "/", 2); len(parts) == 2 {
				vendor = parts[0]
			}
			models = append(models, gateway.ModelListItem{
				ID:     m.Model,
				Vendor: vendor,
			})
		}
		server.SetModelList(models)
	}

	log.Info("starting gateway server",
		"addr", serverCfg.Addr,
		"auth_enabled", secCfg.EnableAuth,
		"rate_limit_enabled", secCfg.EnableRateLimit,
	)
	if !secCfg.EnableAuth {
		log.Warn("Gateway running WITHOUT authentication")
	}

	go func() {
		<-ctx.Done()
		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), serverCfg.ShutdownTimeout)
		defer shutdownCancel()
		_ = server.Shutdown(shutdownCtx)
	}()

	return server.Start()
}
