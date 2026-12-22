package agent

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/strings77wzq/golem/internal/client/llm"
	"github.com/strings77wzq/golem/internal/config"
	"github.com/strings77wzq/golem/internal/log"
	"github.com/strings77wzq/golem/internal/store"
	"github.com/strings77wzq/golem/internal/tool"
)

func setupTestAgent(t *testing.T) (*Agent, Bus, *llm.MockProvider, *tool.Registry) {
	t.Helper()

	b := NewBus()
	registry := tool.NewRegistry()
	factory := llm.NewFactory()
	st := store.NewMemoryStore()
	log := log.NopLogger()
	cfg := config.DefaultConfig()
	cfg.Agents.Defaults.ModelName = "mock/test-model"

	mockProvider := llm.NewMockProvider("mock")
	factory.Register("mock", mockProvider)

	a := New(b, registry, factory, st, log, cfg)

	return a, b, mockProvider, registry
}

func startAgent(ctx context.Context, a *Agent) {
	go a.Start(ctx)
	time.Sleep(50 * time.Millisecond)
}

func TestAgentPureTextResponse(t *testing.T) {
	a, b, mockProvider, _ := setupTestAgent(t)
	defer b.Close()

	mockProvider.AddResponse(&llm.LLMResponse{
		Content: "Hello!",
	})

	outCh := b.Subscribe(TopicOutbound)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	startAgent(ctx, a)

	b.Publish(TopicInbound, InboundMessage{
		SessionID: "test-session",
		Content:   "Hi",
		Role:      RoleUser,
	})

	select {
	case raw := <-outCh:
		msg, ok := raw.(OutboundMessage)
		if !ok {
			t.Fatal("expected OutboundMessage")
		}
		if msg.Content != "Hello!" {
			t.Errorf("expected content 'Hello!', got %q", msg.Content)
		}
		if !msg.Done {
			t.Error("expected Done to be true")
		}
		if msg.Role != RoleAssistant {
			t.Errorf("expected role %v, got %v", RoleAssistant, msg.Role)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting for response")
	}
}

func TestAgentSingleToolCall(t *testing.T) {
	a, b, mockProvider, registry := setupTestAgent(t)
	defer b.Close()

	echoTool := &tool.MockTool{
		ToolName:        "echo",
		ToolDescription: "echoes input",
	}
	echoTool.ExecuteFn = func(ctx context.Context, args map[string]interface{}) (*tool.ToolResult, error) {
		return &tool.ToolResult{ForLLM: "echoed"}, nil
	}
	registry.Register(echoTool)

	mockProvider.AddResponse(&llm.LLMResponse{
		ToolCalls: []llm.ToolCall{
			{
				ID:        "call_1",
				Name:      "echo",
				Arguments: map[string]interface{}{"text": "hello"},
			},
		},
	})
	mockProvider.AddResponse(&llm.LLMResponse{
		Content: "I echoed your message",
	})

	outCh := b.Subscribe(TopicOutbound)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	startAgent(ctx, a)

	b.Publish(TopicInbound, InboundMessage{
		SessionID: "test-session",
		Content:   "echo hello",
		Role:      RoleUser,
	})

	select {
	case raw := <-outCh:
		msg, ok := raw.(OutboundMessage)
		if !ok {
			t.Fatal("expected OutboundMessage")
		}
		if msg.Content != "I echoed your message" {
			t.Errorf("expected content 'I echoed your message', got %q", msg.Content)
		}
		if !msg.Done {
			t.Error("expected Done to be true")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting for response")
	}
}

func TestAgentMultipleToolCalls(t *testing.T) {
	a, b, mockProvider, registry := setupTestAgent(t)
	defer b.Close()

	tool1 := &tool.MockTool{
		ToolName:        "tool1",
		ToolDescription: "first tool",
	}
	tool1Executed := false
	tool1.ExecuteFn = func(ctx context.Context, args map[string]interface{}) (*tool.ToolResult, error) {
		tool1Executed = true
		return &tool.ToolResult{ForLLM: "result1"}, nil
	}
	registry.Register(tool1)

	tool2 := &tool.MockTool{
		ToolName:        "tool2",
		ToolDescription: "second tool",
	}
	tool2Executed := false
	tool2.ExecuteFn = func(ctx context.Context, args map[string]interface{}) (*tool.ToolResult, error) {
		tool2Executed = true
		return &tool.ToolResult{ForLLM: "result2"}, nil
	}
	registry.Register(tool2)

	mockProvider.AddResponse(&llm.LLMResponse{
		ToolCalls: []llm.ToolCall{
			{ID: "call_1", Name: "tool1", Arguments: map[string]interface{}{}},
			{ID: "call_2", Name: "tool2", Arguments: map[string]interface{}{}},
		},
	})
	mockProvider.AddResponse(&llm.LLMResponse{
		Content: "Both tools executed",
	})

	outCh := b.Subscribe(TopicOutbound)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	startAgent(ctx, a)

	b.Publish(TopicInbound, InboundMessage{
		SessionID: "test-session",
		Content:   "run both tools",
		Role:      RoleUser,
	})

	select {
	case raw := <-outCh:
		msg, ok := raw.(OutboundMessage)
		if !ok {
			t.Fatal("expected OutboundMessage")
		}
		if msg.Content != "Both tools executed" {
			t.Errorf("expected content 'Both tools executed', got %q", msg.Content)
		}
		if !tool1Executed {
			t.Error("tool1 was not executed")
		}
		if !tool2Executed {
			t.Error("tool2 was not executed")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting for response")
	}
}

func TestAgentMaxIterations(t *testing.T) {
	a, b, mockProvider, registry := setupTestAgent(t)
	defer b.Close()

	a.maxToolIterations = 3

	dummyTool := &tool.MockTool{
		ToolName:        "dummy",
		ToolDescription: "dummy tool",
	}
	dummyTool.ExecuteFn = func(ctx context.Context, args map[string]interface{}) (*tool.ToolResult, error) {
		return &tool.ToolResult{ForLLM: "dummy result"}, nil
	}
	registry.Register(dummyTool)

	for i := 0; i < 3; i++ {
		mockProvider.AddResponse(&llm.LLMResponse{
			ToolCalls: []llm.ToolCall{
				{ID: "call_1", Name: "dummy", Arguments: map[string]interface{}{}},
			},
		})
	}

	outCh := b.Subscribe(TopicOutbound)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	startAgent(ctx, a)

	b.Publish(TopicInbound, InboundMessage{
		SessionID: "test-session",
		Content:   "loop forever",
		Role:      RoleUser,
	})

	select {
	case raw := <-outCh:
		msg, ok := raw.(OutboundMessage)
		if !ok {
			t.Fatal("expected OutboundMessage")
		}
		if msg.Content != "max tool iterations reached" {
			t.Errorf("expected 'max tool iterations reached', got %q", msg.Content)
		}
		if !msg.Done {
			t.Error("expected Done to be true")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting for response")
	}
}

func TestAgentToolNotFound(t *testing.T) {
	a, b, mockProvider, _ := setupTestAgent(t)
	defer b.Close()

	mockProvider.AddResponse(&llm.LLMResponse{
		ToolCalls: []llm.ToolCall{
			{ID: "call_1", Name: "nonexistent", Arguments: map[string]interface{}{}},
		},
	})
	mockProvider.AddResponse(&llm.LLMResponse{
		Content: "Tool not found, continuing",
	})

	outCh := b.Subscribe(TopicOutbound)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	startAgent(ctx, a)

	b.Publish(TopicInbound, InboundMessage{
		SessionID: "test-session",
		Content:   "use fake tool",
		Role:      RoleUser,
	})

	select {
	case raw := <-outCh:
		msg, ok := raw.(OutboundMessage)
		if !ok {
			t.Fatal("expected OutboundMessage")
		}
		if msg.Content != "Tool not found, continuing" {
			t.Errorf("expected 'Tool not found, continuing', got %q", msg.Content)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting for response")
	}
}

func TestAgentSessionPersistence(t *testing.T) {
	a, b, mockProvider, _ := setupTestAgent(t)
	defer b.Close()

	mockProvider.AddResponse(&llm.LLMResponse{
		Content: "First response",
	})
	mockProvider.AddResponse(&llm.LLMResponse{
		Content: "Second response",
	})

	outCh := b.Subscribe(TopicOutbound)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	startAgent(ctx, a)

	b.Publish(TopicInbound, InboundMessage{
		SessionID: "persistent-session",
		Content:   "First message",
		Role:      RoleUser,
	})

	<-outCh

	b.Publish(TopicInbound, InboundMessage{
		SessionID: "persistent-session",
		Content:   "Second message",
		Role:      RoleUser,
	})

	<-outCh

	if mockProvider.CallCount != 2 {
		t.Errorf("expected 2 LLM calls, got %d", mockProvider.CallCount)
	}

	lastMessages := mockProvider.LastMessages
	if len(lastMessages) < 3 {
		t.Fatalf("expected at least 3 messages in history, got %d", len(lastMessages))
	}

	userMessageCount := 0
	for _, msg := range lastMessages {
		if msg.Role == llm.RoleUser {
			userMessageCount++
		}
	}
	if userMessageCount != 2 {
		t.Errorf("expected 2 user messages in history, got %d", userMessageCount)
	}
}

func TestAgentSystemPrompt(t *testing.T) {
	b := NewBus()
	defer b.Close()

	registry := tool.NewRegistry()
	factory := llm.NewFactory()
	st := store.NewMemoryStore()
	log := log.NopLogger()
	cfg := config.DefaultConfig()
	cfg.Agents.Defaults.ModelName = "mock/test-model"

	mockProvider := llm.NewMockProvider("mock")
	factory.Register("mock", mockProvider)

	customPrompt := "You are a helpful assistant"
	a := New(b, registry, factory, st, log, cfg, WithSystemPrompt(customPrompt))

	mockProvider.AddResponse(&llm.LLMResponse{
		Content: "Hello",
	})

	outCh := b.Subscribe(TopicOutbound)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	startAgent(ctx, a)

	b.Publish(TopicInbound, InboundMessage{
		SessionID: "test-session",
		Content:   "Hi",
		Role:      RoleUser,
	})

	<-outCh

	lastMessages := mockProvider.LastMessages
	if len(lastMessages) < 2 {
		t.Fatalf("expected at least 2 messages, got %d", len(lastMessages))
	}

	if lastMessages[0].Role != llm.RoleSystem {
		t.Errorf("expected first message to be system, got %v", lastMessages[0].Role)
	}
	if !strings.Contains(lastMessages[0].Content, customPrompt) {
		t.Errorf("expected system prompt to contain %q, got %q", customPrompt, lastMessages[0].Content)
	}
}

func TestAgentToolForUserOutput(t *testing.T) {
	a, b, mockProvider, registry := setupTestAgent(t)
	defer b.Close()

	verboseTool := &tool.MockTool{
		ToolName:        "verbose",
		ToolDescription: "verbose tool",
	}
	verboseTool.ExecuteFn = func(ctx context.Context, args map[string]interface{}) (*tool.ToolResult, error) {
		return &tool.ToolResult{
			ForLLM:  "LLM sees this",
			ForUser: "User sees this",
			Silent:  false,
		}, nil
	}
	registry.Register(verboseTool)

	mockProvider.AddResponse(&llm.LLMResponse{
		ToolCalls: []llm.ToolCall{
			{ID: "call_1", Name: "verbose", Arguments: map[string]interface{}{}},
		},
	})
	mockProvider.AddResponse(&llm.LLMResponse{
		Content: "Final response",
	})

	outCh := b.Subscribe(TopicOutbound)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	startAgent(ctx, a)

	b.Publish(TopicInbound, InboundMessage{
		SessionID: "test-session",
		Content:   "run verbose tool",
		Role:      RoleUser,
	})

	var messages []OutboundMessage
	timeout := time.After(2 * time.Second)

	for len(messages) < 2 {
		select {
		case raw := <-outCh:
			msg, ok := raw.(OutboundMessage)
			if !ok {
				t.Fatal("expected OutboundMessage")
			}
			messages = append(messages, msg)
		case <-timeout:
			t.Fatalf("timeout waiting for messages, got %d", len(messages))
		}
	}

	if messages[0].Content != "User sees this" {
		t.Errorf("expected first message 'User sees this', got %q", messages[0].Content)
	}
	if messages[0].Role != RoleTool {
		t.Errorf("expected first message role %v, got %v", RoleTool, messages[0].Role)
	}
	if messages[0].Done {
		t.Error("expected first message Done to be false")
	}

	if messages[1].Content != "Final response" {
		t.Errorf("expected second message 'Final response', got %q", messages[1].Content)
	}
	if !messages[1].Done {
		t.Error("expected second message Done to be true")
	}
}

func TestAgentHandleMessage(t *testing.T) {
	a, b, mockProvider, _ := setupTestAgent(t)
	defer b.Close()

	mockProvider.AddResponse(&llm.LLMResponse{Content: "Direct reply"})

	ctx := context.Background()
	got, err := a.HandleMessage(ctx, "sess-direct", "Hello")
	if err != nil {
		t.Fatalf("HandleMessage error: %v", err)
	}
	if got != "Direct reply" {
		t.Errorf("HandleMessage = %q, want %q", got, "Direct reply")
	}
}

func TestAgentHandleMessageStream(t *testing.T) {
	a, b, mockProvider, _ := setupTestAgent(t)
	defer b.Close()

	mockProvider.AddResponse(&llm.LLMResponse{Content: "Hello streaming world"})

	ctx := context.Background()
	tokens := make(chan string, 32)
	errCh := make(chan error, 1)

	go func() {
		errCh <- a.HandleMessageStream(ctx, "sess-stream", "Hello", tokens)
	}()

	var collected []string
	for tok := range tokens {
		collected = append(collected, tok)
	}
	if err := <-errCh; err != nil {
		t.Fatalf("HandleMessageStream error: %v", err)
	}
	if len(collected) == 0 {
		t.Fatal("expected streaming tokens, got none")
	}

	full := ""
	for _, tok := range collected {
		full += tok
	}
	if full != "Hello streaming world" {
		t.Errorf("reassembled content = %q, want %q", full, "Hello streaming world")
	}
}

func TestAgentHandleMessageStreamWithTools(t *testing.T) {
	a, b, mockProvider, registry := setupTestAgent(t)
	defer b.Close()

	called := false
	echoTool := &tool.MockTool{
		ToolName:        "echo",
		ToolDescription: "echoes input",
	}
	echoTool.ExecuteFn = func(ctx context.Context, args map[string]interface{}) (*tool.ToolResult, error) {
		called = true
		return &tool.ToolResult{ForLLM: "echoed"}, nil
	}
	registry.Register(echoTool)

	mockProvider.AddResponse(&llm.LLMResponse{
		ToolCalls: []llm.ToolCall{
			{ID: "c1", Name: "echo", Arguments: map[string]interface{}{"text": "hi"}},
		},
	})
	mockProvider.AddResponse(&llm.LLMResponse{Content: "Tool done"})

	ctx := context.Background()
	tokens := make(chan string, 32)
	errCh := make(chan error, 1)
	go func() {
		errCh <- a.HandleMessageStream(ctx, "sess-tool-stream", "echo hi", tokens)
	}()

	var collected []string
	for tok := range tokens {
		collected = append(collected, tok)
	}
	if err := <-errCh; err != nil {
		t.Fatalf("HandleMessageStream with tools error: %v", err)
	}
	if !called {
		t.Error("expected echo tool to be called")
	}
	full := ""
	for _, tok := range collected {
		full += tok
	}
	if full != "Tool done" {
		t.Errorf("final streamed content = %q, want %q", full, "Tool done")
	}
}

func TestAgentContextCancellation(t *testing.T) {
	a, b, mockProvider, _ := setupTestAgent(t)
	defer b.Close()

	mockProvider.AddResponse(&llm.LLMResponse{
		Content: "Hello",
	})

	ctx, cancel := context.WithCancel(context.Background())

	go a.Start(ctx)

	time.Sleep(100 * time.Millisecond)

	cancel()

	time.Sleep(100 * time.Millisecond)
}
