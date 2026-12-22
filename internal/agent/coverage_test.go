package agent

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/strings77wzq/golem/internal/client/llm"
	"github.com/strings77wzq/golem/internal/config"
	"github.com/strings77wzq/golem/internal/log"
	"github.com/strings77wzq/golem/internal/store"
	"github.com/strings77wzq/golem/internal/tool"
)

func TestHandleFork(t *testing.T) {
	a, b, _, _ := setupTestAgent(t)
	defer b.Close()

	sess := store.NewSession("orig")
	sess.AddMessage(llm.Message{Role: llm.RoleSystem, Content: "system"})
	sess.AddMessage(llm.Message{Role: llm.RoleUser, Content: "hello"})
	sess.AddMessage(llm.Message{Role: llm.RoleAssistant, Content: "hi"})
	_ = a.sessionStore.Save(sess)

	newID, err := a.HandleFork(context.Background(), "orig", 1, "new question")
	if err != nil {
		t.Fatalf("HandleFork failed: %v", err)
	}
	if newID == "" || newID == "orig" {
		t.Fatalf("expected distinct new session ID, got %q", newID)
	}

	forked, ok := a.sessionStore.Get(newID)
	if !ok {
		t.Fatal("forked session not found")
	}
	if msgs := forked.GetMessages(); len(msgs) != 2 {
		t.Errorf("expected 2 messages, got %d", len(msgs))
	}
}

func TestHandleFork_SessionNotFound(t *testing.T) {
	a, b, _, _ := setupTestAgent(t)
	defer b.Close()

	if _, err := a.HandleFork(context.Background(), "nonexistent", 0, "msg"); err == nil {
		t.Error("expected error for nonexistent session")
	}
}

func TestHandleFork_IndexExceedsLength(t *testing.T) {
	a, b, _, _ := setupTestAgent(t)
	defer b.Close()

	sess := store.NewSession("short")
	sess.AddMessage(llm.Message{Role: llm.RoleUser, Content: "hi"})
	_ = a.sessionStore.Save(sess)

	newID, err := a.HandleFork(context.Background(), "short", 999, "extra")
	if err != nil {
		t.Fatalf("HandleFork failed: %v", err)
	}
	forked, ok := a.sessionStore.Get(newID)
	if !ok {
		t.Fatal("forked session not found")
	}
	if msgs := forked.GetMessages(); len(msgs) != 2 {
		t.Errorf("expected 2 messages, got %d", len(msgs))
	}
}

func TestHandleMessageWithEvents(t *testing.T) {
	a, b, mockProvider, _ := setupTestAgent(t)
	defer b.Close()

	mockProvider.AddResponse(&llm.LLMResponse{Content: "response with events"})

	var events []OutboundMessage
	resp, err := a.HandleMessageWithEvents(context.Background(), "evt-session", "test", func(out OutboundMessage) {
		events = append(events, out)
	})
	if err != nil {
		t.Fatalf("HandleMessageWithEvents failed: %v", err)
	}
	if resp != "response with events" {
		t.Errorf("expected 'response with events', got %q", resp)
	}
	if len(events) == 0 {
		t.Error("expected at least one emitted event")
	}
}

func TestHandleMessageWithEvents_ToolTrace(t *testing.T) {
	a, b, mockProvider, registry := setupTestAgent(t)
	defer b.Close()

	_ = registry.Register(&tool.MockTool{
		ToolName:        "sql_query",
		ToolDescription: "mock sql",
		ExecuteFn: func(_ context.Context, _ map[string]interface{}) (*tool.ToolResult, error) {
			return &tool.ToolResult{ForUser: "summary", ForLLM: "count=5"}, nil
		},
	})

	mockProvider.AddResponse(&llm.LLMResponse{
		ToolCalls: []llm.ToolCall{{ID: "c1", Name: "sql_query", Arguments: map[string]interface{}{"sql": "SELECT 5"}}},
	})
	mockProvider.AddResponse(&llm.LLMResponse{Content: "5 rows"})

	var events []OutboundMessage
	resp, err := a.HandleMessageWithEvents(context.Background(), "evt-tool", "count", func(out OutboundMessage) {
		events = append(events, out)
	})
	if err != nil {
		t.Fatalf("HandleMessageWithEvents failed: %v", err)
	}
	if resp != "5 rows" {
		t.Fatalf("unexpected response: %q", resp)
	}

	var sawCall, sawResult bool
	var roleToolCount int
	for _, ev := range events {
		if ev.Role == RoleProgress && ev.ProgressType == ProgressToolCall && ev.ToolName == "sql_query" {
			sawCall = true
		}
		if ev.Role == RoleTool && ev.ToolName == "sql_query" {
			roleToolCount++
			if ev.Content == "count=5" {
				sawResult = true
			}
		}
	}
	if !sawCall || !sawResult || roleToolCount != 1 {
		t.Fatalf("expected 1 tool call and 1 canonical ForLLM result event, got roleToolCount=%d events=%+v", roleToolCount, events)
	}
}

func TestSummarizeMessages(t *testing.T) {
	a, b, _, _ := setupTestAgent(t)
	defer b.Close()

	messages := []llm.Message{
		{Role: llm.RoleUser, Content: "What is Go?"},
		{Role: llm.RoleAssistant, Content: "Go is a programming language."},
		{Role: llm.RoleTool, Content: "tool result here"},
	}

	summary := a.summarizeMessages(messages)
	if !strings.Contains(summary, "User asked") || !strings.Contains(summary, "Go is a programming") || !strings.Contains(summary, "Tool result") {
		t.Errorf("unexpected summary: %s", summary)
	}
}

