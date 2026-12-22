package mcp

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/strings77wzq/golem/internal/flight"
)

func connectServerClient(t *testing.T, srv *Server) *sdk.ClientSession {
	t.Helper()

	clientTransport, serverTransport := sdk.NewInMemoryTransports()

	srvCtx, srvCancel := context.WithCancel(context.Background())
	t.Cleanup(srvCancel)
	if _, err := srv.Connect(srvCtx, serverTransport); err != nil {
		t.Fatalf("server connect failed: %v", err)
	}

	client := sdk.NewClient(&sdk.Implementation{Name: "test-client", Version: "1.0.0"}, nil)
	session, err := client.Connect(context.Background(), clientTransport, nil)
	if err != nil {
		t.Fatalf("client connect failed: %v", err)
	}
	t.Cleanup(func() { _ = session.Close() })

	return session
}

func TestFlightTools(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "db")
	if err := os.WriteFile(dbPath, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	engine, err := flight.Open(t.Context(), dbPath, filepath.Join(dir, "events.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := engine.Close(); err != nil {
			t.Error(err)
		}
	})

	client := connectServerClient(t, NewFlightServer(engine, "test"))
	for _, tc := range []struct {
		name string
		args map[string]any
		code string
	}{
		{"db_schema", nil, ""},
		{"db_explain", map[string]any{"sql": "SELECT 1"}, ""},
		{"db_query", map[string]any{"sql": "SELECT 1"}, ""},
		{"db_query", map[string]any{"sql": "DELETE FROM x"}, flight.CodeReadOnlyModeViolation},
		{"db_schema", map[string]any{"sql": "SELECT 1"}, flight.CodeInvalidArguments},
		{"db_query", map[string]any{"sql": false}, flight.CodeInvalidArguments},
		{"db_query", map[string]any{"sql": strings.Repeat("x", maxCallArgumentsBytes)}, flight.CodeInvalidArguments},
	} {
		r, err := client.CallTool(context.Background(), &sdk.CallToolParams{Name: tc.name, Arguments: tc.args})
		if err != nil {
			t.Fatal(err)
		}
		var reply flight.Response
		if len(r.Content) != 1 || json.Unmarshal([]byte(r.Content[0].(*sdk.TextContent).Text), &reply) != nil || tc.code != reply.Code || r.IsError != (tc.code != "") {
			t.Fatalf("tool=%s want %q, got %+v", tc.name, tc.code, reply)
		}
	}
}

func TestMcp_ToolsList(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "db")
	if err := os.WriteFile(dbPath, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	engine, err := flight.Open(t.Context(), dbPath, filepath.Join(dir, "events.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := engine.Close(); err != nil {
			t.Error(err)
		}
	})

	client := connectServerClient(t, NewFlightServer(engine, "test"))
	res, err := client.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("list tools: %v", err)
	}
	if len(res.Tools) != len(flight.Tools) {
		t.Fatalf("got %d tools, want %d", len(res.Tools), len(flight.Tools))
	}

	got := make(map[string]bool, len(res.Tools))
	for _, tl := range res.Tools {
		got[tl.Name] = true
	}
	for _, spec := range flight.Tools {
		if !got[spec.Name] {
			t.Errorf("missing expected flight tool %q in ListTools output", spec.Name)
		}
	}
}
