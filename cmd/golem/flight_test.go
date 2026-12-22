package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFlightCommands(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	db := filepath.Join(dir, "example.db")
	f, err := sql.Open("sqlite", db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.Exec("CREATE TABLE t (n INTEGER)"); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	run := func(input string, want error, args ...string) string {
		t.Helper()
		root := NewRootCommand()
		var out, stderr bytes.Buffer
		root.SetOut(&out)
		root.SetErr(&stderr)
		root.SetIn(strings.NewReader(input))
		root.SetArgs(args)
		err := root.Execute()
		if !errors.Is(err, want) || !json.Valid(out.Bytes()) || stderr.Len() != 0 {
			t.Fatalf("args %v: %v, %s, %s", args, err, out.String(), stderr.String())
		}
		return out.String()
	}
	run("SELECT 1", nil, "check")
	run("SELECT 1; SELECT 2", errDenied, "check")
	if _, err := os.Stat(filepath.Join(dir, ".golem")); !os.IsNotExist(err) {
		t.Fatal("offline check initialized a recorder")
	}
	run("", errFlight, "query", "--db", db+".missing", "--sql", "SELECT 1")
	run("", errFlight, "check", "--cases", db+".missing")
	run("", errFlight, "replay", "--trace-id", "unknown")
	data := run("SELECT n FROM t", nil, "query", "--db", db)
	if !strings.Contains(data, `"rows":[]`) {
		t.Fatalf("successful empty query must return an array: %s", data)
	}
	run("DELETE FROM t", errDenied, "query", "--db", db)
	run("SELECT non_existing FROM t", errFlight, "query", "--db", db)
	history := run("", nil, "replay")
	if !strings.Contains(history, `"source":"cli"`) {
		t.Fatal(history)
	}
	suite := run("", nil, "replay", "--export-policy-tests")
	path := filepath.Join(dir, "cases.json")
	if err := os.WriteFile(path, []byte(suite), 0600); err != nil {
		t.Fatal(err)
	}
	run("", nil, "check", "--cases", path)
}
