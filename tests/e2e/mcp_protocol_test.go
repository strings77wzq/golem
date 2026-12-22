package e2e

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/strings77wzq/golem/tests/e2e/helpers"
)

// mcpHandshake performs the mandatory MCP stdio initialization sequence
// (initialize -> response -> notifications/initialized) before tool calls.
func mcpHandshake(t *testing.T, stdin io.Writer, scanner *bufio.Scanner) {
	t.Helper()

	initReq := `{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"golem-e2e","version":"0.1.0"}}}`
	if _, err := stdin.Write([]byte(initReq + "\n")); err != nil {
		t.Fatalf("write initialize: %v", err)
	}

	if !scanner.Scan() {
		t.Fatalf("no initialize response from mcp (err=%v)", scanner.Err())
	}
	line := scanner.Text()

	var initResp struct {
		ID     *int
		Result struct {
			ProtocolVersion string
			Capabilities    struct{ Tools json.RawMessage }
		}
		Error *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(line), &initResp); err != nil {
		t.Fatalf("parse initialize response: %v\nraw: %s", err, line)
	}
	if initResp.Error != nil {
		t.Fatalf("MCP initialize error: %d %s", initResp.Error.Code, initResp.Error.Message)
	}

	if initResp.ID == nil || *initResp.ID != 0 || initResp.Result.ProtocolVersion != "2025-03-26" || initResp.Result.Capabilities.Tools == nil {
		t.Fatalf("incomplete MCP handshake: %s", line)
	}
	initializedNote := `{"jsonrpc":"2.0","method":"notifications/initialized"}`
	if _, err := stdin.Write([]byte(initializedNote + "\n")); err != nil {
		t.Fatalf("write notifications/initialized: %v", err)
	}
}

func TestMcp_ToolsListIncludesFlightTools(t *testing.T) {
	binPath := helpers.BuildGolem(t)
	dbPath := helpers.SeedDemoDB(t)
	ledgerPath := filepath.Join(t.TempDir(), "flight.db")

	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binPath, "mcp", "--db", dbPath, "--flight-db", ledgerPath)
	cmd.Dir = helpers.RepoRoot(t)

	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatalf("stdin pipe: %v", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatalf("stdout pipe: %v", err)
	}

	if err := cmd.Start(); err != nil {
		t.Fatalf("start mcp: %v", err)
	}
	defer func() {
		_ = stdin.Close()
		_ = cmd.Wait()
	}()

	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	mcpHandshake(t, stdin, scanner)

	req := `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
	if _, err := stdin.Write([]byte(req + "\n")); err != nil {
		t.Fatalf("write tools/list: %v", err)
	}

	if !scanner.Scan() {
		t.Fatalf("no response from mcp (err=%v)", scanner.Err())
	}
	line := scanner.Text()

	var resp struct {
		Result struct {
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
		} `json:"result"`
		Error *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(line), &resp); err != nil {
		t.Fatalf("parse response: %v\nraw: %s", err, line)
	}
	if resp.Error != nil {
		t.Fatalf("MCP error: %d %s", resp.Error.Code, resp.Error.Message)
	}

	var toolNames []string
	for _, tl := range resp.Result.Tools {
		toolNames = append(toolNames, tl.Name)
	}
	slices.Sort(toolNames)
	want := []string{"db_explain", "db_query", "db_schema"}
	if !slices.Equal(toolNames, want) {
		t.Errorf("tools/list = %v, want %v", toolNames, want)
	}
}

func TestMcp_ToolsCallDbQuery(t *testing.T) {
	binPath := helpers.BuildGolem(t)
	dbPath := helpers.SeedDemoDB(t)
	ledgerPath := filepath.Join(t.TempDir(), "flight.db")

	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binPath, "mcp", "--db", dbPath, "--flight-db", ledgerPath)
	cmd.Dir = helpers.RepoRoot(t)

	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatalf("stdin pipe: %v", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatalf("stdout pipe: %v", err)
	}

	if err := cmd.Start(); err != nil {
		t.Fatalf("start mcp: %v", err)
	}
	defer func() {
		_ = stdin.Close()
		_ = cmd.Wait()
	}()

	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	mcpHandshake(t, stdin, scanner)

	req := `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"db_query","arguments":{"sql":"SELECT COUNT(*) AS cnt FROM users"}}}`
	if _, err := stdin.Write([]byte(req + "\n")); err != nil {
		t.Fatalf("write tools/call: %v", err)
	}

	if !scanner.Scan() {
		t.Fatalf("no response from mcp (err=%v)", scanner.Err())
	}
	line := scanner.Text()

	var resp struct {
		Result struct {
			IsError bool
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
		Error *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(line), &resp); err != nil {
		t.Fatalf("parse response: %v\nraw: %s", err, line)
	}
	if resp.Error != nil {
		t.Fatalf("MCP error: %d %s", resp.Error.Code, resp.Error.Message)
	}

	if resp.Result.IsError || len(resp.Result.Content) == 0 {
		t.Fatalf("expected successful non-empty content, got %+v", resp.Result)
	}

	var reply flightReply
	if err := json.Unmarshal([]byte(resp.Result.Content[0].Text), &reply); err != nil {
		t.Fatalf("parse flight response JSON: %v\nraw: %s", err, resp.Result.Content[0].Text)
	}
	if reply.Status != "OK" {
		t.Fatalf("expected status OK, got %+v", reply)
	}
	if !slices.Contains(reply.Columns, "cnt") {
		t.Errorf("expected columns to contain cnt, got %v", reply.Columns)
	}
	if len(reply.Rows) != 1 || len(reply.Rows[0]) != 1 || reply.Rows[0][0] != float64(5) {
		t.Errorf("expected rows [[5]], got %+v", reply.Rows)
	}
}
