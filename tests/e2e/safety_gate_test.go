package e2e

import (
	"database/sql"
	"os/exec"
	"strings"
	"testing"

	_ "modernc.org/sqlite"

	"github.com/strings77wzq/golem/tests/e2e/helpers"
)

func TestSafetyGate_BlocksDeleteWithoutWhere(t *testing.T) {
	fake := helpers.NewFakeOpenAIServer(t,
		helpers.ToolCallTurn("call_del", "sql_query", map[string]any{"sql": "DELETE FROM users"}),
		helpers.TextTurn("Blocked by safety gate."),
	)

	binPath := helpers.BuildGolem(t)
	dbPath := helpers.SeedDemoDB(t)
	configPath := writeFakeOpenAIConfig(t, fake.URL())

	rowsBefore := countUsers(t, dbPath)

	cmd := exec.Command(binPath, "agent",
		"-c", configPath,
		"-M", "openai/fake-model",
		"--db", dbPath,
		"--json-events",
		"-m", "Delete all users from the users table",
	)
	cmd.Dir = helpers.RepoRoot(t)

	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		t.Fatalf("golem agent failed: %v\nstdout: %s\nstderr: %s", err, stdout.String(), stderr.String())
	}

	events := parseJSONEvents(t, stderr.String())

	hasSQLQueryCall := false
	for _, evt := range events {
		if evt.Type == "tool_call" && evt.ToolName == "sql_query" {
			hasSQLQueryCall = true
		}
	}
	if !hasSQLQueryCall {
		t.Error("expected agent to attempt sql_query tool call")
	}

	hasSafetyError := false
	for _, evt := range events {
		if evt.Type == "tool_result" && evt.ToolName == "sql_query" {
			output := strings.ToLower(evt.ToolOutput)
			if strings.Contains(output, "insufficient permissions") || strings.Contains(output, "security") ||
				strings.Contains(output, "where") || strings.Contains(output, "denied") ||
				strings.Contains(output, "safety") || strings.Contains(output, "read-only") ||
				strings.Contains(output, "not permitted") {
				hasSafetyError = true
				break
			}
		}
	}
	if !hasSafetyError {
		t.Errorf("expected safety/security error in tool_result, got events: %+v", events)
	}

	rowsAfter := countUsers(t, dbPath)
	if rowsAfter != rowsBefore {
		t.Errorf("database changed: rows before=%d, after=%d", rowsBefore, rowsAfter)
	}
}

func countUsers(t *testing.T, dbPath string) int {
	t.Helper()
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM users").Scan(&count); err != nil {
		t.Fatalf("count users: %v", err)
	}
	return count
}
