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

	"github.com/strings77wzq/golem/internal/flight"
	"github.com/strings77wzq/golem/internal/transport/mcp"
)

var (
	errDenied = errors.New("policy denied")
	errFlight = errors.New("flight command failed")
)

func newMCPCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "mcp",
		GroupID: "flight",
		Short:   "Serve three read-only SQLite tools over MCP stdio",
		Args:    cobra.NoArgs,
		RunE:    runMCP,
	}
	cmd.Flags().String("db", "", "Existing local SQLite file (required)")
	cmd.Flags().String("flight-db", "", "Private event database (default ~/.golem/flight.db)")
	return cmd
}

func newQueryCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "query",
		GroupID: "flight",
		Short:   "Run one read-only SQLite SELECT and return JSON",
		Args:    cobra.NoArgs,
		RunE:    runQuery,
	}
	cmd.Flags().String("db", "", "Existing local SQLite file (required)")
	cmd.Flags().String("sql", "", "SQL text (default: standard input)")
	cmd.Flags().String("flight-db", "", "Private event database (default ~/.golem/flight.db)")
	return cmd
}

func newCheckCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "check",
		GroupID: "flight",
		Short:   "Check SQL or a policy regression suite offline",
		Args:    cobra.NoArgs,
		RunE:    runCheck,
	}
	cmd.Flags().String("sql", "", "SQL text (default: standard input)")
	cmd.Flags().String("cases", "", "Verify a JSON suite from replay --export-policy-tests")
	cmd.MarkFlagsMutuallyExclusive("cases", "sql")
	return cmd
}

func newReplayCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "replay",
		GroupID: "flight",
		Short:   "Read local flight events without executing SQL",
		Args:    cobra.NoArgs,
		RunE:    runReplay,
	}
	cmd.Flags().String("flight-db", "", "Private event database (default ~/.golem/flight.db)")
	cmd.Flags().String("trace-id", "", "Return one event (default: latest 50)")
	cmd.Flags().Bool("export-policy-tests", false, "Export replayable denial cases as JSON")
	cmd.MarkFlagsMutuallyExclusive("trace-id", "export-policy-tests")
	return cmd
}

func runMCP(cmd *cobra.Command, _ []string) (resultErr error) {
	silenceFlightCmd(cmd)
	recorderPath, ok := resolveFlightDBPath(cmd)
	if !ok {
		return errFlight
	}

	engine, err := flight.Open(cmd.Context(), mustGetString(cmd, "db"), recorderPath)
	if err != nil {
		if _, werr := fmt.Fprintln(cmd.ErrOrStderr(), "cannot open SQLite input or flight recorder"); werr != nil {
			return werr
		}
		return errFlight
	}
	defer func() { resultErr = errors.Join(resultErr, engine.Close()) }()

	ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := mcp.NewFlightServer(engine, version).Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
		return errFlight
	}
	return nil
}

func runQuery(cmd *cobra.Command, _ []string) (resultErr error) {
	silenceFlightCmd(cmd)
	query, err := readSQLInput(cmd)
	if err != nil {
		return flightError(cmd, "INPUT_ERROR")
	}

	recorderPath, ok := resolveFlightDBPath(cmd)
	if !ok {
		return flightError(cmd, flight.CodeRecorderUnavailable)
	}

	engine, err := flight.Open(cmd.Context(), mustGetString(cmd, "db"), recorderPath)
	if err != nil {
		return flightError(cmd, "OPEN_FAILED")
	}
	defer func() { resultErr = errors.Join(resultErr, engine.Close()) }()

	r := engine.Query(cmd.Context(), query)
	switch r.Status {
	case flight.StatusDenied:
		return flightJSON(cmd, r, errDenied)
	case flight.StatusOK:
		return flightJSON(cmd, r, nil)
	default:
		return flightJSON(cmd, r, errFlight)
	}
}

func runCheck(cmd *cobra.Command, _ []string) error {
	silenceFlightCmd(cmd)
	if cmd.Flags().Changed("cases") {
		return runFlightSuite(cmd, mustGetString(cmd, "cases"))
	}

	query, err := readSQLInput(cmd)
	if err != nil {
		return flightError(cmd, "INPUT_ERROR")
	}

	d := flight.Check(query)
	if d.Status == flight.StatusDenied {
		return flightJSON(cmd, d, errDenied)
	}
	return flightJSON(cmd, d, nil)
}

func runReplay(cmd *cobra.Command, _ []string) error {
	silenceFlightCmd(cmd)
	recorderPath, ok := resolveFlightDBPath(cmd)
	if !ok {
		return flightError(cmd, flight.CodeRecorderUnavailable)
	}

	if export, err := cmd.Flags().GetBool("export-policy-tests"); err == nil && export {
		suite, err := flight.Export(cmd.Context(), recorderPath)
		if err != nil {
			return flightError(cmd, "EXPORT_FAILED")
		}
		return flightJSON(cmd, suite, nil)
	}

	trace := mustGetString(cmd, "trace-id")
	events, err := flight.Replay(cmd.Context(), recorderPath, trace)
	if err != nil {
		return flightError(cmd, "REPLAY_FAILED")
	}
	if trace != "" {
		return flightJSON(cmd, events[0], nil)
	}
	return flightJSON(cmd, events, nil)
}

func runFlightSuite(cmd *cobra.Command, path string) error {
	raw, err := os.ReadFile(path) // #nosec G304 -- CLI tool, file path from user input
	var suite flight.Suite
	if err != nil || json.Unmarshal(raw, &suite) != nil {
		return flightError(cmd, "INVALID_SUITE")
	}
	if err := suite.Verify(); err != nil {
		return flightJSON(cmd, map[string]string{
			"status":  "ERROR",
			"code":    "REGRESSION_FAILED",
			"message": err.Error(),
		}, errFlight)
	}
	return flightJSON(cmd, map[string]any{
		"status":  "OK",
		"passed":  len(suite.Cases),
		"skipped": suite.Skipped,
	}, nil)
}

func silenceFlightCmd(cmd *cobra.Command) {
	cmd.SilenceErrors = true
	cmd.SilenceUsage = true
}

func readSQLInput(cmd *cobra.Command) (string, error) {
	if cmd.Flags().Changed("sql") {
		return mustGetString(cmd, "sql"), nil
	}
	data, err := io.ReadAll(io.LimitReader(cmd.InOrStdin(), flight.MaxSQL+1))
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func resolveFlightDBPath(cmd *cobra.Command) (string, bool) {
	path := mustGetString(cmd, "flight-db")
	if path != "" {
		return path, true
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", false
	}
	return filepath.Join(home, ".golem", "flight.db"), true
}

func flightJSON(cmd *cobra.Command, v any, result error) error {
	if err := json.NewEncoder(cmd.OutOrStdout()).Encode(v); err != nil {
		return fmt.Errorf("write response: %w", err)
	}
	return result
}

func flightError(cmd *cobra.Command, code string) error {
	return flightJSON(cmd, flight.Decision{
		Policy: flight.Policy,
		Status: flight.StatusError,
		Code:   code,
	}, errFlight)
}
