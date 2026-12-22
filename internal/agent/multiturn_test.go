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

type echoTool struct{}

func (e *echoTool) Name() string        { return "echo" }
func (e *echoTool) Description() string { return "Echoes input" }
func (e *echoTool) Parameters() []tool.ToolParameter {
	return []tool.ToolParameter{{Name: "input", Type: "string", Description: "Input to echo", Required: true}}
}
func (e *echoTool) Execute(ctx context.Context, args map[string]interface{}) (*tool.ToolResult, error) {
	input, _ := args["input"].(string)
	return &tool.ToolResult{ForLLM: "echoed: " + input, ForUser: input}, nil
}

func setupMultiTurnAgent(t *testing.T) (*Agent, Bus, *llm.MockProvider, *tool.Registry) {
	t.Helper()
	registry := tool.NewRegistry()
	registry.Register(&echoTool{})

	mockProvider := llm.NewMockProvider("mock")
	factory := llm.NewFactory()
	factory.Register("mock", mockProvider)

	cfg := &config.Config{
		Agents: config.AgentConfig{
			Defaults: config.AgentDefaults{
				ModelName:    "mock/echo",
				MaxTokens:    4096,
				SystemPrompt: "You are a helpful assistant.",
			},
		},
	}

	b := NewBus()
	st := store.NewMemoryStore()
	log := log.New(log.DefaultOptions())

	a := New(b, registry, factory, st, log, cfg)
	return a, b, mockProvider, registry
}

// TestMultiTurnContextContinuity tests that agent maintains context across turns
func TestMultiTurnContextContinuity(t *testing.T) {
	a, b, mockProvider, _ := setupMultiTurnAgent(t)
	defer b.Close()

	// Queue 3 responses for 3 turns
	mockProvider.AddResponse(&llm.LLMResponse{Content: "Response 1"})
	mockProvider.AddResponse(&llm.LLMResponse{Content: "Response 2"})
	mockProvider.AddResponse(&llm.LLMResponse{Content: "Response 3"})

	outCh := b.Subscribe(TopicOutbound)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	startAgent(ctx, a)

	sessionID := "multi-turn-session"

	// Turn 1
	b.Publish(TopicInbound, InboundMessage{
		SessionID: sessionID,
		Content:   "My name is Alice",
		Role:      RoleUser,
	})
	<-outCh

	// Turn 2
	b.Publish(TopicInbound, InboundMessage{
		SessionID: sessionID,
		Content:   "What is my name?",
		Role:      RoleUser,
	})
	<-outCh

	// Turn 3
	b.Publish(TopicInbound, InboundMessage{
		SessionID: sessionID,
		Content:   "Remember my name for next time",
		Role:      RoleUser,
	})
	<-outCh

	// Verify 3 LLM calls were made
	if mockProvider.CallCount != 3 {
		t.Errorf("expected 3 LLM calls, got %d", mockProvider.CallCount)
	}

	// Verify history contains all 3 user messages
	lastMessages := mockProvider.LastMessages
	userMsgCount := 0
	for _, msg := range lastMessages {
		if msg.Role == llm.RoleUser {
			userMsgCount++
		}
	}
	if userMsgCount != 3 {
		t.Errorf("expected 3 user messages in history, got %d", userMsgCount)
	}

	// Verify session was saved
	sess, ok := a.sessionStore.Get(sessionID)
	if !ok {
		t.Fatal("expected session to be saved")
	}
	if len(sess.Messages) < 6 { // 3 user + 3 assistant
		t.Errorf("expected at least 6 messages in session, got %d", len(sess.Messages))
	}
}