func TestSummarizeMessages_LongAndToolCalls(t *testing.T) {
	a, b, _, _ := setupTestAgent(t)
	defer b.Close()

	longSummary := a.summarizeMessages([]llm.Message{{Role: llm.RoleUser, Content: strings.Repeat("x", 300)}})
	if len(longSummary) > 500 {
		t.Errorf("summary too long: %d chars", len(longSummary))
	}

	toolSummary := a.summarizeMessages([]llm.Message{{
		Role:      llm.RoleAssistant,
		ToolCalls: []llm.ToolCall{{Name: "sql_query"}, {Name: "web_search"}},
	}})
	if !strings.Contains(toolSummary, "sql_query") {
		t.Error("summary should contain tool names")
	}
}

func TestResolveProvider_DefaultConfigMockAlias(t *testing.T) {
	b := NewBus()
	defer b.Close()

	cfg := config.DefaultConfig()
	factory := llm.NewFactory()
	factory.Register("mock", llm.NewEchoProvider("mock"))

	a := New(b, tool.NewRegistry(), factory, store.NewMemoryStore(), log.NopLogger(), cfg)

	resp, err := a.HandleMessage(context.Background(), "default-mock", "hello")
	if err != nil {
		t.Fatalf("DefaultConfig HandleMessage failed: %v", err)
	}
	if resp != "[mock] hello" {
		t.Errorf("expected '[mock] hello', got %q", resp)
	}
}

func TestBuildToolErrorMessage(t *testing.T) {
	a, b, _, registry := setupTestAgent(t)
	defer b.Close()

	_ = registry.Register(&tool.MockTool{ToolName: "sql_query", ToolDescription: "mock"})

	msg := a.buildToolErrorMessage(llm.ToolCall{
		Name:      "nonexistent_tool",
		Arguments: map[string]interface{}{"key": "value"},
	}, fmt.Errorf("tool not found"))
	if !strings.Contains(msg, "nonexistent_tool") || !strings.Contains(msg, "sql_query") || !strings.Contains(msg, "Suggested actions") {
		t.Errorf("unexpected error message: %s", msg)
	}

	if m := a.buildToolErrorMessage(llm.ToolCall{Name: "db"}, fmt.Errorf("connection timeout")); !strings.Contains(m, "temporary issue") {
		t.Errorf("expected retry hint, got: %s", m)
	}
	if m := a.buildToolErrorMessage(llm.ToolCall{Name: "exec"}, fmt.Errorf("permission denied")); !strings.Contains(m, "don't have permission") {
		t.Errorf("expected permission hint, got: %s", m)
	}
	if m := a.buildToolErrorMessage(llm.ToolCall{Name: "sql"}, fmt.Errorf("sql syntax error")); !strings.Contains(m, "SQL syntax") {
		t.Errorf("expected SQL syntax hint, got: %s", m)
	}
}

func TestHandleMessageStreamWithProgress(t *testing.T) {
	a, b, mockProvider, _ := setupTestAgent(t)
	defer b.Close()

	mockProvider.AddResponse(&llm.LLMResponse{Content: "response"})

	tokens := make(chan string, 64)
	progress := make(chan OutboundMessage, 64)

	if err := a.HandleMessageStreamWithProgress(context.Background(), "progress-session", "hello", tokens, progress); err != nil {
		t.Fatalf("HandleMessageStreamWithProgress failed: %v", err)
	}

	var collected string
	for tok := range tokens {
		collected += tok
	}
	if !strings.Contains(collected, "response") {
		t.Errorf("expected tokens to contain 'response', got %q", collected)
	}
}

func TestAgentOptionsAndCompactorHelpers(t *testing.T) {
	a, b, mockProvider, _ := setupTestAgent(t)
	defer b.Close()

	WithMaxToolIterations(5)(a)
	if a.maxToolIterations != 5 {
		t.Errorf("expected maxToolIterations=5, got %d", a.maxToolIterations)
	}

	c := NewCompactor(mockProvider, "test-model")
	WithCompactor(c)(a)
	if a.compactor == nil {
		t.Error("expected non-nil compactor")
	}
	WithTracker(nil)(a)

	prompt := c.buildSummaryPrompt([]llm.Message{
		{Role: llm.RoleUser, Content: "What is Go?"},
		{Role: llm.RoleAssistant, Content: "Go is a language."},
		{Role: llm.RoleTool, Content: strings.Repeat("x", 300)},
	})
	if !strings.Contains(prompt, "User: What is Go?") || strings.Count(prompt, "x") > 210 {
		t.Errorf("unexpected summary prompt: %s", prompt)
	}

	simple := c.simpleSummary([]llm.Message{
		{Role: llm.RoleUser, Content: "hello"},
		{Role: llm.RoleAssistant, Content: "hi", ToolCalls: []llm.ToolCall{{Name: "sql_query"}}},
		{Role: llm.RoleTool, Content: "result"},
	})
	if !strings.Contains(simple, "User asked") || !strings.Contains(simple, "sql_query") || !strings.Contains(simple, "Tool result") {
		t.Errorf("unexpected simple summary: %s", simple)
	}
}
