package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/strings77wzq/golem/internal/tool"
)

func TestStatus_ShowsToolCount(t *testing.T) {
	registry := setupTestRegistry()
	buf := new(bytes.Buffer)

	showStatusTools(buf, registry)

	output := buf.String()
	if !strings.Contains(output, "2 tools registered") {
		t.Errorf("output should show tool count, got: %s", output)
	}
}

func TestStatus_ShowsToolNames(t *testing.T) {
	registry := setupTestRegistry()
	buf := new(bytes.Buffer)

	showStatusTools(buf, registry)

	output := buf.String()
	if !strings.Contains(output, "another_tool") {
		t.Errorf("output should contain 'another_tool', got: %s", output)
	}
	if !strings.Contains(output, "test_tool") {
		t.Errorf("output should contain 'test_tool', got: %s", output)
	}
}

func TestStatus_EmptyRegistry(t *testing.T) {
	registry := tool.NewRegistry()
	buf := new(bytes.Buffer)

	showStatusTools(buf, registry)

	output := buf.String()
	if !strings.Contains(output, "0 tools registered") {
		t.Errorf("output should show 0 tools, got: %s", output)
	}
}

func TestStatus_CheckGatewayHealth(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/health" {
			t.Errorf("expected path /health, got %q", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	var buf bytes.Buffer
	checkGatewayHealth(&buf, srv.URL+"/health")
	if !strings.Contains(buf.String(), "running") {
		t.Errorf("expected running status, got %q", buf.String())
	}
}
