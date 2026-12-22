package agent

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/strings77wzq/golem/internal/client/llm"
	"github.com/strings77wzq/golem/internal/store"
	"github.com/strings77wzq/golem/internal/tool"
)

func TestRunToolExecution_ParallelAndResults(t *testing.T) {
	a, b, _, registry := setupTestAgent(t)
	defer b.Close()

	var callCount int32
	mockTool := &tool.MockTool{ToolName: "counter", ToolDescription: "counts"}
	mockTool.ExecuteFn = func(ctx context.Context, args map[string]interface{}) (*tool.ToolResult, error) {
		atomic.AddInt32(&callCount, 1)
		time.Sleep(50 * time.Millisecond)
		return &tool.ToolResult{ForLLM: "counted", ForUser: "user sees this"}, nil
	}
	registry.Register(mockTool)

	sess := store.NewSession("test-rte")
	sess.AddMessage(llm.Message{Role: llm.RoleUser, Content: "test"})

	resp := &llm.LLMResponse{
		ToolCalls: []llm.ToolCall{
			{ID: "c1", Name: "counter", Arguments: nil},
			{ID: "c2", Name: "counter", Arguments: nil},
			{ID: "c3", Name: "counter", Arguments: nil},
		},
	}

	msg := InboundMessage{SessionID: "test-rte"}
	a.runToolExecution(context.Background(), resp, sess, msg, nil)

	if atomic.LoadInt32(&callCount) != 3 {
		t.Errorf("expected 3 tool calls, got %d", callCount)
	}

	// Session should have 3 tool result messages
	msgs := sess.GetMessages()
	toolMsgs := 0
	for _, m := range msgs {
		if m.Role == llm.RoleTool {
			toolMsgs++
		}
	}
	if toolMsgs != 3 {
		t.Errorf("expected 3 tool messages, got %d", toolMsgs)
	}
}

func TestRunToolExecution_EmitsResults(t *testing.T) {
	a, b, _, registry := setupTestAgent(t)
	defer b.Close()

	mockTool := &tool.MockTool{ToolName: "echo", ToolDescription: "echoes"}
	mockTool.ExecuteFn = func(ctx context.Context, args map[string]interface{}) (*tool.ToolResult, error) {
		return &tool.ToolResult{ForLLM: "llm", ForUser: "user"}, nil
	}
	registry.Register(mockTool)

	sess := store.NewSession("test-emit")
	resp := &llm.LLMResponse{
		ToolCalls: []llm.ToolCall{
			{ID: "c1", Name: "echo", Arguments: nil},
		},
	}

	var emitted []OutboundMessage
	emitFn := func(msg OutboundMessage) {
		emitted = append(emitted, msg)
	}

	msg := InboundMessage{SessionID: "test-emit"}
	a.runToolExecution(context.Background(), resp, sess, msg, emitFn)

	if len(emitted) != 1 {
		t.Fatalf("expected 1 emitted message, got %d", len(emitted))
	}
	if emitted[0].Content != "user" {
		t.Errorf("expected 'user', got %q", emitted[0].Content)
	}
}

func TestReactLoop_ReturnsFinalResponse(t *testing.T) {
	a, b, mockProvider, _ := setupTestAgent(t)
	defer b.Close()

	mockProvider.AddResponse(&llm.LLMResponse{
		Content: "Hello from reactLoop",
		Usage:   llm.TokenUsage{TotalTokens: 100},
	})

	sess := store.NewSession("test-react")
	sess.AddMessage(llm.Message{Role: llm.RoleUser, Content: "hi"})

	toolDefs := a.toolRegistry.ListDefinitions()
	msg := InboundMessage{SessionID: "test-react"}

	content, usage, err := a.reactLoop(context.Background(), msg, sess, "mock/test-model", toolDefs, false, false, nil, nil)
	if err != nil {
		t.Fatalf("reactLoop failed: %v", err)
	}
	if content != "Hello from reactLoop" {
		t.Errorf("expected 'Hello from reactLoop', got %q", content)
	}
	if usage == nil || usage.TotalTokens != 100 {
		t.Errorf("expected usage with 100 tokens, got %v", usage)
	}

	// Session should have user + assistant messages
	msgs := sess.GetMessages()
	if len(msgs) != 2 {
		t.Fatalf("expected 2 messages, got %d", len(msgs))
	}
	if msgs[1].Role != llm.RoleAssistant {
		t.Errorf("expected assistant message, got %v", msgs[1].Role)
	}
}

