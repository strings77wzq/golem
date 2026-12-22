package agent

import (
	"context"
	"testing"

	"github.com/strings77wzq/golem/internal/client/llm"
	"github.com/strings77wzq/golem/internal/config"
	"github.com/strings77wzq/golem/internal/log"
	"github.com/strings77wzq/golem/internal/store"
	"github.com/strings77wzq/golem/internal/tool"
)

func TestIntegrationSimpleChat(t *testing.T) {
	a, b, mockProvider, _ := setupTestAgent(t)
	defer b.Close()

	mockProvider.AddResponse(&llm.LLMResponse{Content: "Hello! I can help you with that."})

	response, err := a.HandleMessage(context.Background(), "int-simple", "hi")
	if err != nil {
		t.Fatalf("HandleMessage failed: %v", err)
	}
	if response == "" {
		t.Error("expected non-empty response")
	}
}

func TestIntegrationToolCall(t *testing.T) {
	a, b, mockProvider, registry := setupTestAgent(t)
	defer b.Close()

	_ = registry.Register(&tool.MockTool{
		ToolName:        "get_weather",
		ToolDescription: "mock weather",
		ExecuteFn: func(_ context.Context, _ map[string]interface{}) (*tool.ToolResult, error) {
			return &tool.ToolResult{ForLLM: "Sunny, 25°C", ForUser: "Weather: Sunny, 25°C"}, nil
		},
	})

	mockProvider.AddResponse(&llm.LLMResponse{
		ToolCalls: []llm.ToolCall{
			{ID: "call-1", Name: "get_weather", Arguments: map[string]interface{}{"location": "Beijing"}},
		},
	})
	mockProvider.AddResponse(&llm.LLMResponse{Content: "The weather in Beijing is sunny, 25°C."})

	response, err := a.HandleMessage(context.Background(), "int-tool", "What's the weather in Beijing?")
	if err != nil {
		t.Fatalf("HandleMessage failed: %v", err)
	}
	if response == "" {
		t.Error("expected non-empty response")
	}
}

func TestIntegrationMultiTurnSession(t *testing.T) {
	a, b, mockProvider, _ := setupTestAgent(t)
	defer b.Close()

	mockProvider.AddResponse(&llm.LLMResponse{Content: "My name is Golem."})
	mockProvider.AddResponse(&llm.LLMResponse{Content: "You said your name is Golem."})

	ctx := context.Background()
	resp1, err := a.HandleMessage(ctx, "multi-turn-test", "My name is Golem")
	if err != nil || resp1 == "" {
		t.Fatalf("Turn 1 failed: resp=%q err=%v", resp1, err)
	}

	resp2, err := a.HandleMessage(ctx, "multi-turn-test", "What's my name?")
	if err != nil || resp2 == "" {
		t.Fatalf("Turn 2 failed: resp=%q err=%v", resp2, err)
	}
}

func TestIntegrationContextManager(t *testing.T) {
	b := NewBus()
	defer b.Close()
	factory := llm.NewFactory()
	mockProvider := llm.NewMockProvider("mock")
	factory.Register("mock", mockProvider)
	mockProvider.AddResponse(&llm.LLMResponse{Content: "ok"})

	ag := New(b, tool.NewRegistry(), factory, store.NewMemoryStore(), log.NopLogger(), config.DefaultConfig())
	if ag.contextManager == nil {
		t.Fatal("expected context manager to be initialized")
	}
	if _, err := ag.HandleMessage(context.Background(), "ctx-mgr", "test"); err != nil {
		t.Fatalf("HandleMessage failed: %v", err)
	}
}
