package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/strings77wzq/golem/core/flight"
	"github.com/strings77wzq/golem/feature/mcp"
)

var (
	errDenied = errors.New("policy denied")
	errFlight = errors.New("flight command failed")
)

func flightCommands() []*cobra.Command {
	var commands []*cobra.Command
	for _, entry := range []struct{ name, help string }{
		{"mcp", "Serve three read-only SQLite tools over MCP stdio"},
		{"query", "Run one read-only SQLite SELECT and return JSON"},
		{"check", "Check SQL or a policy regression suite offline"},
		{"replay", "Read local flight events without executing SQL"},
	} {
		cmd := &cobra.Command{Use: entry.name, Short: entry.help, Args: cobra.NoArgs, RunE: runFlight}
		f := cmd.Flags()
		if entry.name != "check" {
			f.String("flight-db", "", "Private event database (default ~/.golem/flight.db)")
		}
		if entry.name == "query" || entry.name == "mcp" {
			f.String("db", "", "Existing local SQLite file (required)")
		}
		if entry.name == "check" || entry.name == "query" {
			f.String("sql", "", "SQL text (default: standard input)")
		}
		if entry.name == "check" {
			f.String("cases", "", "Verify a JSON suite from replay --export-policy-tests")
			cmd.MarkFlagsMutuallyExclusive("cases", "sql")
		}
		if entry.name == "replay" {
			f.String("trace-id", "", "Return one event (default: latest 50)")
			f.Bool("export-policy-tests", false, "Export replayable denial cases as JSON")
			cmd.MarkFlagsMutuallyExclusive("trace-id", "export-policy-tests")
		}
		commands = append(commands, cmd)
	}
	return commands
}

func flightJSON(cmd *cobra.Command, v any, result error) error {
	if err := json.NewEncoder(cmd.OutOrStdout()).Encode(v); err != nil {
		return fmt.Errorf("write response: %w", err)
	}
	return result
}

func flightError(cmd *cobra.Command, code string) error {
	return flightJSON(cmd, flight.Decision{Policy: flight.Policy, Status: "ERROR", Code: code}, errFlight)
}

func runFlight(cmd *cobra.Command, _ []string) (resultErr error) {
	cmd.SilenceErrors = true
	cmd.SilenceUsage = true
	ctx := cmd.Context()
	var query string
	if cmd.Name() == "check" || cmd.Name() == "query" {
		if cmd.Flags().Changed("cases") {
			return runSuite(cmd, mustGetString(cmd, "cases"))
		}
		query = mustGetString(cmd, "sql")
		if !cmd.Flags().Changed("sql") {
			data, err := io.ReadAll(io.LimitReader(cmd.InOrStdin(), flight.MaxSQL+1))
			if err != nil {
				return flightError(cmd, "INPUT_ERROR")
			}
			query = string(data)
		}
		if cmd.Name() == "check" {
			d := flight.Check(query)
			if d.Status == "DENIED" {
				return flightJSON(cmd, d, errDenied)
			}
			return flightJSON(cmd, d, nil)
		}
	}
	path := mustGetString(cmd, "flight-db")
	if path == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return flightError(cmd, "RECORDER_UNAVAILABLE")
		}
		path = filepath.Join(home, ".golem", "flight.db")
	}
	if cmd.Name() == "replay" {
		return runReplay(cmd, path)
	}
	engine, err := flight.Open(ctx, mustGetString(cmd, "db"), path)
	if err != nil {
		if cmd.Name() == "mcp" {
			if _, err := fmt.Fprintln(cmd.ErrOrStderr(), "cannot open SQLite input or flight recorder"); err != nil {
				return err
			}
			return errFlight
		}
		return flightError(cmd, "OPEN_FAILED")
	}
	defer func() { resultErr = errors.Join(resultErr, engine.Close()) }()
	if cmd.Name() == "mcp" {
		ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
		defer stop()
		if err := mcp.NewFlightServer(engine, version).Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
			return errFlight
		}
		return nil
	}
	r := engine.Query(ctx, query)
	switch r.Status {
	case "DENIED":
		return flightJSON(cmd, r, errDenied)
	case "OK":
		return flightJSON(cmd, r, nil)
	default:
		return flightJSON(cmd, r, errFlight)
	}
}

func runSuite(cmd *cobra.Command, path string) error {
	raw, err := os.ReadFile(path)
	var suite flight.Suite
	if err != nil || json.Unmarshal(raw, &suite) != nil {
		return flightError(cmd, "INVALID_SUITE")
	}
	if err := suite.Verify(); err != nil {
		return flightJSON(cmd, map[string]string{"status": "ERROR", "code": "REGRESSION_FAILED", "message": err.Error()}, errFlight)
	}
	return flightJSON(cmd, map[string]any{"status": "OK", "passed": len(suite.Cases), "skipped": suite.Skipped}, nil)
}

func runReplay(cmd *cobra.Command, path string) error {
	if export, err := cmd.Flags().GetBool("export-policy-tests"); err == nil && export {
		suite, err := flight.Export(cmd.Context(), path)
		if err != nil {
			return flightError(cmd, "EXPORT_FAILED")
		}
		return flightJSON(cmd, suite, nil)
	}
	trace := mustGetString(cmd, "trace-id")
	events, err := flight.Replay(cmd.Context(), path, trace)
	if err != nil {
		return flightError(cmd, "REPLAY_FAILED")
	}
	if trace != "" {
		return flightJSON(cmd, events[0], nil)
	}
	return flightJSON(cmd, events, nil)
}
