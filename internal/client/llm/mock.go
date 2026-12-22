package llm

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/strings77wzq/golem/internal/tool"
)

// MockProvider is a configurable LLM provider for testing.
type MockProvider struct {
	mu           sync.Mutex
	responses    []*LLMResponse
	responseIdx  int
	CallCount    int
	LastMessages []Message
	LastModel    string
	LastTools    []tool.ToolDefinition
	ProviderName string
}

// NewMockProvider creates a new mock provider with the given name.
func NewMockProvider(name string) *MockProvider {
	return &MockProvider{
		ProviderName: name,
		responses:    make([]*LLMResponse, 0),
	}
}

// AddResponse queues a response to be returned by Chat.
func (m *MockProvider) AddResponse(resp *LLMResponse) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.responses = append(m.responses, resp)
}

// Chat returns the next queued response, or error if queue exhausted.
func (m *MockProvider) Chat(_ context.Context, messages []Message, toolDefs []tool.ToolDefinition, model string, _ *ChatOptions) (*LLMResponse, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.CallCount++
	m.LastMessages = messages
	m.LastModel = model
	m.LastTools = toolDefs

	if m.responseIdx >= len(m.responses) {
		return nil, fmt.Errorf("mock provider: no more responses queued (call count: %d)", m.CallCount)
	}

	resp := m.responses[m.responseIdx]
	m.responseIdx++
	return resp, nil
}

// Name returns the provider name.
func (m *MockProvider) Name() string {
	return m.ProviderName
}

// ChatStream streams the next queued response token-by-token.
func (m *MockProvider) ChatStream(ctx context.Context, messages []Message, toolDefs []tool.ToolDefinition, model string, opts *ChatOptions, onToken func(token string)) (*LLMResponse, error) {
	resp, err := m.Chat(ctx, messages, toolDefs, model, opts)
	if err != nil {
		return nil, err
	}

	if onToken != nil && resp.Content != "" {
		for _, token := range splitMockTokens(resp.Content) {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			default:
			}
			onToken(token)
		}
	}

	return resp, nil
}

func splitMockTokens(content string) []string {
	parts := strings.Fields(content)
	if len(parts) == 0 {
		if content == "" {
			return nil
		}
		return []string{content}
	}

	tokens := make([]string, 0, len(parts))
	for i, part := range parts {
		token := part
		if i < len(parts)-1 {
			token += " "
		}
		tokens = append(tokens, token)
	}
	return tokens
}

// EchoProvider is a stateless mock provider used as the out-of-the-box default
// when no external LLM API key is configured.
type EchoProvider struct {
	name string
}

// NewEchoProvider creates a stateless echo provider for out-of-the-box local runs.
func NewEchoProvider(name string) *EchoProvider {
	return &EchoProvider{name: name}
}

// Name returns the provider name.
func (e *EchoProvider) Name() string {
	return e.name
}

// Chat echoes the last user message with a [mock] prefix.
func (e *EchoProvider) Chat(_ context.Context, messages []Message, _ []tool.ToolDefinition, model string, _ *ChatOptions) (*LLMResponse, error) {
	reply := "[mock] ready (configure ~/.golem/config.json or run 'golem init' to connect a real LLM)"
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i].Role == RoleUser && messages[i].Content != "" {
			reply = "[mock] " + messages[i].Content
			break
		}
	}
	return &LLMResponse{
		Content:    reply,
		Model:      model,
		StopReason: "end_turn",
	}, nil
}

// ChatStream streams the echo response token-by-token.
func (e *EchoProvider) ChatStream(ctx context.Context, messages []Message, toolDefs []tool.ToolDefinition, model string, opts *ChatOptions, onToken func(token string)) (*LLMResponse, error) {
	resp, err := e.Chat(ctx, messages, toolDefs, model, opts)
	if err != nil {
		return nil, err
	}
	if onToken != nil && resp.Content != "" {
		for _, tok := range splitMockTokens(resp.Content) {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			onToken(tok)
		}
	}
	return resp, nil
}
