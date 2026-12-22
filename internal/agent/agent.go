package agent

import (
	"context"

	"github.com/strings77wzq/golem/internal/client/llm"
	"github.com/strings77wzq/golem/internal/config"
	"github.com/strings77wzq/golem/internal/log"
	"github.com/strings77wzq/golem/internal/store"
	"github.com/strings77wzq/golem/internal/tool"
)

const (
	DefaultMaxToolIterations = 25
	TopicInbound             = "inbound"
	TopicOutbound            = "outbound"
)

// Runner executes the agent's bus event loop until the context is cancelled.
type Runner interface {
	Start(ctx context.Context)
}

// MessageHandler provides direct request/response handling for HTTP and TUI transports.
type MessageHandler interface {
	HandleMessage(ctx context.Context, sessionID string, message string) (string, error)
	HandleMessageStream(ctx context.Context, sessionID string, message string, tokens chan<- string) error
	HandleMessageStreamWithProgress(ctx context.Context, sessionID string, message string, tokens chan<- string, progress chan<- OutboundMessage) error
	HandleCompact(ctx context.Context, sessionID string) (string, error)
	HandleFork(ctx context.Context, originalSessionID string, upToIndex int, newMessage string) (string, error)
}

// Agent coordinates the ReAct loop, tool execution, context window, and sessions.
type Agent struct {
	bus               Bus
	toolRegistry      *tool.Registry
	providerFactory   *llm.Factory
	sessionStore      store.SessionStore
	contextManager    *ContextManager
	logger            log.Logger
	config            *config.Config
	systemPrompt      string
	maxToolIterations int
	tracker           *Tracker
	compactor         *Compactor
}

// Option configures optional fields on Agent.
type Option func(*Agent)

// WithMaxToolIterations sets the maximum number of ReAct loop iterations per turn.
func WithMaxToolIterations(n int) Option {
	return func(a *Agent) {
		a.maxToolIterations = n
	}
}

// WithSystemPrompt sets the base system prompt.
func WithSystemPrompt(prompt string) Option {
	return func(a *Agent) {
		a.systemPrompt = prompt
	}
}

// WithTracker sets the token usage tracker.
func WithTracker(tracker *Tracker) Option {
	return func(a *Agent) {
		a.tracker = tracker
	}
}

// WithCompactor sets the LLM-driven session compactor.
func WithCompactor(compactor *Compactor) Option {
	return func(a *Agent) {
		a.compactor = compactor
	}
}

// New constructs an Agent with all required runtime dependencies.
func New(
	b Bus,
	registry *tool.Registry,
	factory *llm.Factory,
	st store.SessionStore,
	l log.Logger,
	cfg *config.Config,
	opts ...Option,
) *Agent {
	totalTokens := cfg.Agents.Defaults.MaxTokens
	if totalTokens <= 0 {
		totalTokens = 8192
	}

	a := &Agent{
		bus:               b,
		toolRegistry:      registry,
		providerFactory:   factory,
		sessionStore:      st,
		logger:            l.WithComponent(log.ComponentAgent),
		contextManager:    NewContextManager(totalTokens, cfg.Agents.Defaults.SystemPrompt),
		config:            cfg,
		systemPrompt:      cfg.Agents.Defaults.SystemPrompt,
		maxToolIterations: DefaultMaxToolIterations,
		tracker:           NewTracker(),
	}

	for _, opt := range opts {
		opt(a)
	}

	return a
}

// Start subscribes to TopicInbound and handles messages until ctx is cancelled.
func (a *Agent) Start(ctx context.Context) {
	a.logger.Info("agent started")
	defer a.logger.Info("agent stopped")

	ch := a.bus.Subscribe(TopicInbound)
	defer a.bus.Unsubscribe(TopicInbound, ch)

	for {
		select {
		case <-ctx.Done():
			return
		case raw := <-ch:
			msg, ok := raw.(InboundMessage)
			if !ok {
				a.logger.Error("invalid inbound message type", nil)
				continue
			}
			a.handleMessage(ctx, msg)
		}
	}
}

var _ Runner = (*Agent)(nil)
var _ MessageHandler = (*Agent)(nil)
