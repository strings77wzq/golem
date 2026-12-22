package helpers

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// ChatCompletionMessage mirrors a single message in an OpenAI chat request.
type ChatCompletionMessage struct {
	Role       string `json:"role"`
	Content    string `json:"content,omitempty"`
	ToolCallID string `json:"tool_call_id,omitempty"`
}

// ChatCompletionRequest records an incoming /v1/chat/completions payload.
type ChatCompletionRequest struct {
	Model    string                  `json:"model"`
	Messages []ChatCompletionMessage `json:"messages"`
	Tools    []json.RawMessage       `json:"tools,omitempty"`
	Stream   bool                    `json:"stream,omitempty"`
}

// FakeToolCall describes a scripted tool invocation returned by FakeOpenAIServer.
type FakeToolCall struct {
	ID        string
	Name      string
	Arguments map[string]any
}

// ScriptTurn represents one scripted LLM response returned in sequence.
type ScriptTurn struct {
	toolCall *FakeToolCall
	chunks   []string
}

// ToolCallTurn builds a turn that instructs the agent to invoke a single tool.
func ToolCallTurn(callID, name string, args map[string]any) ScriptTurn {
	return ScriptTurn{
		toolCall: &FakeToolCall{
			ID:        callID,
			Name:      name,
			Arguments: args,
		},
	}
}

// TextTurn builds a turn that returns text (chunked over SSE when stream=true).
func TextTurn(chunks ...string) ScriptTurn {
	return ScriptTurn{chunks: chunks}
}

// FakeOpenAIServer is an offline httptest server implementing POST /v1/chat/completions.
type FakeOpenAIServer struct {
	server   *httptest.Server
	mu       sync.Mutex
	turns    []ScriptTurn
	nextIdx  int
	requests []ChatCompletionRequest
}

// NewFakeOpenAIServer starts an httptest server replaying turns in order.
func NewFakeOpenAIServer(t *testing.T, turns ...ScriptTurn) *FakeOpenAIServer {
	t.Helper()
	f := &FakeOpenAIServer{
		turns: append([]ScriptTurn(nil), turns...),
	}
	f.server = httptest.NewServer(http.HandlerFunc(f.handle))
	t.Cleanup(f.Close)
	return f
}

// URL returns the base URL to configure as api_base (the client appends /v1/chat/completions).
func (f *FakeOpenAIServer) URL() string {
	return f.server.URL
}

// Close shuts down the backing httptest server.
func (f *FakeOpenAIServer) Close() {
	f.server.Close()
}

// Requests returns a copy of all recorded chat completion requests.
func (f *FakeOpenAIServer) Requests() []ChatCompletionRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]ChatCompletionRequest, len(f.requests))
	copy(out, f.requests)
	return out
}

func (f *FakeOpenAIServer) handle(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || r.URL.Path != "/v1/chat/completions" {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}

	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, fmt.Sprintf("read body: %v", err), http.StatusBadRequest)
		return
	}

	var req ChatCompletionRequest
	if err := json.Unmarshal(body, &req); err != nil {
		http.Error(w, fmt.Sprintf("decode request: %v", err), http.StatusBadRequest)
		return
	}

	f.mu.Lock()
	f.requests = append(f.requests, req)
	idx := f.nextIdx
	f.nextIdx++
	var turn ScriptTurn
	hasTurn := idx < len(f.turns)
	if hasTurn {
		turn = f.turns[idx]
	}
	f.mu.Unlock()

	if !hasTurn {
		http.Error(w, fmt.Sprintf("fake openai server: unexpected request #%d (no scripted turn)", idx+1), http.StatusInternalServerError)
		return
	}

	model := req.Model
	if model == "" {
		model = "fake-model"
	}

	if turn.toolCall != nil {
		argsJSON, err := json.Marshal(turn.toolCall.Arguments)
		if err != nil {
			http.Error(w, fmt.Sprintf("marshal tool args: %v", err), http.StatusInternalServerError)
			return
		}
		resp := map[string]any{
			"id":     fmt.Sprintf("chatcmpl-fake-%d", idx+1),
			"object": "chat.completion",
			"model":  model,
			"choices": []map[string]any{
				{
					"index": 0,
					"message": map[string]any{
						"role":    "assistant",
						"content": "",
						"tool_calls": []map[string]any{
							{
								"id":   turn.toolCall.ID,
								"type": "function",
								"function": map[string]any{
									"name":      turn.toolCall.Name,
									"arguments": string(argsJSON),
								},
							},
						},
					},
					"finish_reason": "tool_calls",
				},
			},
			"usage": map[string]int{
				"prompt_tokens":     10,
				"completion_tokens": 5,
				"total_tokens":      15,
			},
		}
		writeJSONResponse(w, resp)
		return
	}

	if req.Stream {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		flusher, _ := w.(http.Flusher)

		for _, chunk := range turn.chunks {
			frame := map[string]any{
				"id":     fmt.Sprintf("chatcmpl-fake-%d", idx+1),
				"object": "chat.completion.chunk",
				"model":  model,
				"choices": []map[string]any{
					{
						"index": 0,
						"delta": map[string]any{
							"content": chunk,
						},
						"finish_reason": nil,
					},
				},
			}
			b, _ := json.Marshal(frame)
			fmt.Fprintf(w, "data: %s\n\n", b)
			if flusher != nil {
				flusher.Flush()
			}
		}

		finalFrame := map[string]any{
			"id":     fmt.Sprintf("chatcmpl-fake-%d", idx+1),
			"object": "chat.completion.chunk",
			"model":  model,
			"choices": []map[string]any{
				{
					"index":         0,
					"delta":         map[string]any{},
					"finish_reason": "stop",
				},
			},
			"usage": map[string]int{
				"prompt_tokens":     10,
				"completion_tokens": len(turn.chunks),
				"total_tokens":      10 + len(turn.chunks),
			},
		}
		fb, _ := json.Marshal(finalFrame)
		fmt.Fprintf(w, "data: %s\n\n", fb)
		fmt.Fprint(w, "data: [DONE]\n\n")
		if flusher != nil {
			flusher.Flush()
		}
		return
	}

	resp := map[string]any{
		"id":     fmt.Sprintf("chatcmpl-fake-%d", idx+1),
		"object": "chat.completion",
		"model":  model,
		"choices": []map[string]any{
			{
				"index": 0,
				"message": map[string]any{
					"role":    "assistant",
					"content": strings.Join(turn.chunks, ""),
				},
				"finish_reason": "stop",
			},
		},
		"usage": map[string]int{
			"prompt_tokens":     10,
			"completion_tokens": 5,
			"total_tokens":      15,
		},
	}
	writeJSONResponse(w, resp)
}

func writeJSONResponse(w http.ResponseWriter, payload any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}
