package e2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/strings77wzq/golem/tests/e2e/helpers"
)

func TestGateway_StreamEmitsTokens(t *testing.T) {
	fake := helpers.NewFakeOpenAIServer(t, helpers.TextTurn("Hello", " ", "world", "!"))

	binPath := helpers.BuildGolem(t)
	configPath := writeFakeOpenAIConfig(t, fake.URL())
	port := freePort(t)

	cmd := exec.Command(binPath, "gateway",
		"-c", configPath,
		"--addr", fmt.Sprintf("127.0.0.1:%d", port),
		"--no-tools",
	)
	cmd.Dir = helpers.RepoRoot(t)

	if err := cmd.Start(); err != nil {
		t.Fatalf("start gateway: %v", err)
	}
	t.Cleanup(func() {
		if cmd.Process != nil {
			_ = cmd.Process.Signal(os.Interrupt)
		}
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			if cmd.Process != nil {
				_ = cmd.Process.Kill()
			}
			<-done
		}
	})

	baseURL := fmt.Sprintf("http://127.0.0.1:%d", port)
	if !waitForGateway(t, baseURL, 10*time.Second) {
		t.Fatal("gateway did not become ready")
	}

	reqBody, _ := json.Marshal(map[string]string{
		"message": "Say hello world",
	})
	resp, err := http.Post(baseURL+"/api/chat/stream", "application/json", bytes.NewReader(reqBody))
	if err != nil {
		t.Fatalf("POST /api/chat/stream: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.Contains(ct, "text/event-stream") {
		t.Fatalf("expected text/event-stream, got %q", ct)
	}

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}

	events := parseSSE(string(data))

	dataEvents := 0
	hasDone := false
	var joined strings.Builder
	for _, evt := range events {
		if evt.data == "[DONE]" || evt.event == "done" {
			hasDone = true
		} else if evt.data != "" && evt.event != "error" {
			dataEvents++
			joined.WriteString(evt.data)
		}
	}

	if dataEvents < 2 {
		t.Errorf("expected >= 2 distinct data events, got %d (events: %+v)", dataEvents, events)
	}
	if !hasDone {
		t.Error("expected 'done' terminator event")
	}
	if !strings.Contains(joined.String(), "Hello world!") {
		t.Errorf("expected joined stream output to contain 'Hello world!', got %q", joined.String())
	}
}

type sseEvent struct {
	event string
	data  string
}

func parseSSE(text string) []sseEvent {
	var events []sseEvent
	var current sseEvent
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.HasPrefix(line, "event: ") {
			current.event = strings.TrimPrefix(line, "event: ")
		} else if strings.HasPrefix(line, "data: ") {
			current.data = strings.TrimPrefix(line, "data: ")
		} else if line == "" && (current.event != "" || current.data != "") {
			events = append(events, current)
			current = sseEvent{}
		}
	}
	if current.event != "" || current.data != "" {
		events = append(events, current)
	}
	return events
}

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("free port: %v", err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	_ = l.Close()
	return port
}

func waitForGateway(t *testing.T, baseURL string, timeout time.Duration) bool {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		resp, err := http.Get(baseURL + "/health")
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode < 500 {
				return true
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	return false
}
