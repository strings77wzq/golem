package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/google/uuid"
	"github.com/spf13/cobra"

	"github.com/strings77wzq/golem/internal/agent"
	"github.com/strings77wzq/golem/internal/client/db"
	"github.com/strings77wzq/golem/internal/client/llm"
	_ "github.com/strings77wzq/golem/internal/client/llm/anthropic"
	_ "github.com/strings77wzq/golem/internal/client/llm/ollama"
	_ "github.com/strings77wzq/golem/internal/client/llm/openai"
	"github.com/strings77wzq/golem/internal/config"
	logger "github.com/strings77wzq/golem/internal/log"
	"github.com/strings77wzq/golem/internal/store"
	"github.com/strings77wzq/golem/internal/tool"
	"github.com/strings77wzq/golem/internal/tool/database"
	toolexec "github.com/strings77wzq/golem/internal/tool/exec"
	"github.com/strings77wzq/golem/internal/tool/file"
	"github.com/strings77wzq/golem/internal/tool/think"
	"github.com/strings77wzq/golem/internal/tool/websearch"
	"github.com/strings77wzq/golem/internal/transport/tui"
)

func newAgentCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "agent",
		GroupID: "agent",
		Short:   "Start the AI agent",
		Long:    "Start the Golem AI agent process",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runAgent(cmd)
		},
	}
	cmd.Flags().StringP("message", "m", "", "Send a single message and exit")
	cmd.Flags().StringP("model", "M", "", "Model to use (overrides config default)")
	cmd.Flags().StringP("continue", "C", "", `Resume a session ("last" or session-id)`)
	cmd.Flags().Bool("no-tui", false, "Use plain interactive mode instead of TUI")
	cmd.Flags().String("db", "", "Database path (SQLite) for SQL tools")
	cmd.Flags().String("sandbox", "", "Sandbox config: JSON with allowed/denied paths and commands")
	cmd.Flags().Bool("json-events", false, "Emit structured JSON events to stderr for each tool call")
	return cmd
}

func runAgent(cmd *cobra.Command) error {
	message, _ := cmd.Flags().GetString("message")
	modelFlag, _ := cmd.Flags().GetString("model")
	continueFlag, _ := cmd.Flags().GetString("continue")
	noTUI, _ := cmd.Flags().GetBool("no-tui")
	dbFlag, _ := cmd.Flags().GetString("db")
	jsonEvents, _ := cmd.Flags().GetBool("json-events")

	cfg, yamlDBPath, err := loadConfig(cmd)
	if err != nil {
		return err
	}
	if dbFlag == "" {
		dbFlag = yamlDBPath
	}

	log := logger.New(logger.DefaultOptions())

	if modelFlag != "" {
		if _, findErr := cfg.FindModel(modelFlag); findErr != nil {
			return fmt.Errorf("model %q not found in config; available: %s", modelFlag, listModelNames(cfg))
		}
		cfg.Agents.Defaults.ModelName = modelFlag
	}

	b := agent.NewBus()
	b.SetOnDropped(func(topic string, count int) {
		log.Warn("bus message dropped", "topic", topic, "count", count)
	})

	workspace, _ := os.Getwd()
	var execOpts []toolexec.Option
	if sandboxFlag := mustGetString(cmd, "sandbox"); sandboxFlag != "" {
		sandboxCfg, sandboxErr := toolexec.ParseSandboxConfig(sandboxFlag)
		if sandboxErr != nil {
			return fmt.Errorf("parsing sandbox config: %w", sandboxErr)
		}
		execOpts = append(execOpts, toolexec.WithValidator(toolexec.NewSandbox(*sandboxCfg)))
		log.Info("exec sandbox enabled")
	}

	registry := buildTools(workspace, execOpts...)
	if dbFlag != "" {
		auditFn := func(entry database.AuditEntry) {
			log.WithComponent(logger.ComponentAgent).Info("db audit",
				"operation", entry.Operation,
				"database", entry.Database,
				"table", entry.Table,
				"sql", entry.SQL,
				"status", entry.Status,
				"affected_rows", entry.AffectedRows,
				"rollback_sql", entry.RollbackSQL,
				"trace_id", entry.TraceID,
			)
		}
		dbReg, dbTools := buildDBTools(dbFlag, auditFn)
		if dbReg != nil {
			defer dbReg.Close() //nolint:errcheck
		}
		if dbTools != nil {
			for _, t := range dbTools.ListTools() {
				if regErr := registry.Register(t); regErr != nil {
					log.Warn("failed to register DB tool", "tool", t.Name(), "error", regErr)
				}
			}
			log.Info("loaded database tools", "db", dbFlag, "tools", dbTools.Count())
		}
		if registry.Has("web_search") {
			registry.Remove("web_search")
			log.Info("removed web_search tool (database mode)")
		}
	}

	factory := buildProviders(cfg)

	sqliteStore, err := openSessionStore(cmd)
	var sessionStore store.SessionStore
	if err != nil {
		log.Warn("SQLite session store unavailable, using in-memory (sessions will not persist across restarts)", "err", err)
		sessionStore = store.NewMemoryStore()
	} else {
		defer sqliteStore.Close() //nolint:errcheck
		sessionStore = sqliteStore
	}

	systemPrompt := cfg.Agents.Defaults.SystemPrompt
	if dbFlag != "" {
		systemPrompt += "\n\n## CRITICAL: Data Integrity Rules\n" +
			"- You are connected to a database. ALL data answers MUST come from the database.\n" +
			"- IGNORE your training data for any data that exists in the database.\n" +
			"- When the database returns specific numbers, use those EXACT numbers.\n" +
			"- NEVER substitute database values with values from your training data.\n" +
			"- If you need data, query the database first. Do NOT use your training knowledge.\n" +
			"- The database is the single source of truth. Your training data may be outdated or wrong."
	}

	compactor := agent.NewCompactor(llm.NewEchoProvider("compact"), cfg.Agents.Defaults.ModelName)
	if compactorProvider, _, compErr := factory.GetProviderForModel(cfg.Agents.Defaults.ModelName); compErr == nil {
		compactor = agent.NewCompactor(compactorProvider, cfg.Agents.Defaults.ModelName)
	}

	ag := agent.New(b, registry, factory, sessionStore, log, cfg,
		agent.WithSystemPrompt(systemPrompt),
		agent.WithCompactor(compactor),
	)

	var sessionID string
	if continueFlag != "" {
		sessionID, err = resolveSessionID(sessionStore, continueFlag)
		if err != nil {
			return err
		}
		log.Info("resuming session", "id", sessionID)
	}

	if !isInputTTY() {
		stdinContent, readErr := readStdin()
		if readErr != nil {
			return fmt.Errorf("reading stdin: %w", readErr)
		}
		stdinContent = strings.TrimSpace(stdinContent)
		if stdinContent != "" {
			if message != "" {
				message = message + "\n\n" + stdinContent
			} else {
				message = stdinContent
			}
		}
	}

	return dispatchAgent(ag, b, message, sessionID, noTUI, jsonEvents)
}