// TestMultiTurnToolCallHistory tests that tool call results persist across turns
func TestMultiTurnToolCallHistory(t *testing.T) {
	a, b, mockProvider, _ := setupMultiTurnAgent(t)
	defer b.Close()

	// Turn 1: LLM calls a tool
	mockProvider.AddResponse(&llm.LLMResponse{
		Content:   "",
		ToolCalls: []llm.ToolCall{{ID: "call-1", Name: "echo", Arguments: map[string]interface{}{"input": "test"}}},
	})
	// Turn 2: LLM responds with text
	mockProvider.AddResponse(&llm.LLMResponse{Content: "Done"})

	outCh := b.Subscribe(TopicOutbound)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	startAgent(ctx, a)

	sessionID := "tool-history-session"

	// Turn 1: triggers tool call
	b.Publish(TopicInbound, InboundMessage{
		SessionID: sessionID,
		Content:   "Echo test",
		Role:      RoleUser,
	})
	<-outCh

	// Turn 2: verify tool result is in context
	b.Publish(TopicInbound, InboundMessage{
		SessionID: sessionID,
		Content:   "What was the result?",
		Role:      RoleUser,
	})
	<-outCh

	// Stop agent and wait for it to finish
	cancel()
	time.Sleep(200 * time.Millisecond)

	// Verify session contains tool result messages
	sess, ok := a.sessionStore.Get(sessionID)
	if !ok {
		t.Fatal("expected session to exist")
	}

	messages := sess.GetMessages()
	hasToolResult := false
	for _, msg := range messages {
		if msg.Role == llm.RoleTool && strings.Contains(msg.Content, "echoed") {
			hasToolResult = true
			break
		}
	}
	if !hasToolResult {
		t.Error("expected tool result to be in session history for turn 2")
	}
}

// TestSessionPersistenceAcrossRestarts tests session save/load cycle
func TestSessionPersistenceAcrossRestarts(t *testing.T) {
	// Create a shared store for both agents
	sharedStore := store.NewMemoryStore()

	// Create agent 1 with shared store
	registry1 := tool.NewRegistry()
	registry1.Register(&echoTool{})
	mockProvider1 := llm.NewMockProvider("mock")
	factory1 := llm.NewFactory()
	factory1.Register("mock", mockProvider1)
	cfg1 := &config.Config{
		Agents: config.AgentConfig{
			Defaults: config.AgentDefaults{
				ModelName:    "mock/echo",
				MaxTokens:    4096,
				SystemPrompt: "You are a helpful assistant.",
			},
		},
	}
	b1 := NewBus()
	log1 := log.New(log.DefaultOptions())
	a1 := New(b1, registry1, factory1, sharedStore, log1, cfg1)

	mockProvider1.AddResponse(&llm.LLMResponse{Content: "Hello"})
	mockProvider1.AddResponse(&llm.LLMResponse{Content: "Welcome back"})

	outCh1 := b1.Subscribe(TopicOutbound)
	ctx1, cancel1 := context.WithCancel(context.Background())

	startAgent(ctx1, a1)

	b1.Publish(TopicInbound, InboundMessage{SessionID: "persist-test", Content: "Hi", Role: RoleUser})
	<-outCh1
	b1.Publish(TopicInbound, InboundMessage{SessionID: "persist-test", Content: "Bye", Role: RoleUser})
	<-outCh1

	// Verify session exists
	sess1, ok := sharedStore.Get("persist-test")
	if !ok {
		t.Fatal("expected session to exist")
	}
	msgCount1 := len(sess1.Messages)
	if msgCount1 < 4 {
		t.Errorf("expected at least 4 messages, got %d", msgCount1)
	}

	// Create agent 2 with same shared store (simulates restart)
	registry2 := tool.NewRegistry()
	registry2.Register(&echoTool{})
	mockProvider2 := llm.NewMockProvider("mock")
	factory2 := llm.NewFactory()
	factory2.Register("mock", mockProvider2)
	cfg2 := &config.Config{
		Agents: config.AgentConfig{
			Defaults: config.AgentDefaults{
				ModelName:    "mock/echo",
				MaxTokens:    4096,
				SystemPrompt: "You are a helpful assistant.",
			},
		},
	}
	b2 := NewBus()
	log2 := log.New(log.DefaultOptions())
	a2 := New(b2, registry2, factory2, sharedStore, log2, cfg2)

	mockProvider2.AddResponse(&llm.LLMResponse{Content: "Resumed"})

	outCh2 := b2.Subscribe(TopicOutbound)
	ctx2, cancel2 := context.WithCancel(context.Background())

	startAgent(ctx2, a2)

	// Resume session
	b2.Publish(TopicInbound, InboundMessage{SessionID: "persist-test", Content: "I'm back", Role: RoleUser})
	<-outCh2

	// Verify session was loaded and new message added
	sess2, ok := sharedStore.Get("persist-test")
	if !ok {
		t.Fatal("expected session to exist after resume")
	}
	if len(sess2.Messages) <= msgCount1 {
		t.Errorf("expected more messages after resume, got %d (was %d)", len(sess2.Messages), msgCount1)
	}

	cancel1()
	cancel2()
	b1.Close()
	b2.Close()
}
