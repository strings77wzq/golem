package llm

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/strings77wzq/golem/internal/tool"
)

func TestRetryProvider_SucceedsFirstTry(t *testing.T) {
	mock := NewMockProvider("test")
	mock.AddResponse(&LLMResponse{Content: "hello"})
	retry := NewRetryProvider(mock, RetryConfig{MaxRetries: 3})

	resp, err := retry.Chat(context.Background(), nil, nil, "test", nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Content != "hello" {
		t.Errorf("expected 'hello', got %q", resp.Content)
	}
}

func TestRetryProvider_RetriesOnRetryableError(t *testing.T) {
	mock := &failingProvider{
		failCount: 2,
		response:  &LLMResponse{Content: "success after retry"},
	}
	retry := NewRetryProvider(mock, RetryConfig{
		MaxRetries: 3,
		BaseDelay:  10 * time.Millisecond,
	})

	resp, err := retry.Chat(context.Background(), nil, nil, "test", nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Content != "success after retry" {
		t.Errorf("expected 'success after retry', got %q", resp.Content)
	}
	if mock.callCount != 3 {
		t.Errorf("expected 3 calls, got %d", mock.callCount)
	}
}

func TestRetryProvider_NoRetryOnClientError(t *testing.T) {
	mock := &failingProvider{
		failCount: 10,
		errMsg:    "invalid request: bad parameters",
	}
	retry := NewRetryProvider(mock, RetryConfig{MaxRetries: 3})

	_, err := retry.Chat(context.Background(), nil, nil, "test", nil)
	if err == nil {
		t.Fatal("expected error")
	}
	if mock.callCount != 1 {
		t.Errorf("expected 1 call (no retry on client error), got %d", mock.callCount)
	}
}

func TestRetryProvider_ExhaustsRetries(t *testing.T) {
	mock := &failingProvider{
		failCount: 10,
		errMsg:    "server error: 500",
	}
	retry := NewRetryProvider(mock, RetryConfig{
		MaxRetries: 2,
		BaseDelay:  10 * time.Millisecond,
	})

	_, err := retry.Chat(context.Background(), nil, nil, "test", nil)
	if err == nil {
		t.Fatal("expected error after exhausting retries")
	}
	// 1 initial + 2 retries = 3 calls
	if mock.callCount != 3 {
		t.Errorf("expected 3 calls, got %d", mock.callCount)
	}
}

func TestRetryProvider_RespectsContextCancellation(t *testing.T) {
	mock := &failingProvider{
		failCount: 10,
		errMsg:    "timeout",
	}
	retry := NewRetryProvider(mock, RetryConfig{
		MaxRetries: 5,
		BaseDelay:  1 * time.Second,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	_, err := retry.Chat(ctx, nil, nil, "test", nil)
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestRetryProvider_Name(t *testing.T) {
	mock := NewMockProvider("openai")
	retry := NewRetryProvider(mock, RetryConfig{})

	if name := retry.Name(); name != "openai" {
		t.Errorf("expected 'openai', got %q", name)
	}
}

// failingProvider returns errors for the first N calls, then succeeds.
type failingProvider struct {
	failCount int
	callCount int
	response  *LLMResponse
	errMsg    string
}

func (f *failingProvider) Name() string { return "failing" }

func (f *failingProvider) Chat(ctx context.Context, messages []Message, toolDefs []tool.ToolDefinition, model string, opts *ChatOptions) (*LLMResponse, error) {
	f.callCount++
	if f.callCount <= f.failCount {
		msg := f.errMsg
		if msg == "" {
			msg = "connection timeout"
		}
		return nil, errors.New(msg)
	}
	return f.response, nil
}

type failingStreamProvider struct {
	failCount      int
	callCount      int
	tokensBeforeFn []string
	tokens         []string
	errMsg         string
}

func (f *failingStreamProvider) Name() string { return "failing-stream" }

func (f *failingStreamProvider) Chat(_ context.Context, _ []Message, _ []tool.ToolDefinition, _ string, _ *ChatOptions) (*LLMResponse, error) {
	return &LLMResponse{}, nil
}

func (f *failingStreamProvider) ChatStream(_ context.Context, _ []Message, _ []tool.ToolDefinition, _ string, _ *ChatOptions, onToken func(token string)) (*LLMResponse, error) {
	f.callCount++
	if f.callCount <= f.failCount {
		for _, tok := range f.tokensBeforeFn {
			if onToken != nil {
				onToken(tok)
			}
		}
		msg := f.errMsg
		if msg == "" {
			msg = "server error: 503"
		}
		return nil, errors.New(msg)
	}
	var full string
	for _, tok := range f.tokens {
		full += tok
		if onToken != nil {
			onToken(tok)
		}
	}
	return &LLMResponse{Content: full, StopReason: "stop"}, nil
}

func TestRetryProvider_ChatStreamDelegates(t *testing.T) {
	sp := &failingStreamProvider{tokens: []string{"Hello", " ", "world"}}
	retry := NewRetryProvider(sp, RetryConfig{MaxRetries: 2, BaseDelay: time.Millisecond})

	var got []string
	resp, err := retry.ChatStream(context.Background(), nil, nil, "test", nil, func(tok string) {
		got = append(got, tok)
	})
	if err != nil {
		t.Fatalf("ChatStream failed: %v", err)
	}
	if resp.Content != "Hello world" {
		t.Fatalf("Content = %q, want 'Hello world'", resp.Content)
	}
	if len(got) != 3 {
		t.Fatalf("streamed %d tokens %v, want 3", len(got), got)
	}
}

func TestRetryProvider_ChatStreamRetriesBeforeFirstToken(t *testing.T) {
	sp := &failingStreamProvider{
		failCount: 2,
		tokens:    []string{"ok", "!"},
	}
	retry := NewRetryProvider(sp, RetryConfig{MaxRetries: 3, BaseDelay: 5 * time.Millisecond})

	var got []string
	resp, err := retry.ChatStream(context.Background(), nil, nil, "test", nil, func(tok string) {
		got = append(got, tok)
	})
	if err != nil {
		t.Fatalf("ChatStream failed: %v", err)
	}
	if sp.callCount != 3 {
		t.Fatalf("expected 3 attempts, got %d", sp.callCount)
	}
	if resp.Content != "ok!" || len(got) != 2 {
		t.Fatalf("unexpected response %+v tokens=%v", resp, got)
	}
}

func TestRetryProvider_ChatStreamDoesNotRetryAfterPartialOutput(t *testing.T) {
	sp := &failingStreamProvider{
		failCount:      1,
		tokensBeforeFn: []string{"partial"},
		tokens:         []string{"never"},
	}
	retry := NewRetryProvider(sp, RetryConfig{MaxRetries: 3, BaseDelay: 5 * time.Millisecond})

	var got []string
	_, err := retry.ChatStream(context.Background(), nil, nil, "test", nil, func(tok string) {
		got = append(got, tok)
	})
	if err == nil {
		t.Fatal("expected error after partial stream")
	}
	if sp.callCount != 1 {
		t.Fatalf("must not retry after partial token emitted; got %d calls", sp.callCount)
	}
	if len(got) != 1 || got[0] != "partial" {
		t.Fatalf("got tokens %v, want [partial]", got)
	}
}

func TestRetryProvider_ChatStreamFallbackWhenInnerNotStreaming(t *testing.T) {
	inner := &failingProvider{
		failCount: 0,
		response:  &LLMResponse{Content: "non-streaming reply"},
	}
	retry := NewRetryProvider(inner, RetryConfig{MaxRetries: 1, BaseDelay: time.Millisecond})

	var got []string
	resp, err := retry.ChatStream(context.Background(), nil, nil, "test", nil, func(tok string) {
		got = append(got, tok)
	})
	if err != nil {
		t.Fatalf("ChatStream fallback failed: %v", err)
	}
	if resp.Content != "non-streaming reply" || len(got) != 1 || got[0] != "non-streaming reply" {
		t.Fatalf("unexpected fallback result: resp=%+v got=%v", resp, got)
	}
}