func dispatchAgent(ag *agent.Agent, b agent.Bus, message, sessionID string, noTUI, jsonEvents bool) error {
	if message != "" {
		if jsonEvents {
			return runAgentOneShotWithEvents(ag, b, message, sessionID)
		}
		return runAgentOneShot(ag, b, message, sessionID)
	}
	if !isInputTTY() {
		return fmt.Errorf("no input: use -m flag or pipe content via stdin")
	}
	if !noTUI {
		return runAgentTUI(ag, sessionID)
	}
	return runAgentInteractive(ag, b, sessionID)
}

func buildTools(workspace string, execOpts ...toolexec.Option) *tool.Registry {
	registry := tool.NewRegistry()
	_ = registry.Register(think.New())
	_ = registry.Register(toolexec.New(workspace, execOpts...))
	_ = registry.Register(file.NewFileReadTool(workspace))
	_ = registry.Register(file.NewFileWriteTool(workspace))
	_ = registry.Register(file.NewFileListTool(workspace))
	_ = registry.Register(websearch.New())
	return registry
}

func buildDBTools(dbPath string, auditFn func(entry database.AuditEntry)) (*db.Registry, *tool.Registry) {
	if dbPath == "" {
		return nil, nil
	}

	dbRegistry := db.NewRegistry()
	driverName := "default"
	driver := db.NewSQLiteDriver(driverName, dbPath)
	if err := driver.Connect(context.Background()); err != nil {
		fmt.Fprintf(os.Stderr, "Warning: failed to connect to database %s: %v\n", dbPath, err)
		return nil, nil
	}
	_ = dbRegistry.RegisterSQL(driverName, driver)
	dbRegistry.SetDefault(driverName)

	reg := tool.NewRegistry()
	sqlTool := database.NewSQLQueryTool(dbRegistry)
	if auditFn != nil {
		sqlTool.SetAuditFunc(auditFn)
	}
	_ = reg.Register(sqlTool)
	_ = reg.Register(database.NewSQLSchemaTool(dbRegistry))
	_ = reg.Register(database.NewSQLAnalyzeTool(dbRegistry))
	return dbRegistry, reg
}

func buildProviders(cfg *config.Config) *llm.Factory {
	factory := llm.NewFactory()
	registered := make(map[string]bool)

	for _, entry := range cfg.ModelList {
		vendor := entry.Vendor()
		if registered[vendor] {
			continue
		}
		registered[vendor] = true

		if vendor == "mock" {
			factory.Register(vendor, llm.NewEchoProvider("mock"))
			continue
		}

		provider, err := llm.GlobalRegistry.Create(llm.ProviderConfig{
			Vendor:  vendor,
			APIKey:  entry.APIKey,
			APIBase: entry.APIBase,
		})
		if err != nil {
			continue
		}
		factory.Register(vendor, llm.NewRetryProvider(provider, llm.RetryConfig{}))
	}

	if !registered["mock"] {
		factory.Register("mock", llm.NewEchoProvider("mock"))
	}

	return factory
}

