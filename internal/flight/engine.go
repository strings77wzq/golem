package flight

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

const schemaQuery = `SELECT m.name AS table_name, p.name AS column_name
FROM sqlite_schema AS m JOIN pragma_table_info(m.name) AS p
WHERE m.type='table' AND m.name NOT LIKE 'sqlite_%'
ORDER BY m.name, p.cid`

// Engine owns two physically isolated SQLite pools: a read-only source pool
// and a single-writer event recorder pool. Only the recorder may commit writes.
type Engine struct {
	reader, recorder *sql.DB
	database         string
}

func fingerprint(text string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(text))) }

// uri escapes filenames (including '?' and '#') before adding fixed options.
func uri(path string, readOnly bool) string {
	path = filepath.ToSlash(path)
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	u := url.URL{Scheme: "file", Path: path}
	q := url.Values{"_pragma": {"busy_timeout(1000)", "trusted_schema(0)"}}
	if readOnly {
		q.Set("mode", "ro")
		q.Add("_pragma", "query_only(1)")
	} else {
		q.Set("mode", "rw")
	}
	u.RawQuery = q.Encode()
	return u.String()
}

// Open validates sourcePath and recorderPath as distinct files, opens the
// read-only SQLite source pool, and initializes the dedicated WAL flight recorder.
func Open(ctx context.Context, sourcePath, recorderPath string) (*Engine, error) {
	source, err := filepath.Abs(sourcePath)
	if err != nil {
		return nil, fmt.Errorf("source path: %w", err)
	}
	info, err := os.Stat(source)
	if err != nil || !info.Mode().IsRegular() {
		return nil, errors.New("source must be an existing regular file")
	}
	journal, err := filepath.Abs(recorderPath)
	if err != nil {
		return nil, fmt.Errorf("recorder path: %w", err)
	}
	if other, err := os.Stat(journal); err == nil && os.SameFile(info, other) {
		return nil, errors.New("recorder aliases database")
	}
	for _, s := range []string{"-wal", "-shm", "-journal"} {
		if source+s == journal || journal+s == source {
			return nil, errors.New("recorder overlaps database files")
		}
	}
	reader, err := sql.Open("sqlite", uri(source, true))
	if err != nil {
		return nil, fmt.Errorf("open source: %w", err)
	}
	reader.SetMaxOpenConns(4)
	var version int
	if err := reader.QueryRowContext(ctx, "PRAGMA schema_version").Scan(&version); err != nil {
		return nil, errors.Join(fmt.Errorf("read schema: %w", err), reader.Close())
	}
	recorder, err := openRecorder(ctx, journal)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("open recorder: %w", err), reader.Close())
	}
	return &Engine{reader: reader, recorder: recorder, database: fingerprint(source)}, nil
}

// Close closes both the read-only source pool and the recorder pool.
func (e *Engine) Close() error { return errors.Join(e.reader.Close(), e.recorder.Close()) }

func (e *Engine) queryReadOnly(ctx context.Context, query string, aliases maskedAliases) (reply Response, resultErr error) {
	conn, err := e.reader.Conn(ctx)
	if err != nil {
		return Response{}, err
	}
	defer func() { resultErr = errors.Join(resultErr, conn.Close()) }()
	// Per-connection SQLite caps block escape and memory exhaustion vectors:
	// ATTACHED=0 prevents attaching writable external files; LENGTH=1MiB bounds
	// single-cell allocations (e.g. zeroblob); COLUMN=256 limits wide projections.
	for id, limit := range map[int]int{
		sqlite3.SQLITE_LIMIT_ATTACHED: 0,
		sqlite3.SQLITE_LIMIT_LENGTH:   1 << 20,
		sqlite3.SQLITE_LIMIT_COLUMN:   256,
	} {
		if _, err := sqlite.Limit(conn, id, limit); err != nil {
			return Response{}, err
		}
	}
	rows, err := conn.QueryContext(ctx, query)
	if err != nil {
		return Response{}, err
	}
	return scan(ctx, rows, aliases)
}

func (e *Engine) decideAndExecute(ctx context.Context, tool, query string) Response {
	var aliases maskedAliases
	switch tool {
	case "db_schema":
		query = schemaQuery
	case "db_query", "db_explain":
		var d Decision
		d, aliases = evaluate(query)
		if d.Status != StatusAllow {
			return Response{Decision: d}
		}
		if tool == "db_explain" {
			query = "EXPLAIN QUERY PLAN " + query
		}
	default:
		return Response{Decision: Decision{Policy: Policy, Status: StatusDenied, Code: CodeInvalidArguments}}
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	r, err := e.queryReadOnly(ctx, query, aliases)
	if err != nil {
		code := CodeQueryFailed
		if ctx.Err() != nil {
			code = CodeQueryCancelled
		}
		return Response{Decision: Decision{Policy: Policy, Status: StatusError, Code: code}}
	}
	r.Decision = Decision{Policy: Policy, Status: StatusOK}
	return r
}

// Query executes a CLI statement under the same policy and recording contract as MCP.
func (e *Engine) Query(ctx context.Context, query string) Response {
	return e.handle(ctx, "cli", "db_query", query)
}

// Call handles a single MCP tool invocation against the configured SQLite copy.
func (e *Engine) Call(ctx context.Context, tool, query string) Response {
	return e.handle(ctx, "mcp", tool, query)
}

func (e *Engine) handle(ctx context.Context, source, tool, query string) Response {
	start := time.Now()
	if !IsKnownTool(tool) {
		tool = "invalid"
	}
	reply := e.decideAndExecute(ctx, tool, query)
	reply.Trace = uuid.NewString()
	event := Event{
		Source: source, Trace: reply.Trace, Decision: reply.Decision, Database: e.database,
		Fingerprint: fingerprint(query), Tool: tool, Rows: len(reply.Rows),
		Redacted: reply.Redacted, Reason: reply.Reason, TruncatedCells: reply.TruncatedCells,
		Started: start.UTC(), DurationMS: time.Since(start).Milliseconds(),
	}
	if reply.Status == StatusDenied {
		event.Example = regressionSQL(query, reply.Code)
	}
	// Detach from caller cancellation with a short dedicated deadline so cancelled
	// or timed-out queries still leave a terminal audit record on disk.
	audit, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	// Fail-Closed: never release query data if the terminal decision cannot be recorded.
	if err := record(audit, e.recorder, event); err != nil {
		return Response{Trace: reply.Trace, Decision: Decision{Policy: Policy, Status: StatusError, Code: CodeRecorderUnavailable}}
	}
	return reply
}