func TestReactLoop_ToolCallContinuesLoop(t *testing.T) {
	a, b, mockProvider, registry := setupTestAgent(t)
	defer b.Close()

	// Register echo tool
	echoTool := &tool.MockTool{ToolName: "echo", ToolDescription: "echoes"}
	echoTool.ExecuteFn = func(ctx context.Context, args map[string]interface{}) (*tool.ToolResult, error) {
		return &tool.ToolResult{ForLLM: "echoed"}, nil
	}
	registry.Register(echoTool)

	// First call: tool call. Second call: final response.
	mockProvider.AddResponse(&llm.LLMResponse{
		ToolCalls: []llm.ToolCall{
			{ID: "call_1", Name: "echo", Arguments: map[string]interface{}{"text": "hello"}},
		},
	})
	mockProvider.AddResponse(&llm.LLMResponse{
		Content: "Done after tool",
		Usage:   llm.TokenUsage{TotalTokens: 200},
	})

	sess := store.NewSession("test-react-loop")
	sess.AddMessage(llm.Message{Role: llm.RoleUser, Content: "use echo"})

	toolDefs := a.toolRegistry.ListDefinitions()
	msg := InboundMessage{SessionID: "test-react-loop"}

	content, _, err := a.reactLoop(context.Background(), msg, sess, "mock/test-model", toolDefs, false, false, nil, nil)
	if err != nil {
		t.Fatalf("reactLoop failed: %v", err)
	}
	if content != "Done after tool" {
		t.Errorf("expected 'Done after tool', got %q", content)
	}

	// Session should have: user, assistant+toolcall, toolresult, assistant
	msgs := sess.GetMessages()
	if len(msgs) != 4 {
		t.Fatalf("expected 4 messages, got %d", len(msgs))
	}
}

func TestReactLoop_MaxIterationsReached(t *testing.T) {
	a, b, mockProvider, registry := setupTestAgent(t)
	defer b.Close()

	// Register echo tool
	echoTool := &tool.MockTool{ToolName: "echo", ToolDescription: "echoes"}
	echoTool.ExecuteFn = func(ctx context.Context, args map[string]interface{}) (*tool.ToolResult, error) {
		return &tool.ToolResult{ForLLM: "echoed"}, nil
	}
	registry.Register(echoTool)

	// Always return tool calls — will hit max iterations (2 iterations needed)
	mockProvider.AddResponse(&llm.LLMResponse{
		ToolCalls: []llm.ToolCall{
			{ID: "call_1", Name: "echo", Arguments: nil},
		},
	})
	mockProvider.AddResponse(&llm.LLMResponse{
		ToolCalls: []llm.ToolCall{
			{ID: "call_2", Name: "echo", Arguments: nil},
		},
	})

	sess := store.NewSession("test-max-iter")
	sess.AddMessage(llm.Message{Role: llm.RoleUser, Content: "loop forever"})

	a.maxToolIterations = 2 // Low limit for testing
	toolDefs := a.toolRegistry.ListDefinitions()
	msg := InboundMessage{SessionID: "test-max-iter"}

	content, _, err := a.reactLoop(context.Background(), msg, sess, "mock/test-model", toolDefs, false, false, nil, nil)
	if err != nil {
		t.Fatalf("reactLoop failed: %v", err)
	}
	if content != "max tool iterations reached" {
		t.Errorf("expected 'max tool iterations reached', got %q", content)
	}
}
