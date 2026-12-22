package helpers

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestFakeOpenAIServer_ScriptAndRecording(t *testing.T) {
	srv := NewFakeOpenAIServer(t,
		ToolCallTurn("call_1", "sql_query", map[string]any{"sql": "SELECT 1"}),
		TextTurn("hello", " ", "world"),
	)

	// 1. Non-streaming tool call turn
	resp1, err := http.Post(srv.URL()+"/v1/chat/completions", "application/json",
		bytes.NewBufferString(`{"model":"m1","messages":[{"role":"user","content":"hi"}]}`))
	if err != nil {
		t.Fatalf("post 1: %v", err)
	}
	defer resp1.Body.Close()
	if resp1.StatusCode != http.StatusOK {
		t.Fatalf("status 1 = %d", resp1.StatusCode)
	}
	var body1 struct {
		Choices []struct {
			FinishReason string `json:"finish_reason"`
			Message      struct {
				ToolCalls []struct {
					ID       string `json:"id"`
					Function struct {
						Name      string `json:"name"`
						Arguments string `json:"arguments"`
					} `json:"function"`
				} `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.NewDecoder(resp1.Body).Decode(&body1); err != nil {
		t.Fatalf("decode 1: %v", err)
	}
	if len(body1.Choices) != 1 || body1.Choices[0].FinishReason != "tool_calls" || len(body1.Choices[0].Message.ToolCalls) != 1 {
		t.Fatalf("unexpected tool call response: %+v", body1)
	}

	// 2. Streaming text turn
	resp2, err := http.Post(srv.URL()+"/v1/chat/completions", "application/json",
		bytes.NewBufferString(`{"model":"m1","stream":true,"messages":[{"role":"user","content":"next"}]}`))
	if err != nil {
		t.Fatalf("post 2: %v", err)
	}
	defer resp2.Body.Close()
	raw2, err := io.ReadAll(resp2.Body)
	if err != nil {
		t.Fatalf("read 2: %v", err)
	}
	if !strings.Contains(string(raw2), `"hello"`) || !strings.Contains(string(raw2), "data: [DONE]") {
		t.Fatalf("unexpected SSE stream: %s", string(raw2))
	}

	if got := len(srv.Requests()); got != 2 {
		t.Fatalf("recorded requests = %d, want 2", got)
	}
}