func loadConfig(cmd *cobra.Command) (*config.Config, string, error) {
	configPath, err := getConfigPath(cmd)
	if err != nil {
		return nil, "", err
	}
	cfg, dbPath, err := config.LoadAny(configPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return config.DefaultConfig(), "", nil
		}
		return nil, "", err
	}
	return cfg, dbPath, nil
}

func resolveSessionID(st store.SessionStore, flag string) (string, error) {
	if flag != "last" {
		if _, ok := st.Get(flag); !ok {
			return "", fmt.Errorf("session %q not found", flag)
		}
		return flag, nil
	}
	sessions := st.List()
	if len(sessions) == 0 {
		return "", fmt.Errorf("no sessions to resume")
	}
	latest := sessions[0]
	for _, s := range sessions[1:] {
		if s.UpdatedAt.After(latest.UpdatedAt) {
			latest = s
		}
	}
	return latest.ID, nil
}

func listModelNames(cfg *config.Config) string {
	names := make([]string, 0, len(cfg.ModelList))
	for _, entry := range cfg.ModelList {
		names = append(names, entry.ModelName)
	}
	return strings.Join(names, ", ")
}

func mustGetString(cmd *cobra.Command, name string) string {
	v, _ := cmd.Flags().GetString(name)
	return v
}

func runAgentOneShot(ag *agent.Agent, _ agent.Bus, message string, existingSessionID string) error {
	sessionID := existingSessionID
	if sessionID == "" {
		sessionID = uuid.New().String()
	}

	response, err := ag.HandleMessage(context.Background(), sessionID, message)
	if err != nil {
		return err
	}
	fmt.Print(response)
	fmt.Println()
	return nil
}

type jsonEvent struct {
	Type       string `json:"type"`
	ToolName   string `json:"tool_name,omitempty"`
	ToolInput  string `json:"tool_input,omitempty"`
	ToolOutput string `json:"tool_output,omitempty"`
}

func runAgentOneShotWithEvents(ag *agent.Agent, _ agent.Bus, message string, existingSessionID string) error {
	sessionID := existingSessionID
	if sessionID == "" {
		sessionID = uuid.New().String()
	}

	emitFunc := func(msg agent.OutboundMessage) {
		var evt jsonEvent
		switch msg.Role {
		case agent.RoleTool:
			evt = jsonEvent{Type: "tool_result", ToolName: msg.ToolName, ToolOutput: msg.Content}
		case agent.RoleProgress:
			if msg.ProgressType == agent.ProgressToolCall {
				evt = jsonEvent{Type: "tool_call", ToolName: msg.ToolName}
			}
		}
		if evt.Type != "" {
			data, _ := json.Marshal(evt)
			fmt.Fprintln(os.Stderr, string(data))
		}
	}

	response, err := ag.HandleMessageWithEvents(context.Background(), sessionID, message, emitFunc)
	if err != nil {
		return err
	}
	fmt.Print(response)
	fmt.Println()
	return nil
}

func runAgentInteractive(ag *agent.Agent, b agent.Bus, existingSessionID string) error {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	go ag.Start(ctx)

	sessionID := existingSessionID
	if sessionID == "" {
		sessionID = uuid.New().String()
	}
	outCh := b.Subscribe(agent.TopicOutbound)
	defer b.Unsubscribe(agent.TopicOutbound, outCh)

	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case raw := <-outCh:
				outMsg, ok := raw.(agent.OutboundMessage)
				if !ok || outMsg.SessionID != sessionID {
					continue
				}
				fmt.Print(outMsg.Content)
				if outMsg.Done {
					printUsage(outMsg.Usage)
					fmt.Printf("\n> ")
				}
			}
		}
	}()

	fmt.Println("Interactive mode: type messages, Ctrl+C to quit")
	fmt.Printf("> ")

	scanner := bufio.NewScanner(os.Stdin)
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			fmt.Printf("> ")
			continue
		}

		b.Publish(agent.TopicInbound, agent.InboundMessage{
			SessionID: sessionID,
			Content:   line,
			Role:      agent.RoleUser,
		})
	}

	if err := scanner.Err(); err != nil {
		return err
	}

	<-ctx.Done()
	return nil
}

func runAgentTUI(ag *agent.Agent, sessionID string) error {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	go ag.Start(ctx)

	if sessionID == "" {
		sessionID = uuid.New().String()
	}
	return tui.Run(ctx, sessionID, ag)
}

func printUsage(u *agent.TokenUsage) {
	if u == nil {
		return
	}
	fmt.Fprintf(os.Stderr, "\n[tokens: %d prompt + %d completion = %d total]",
		u.PromptTokens, u.CompletionTokens, u.TotalTokens)
}
