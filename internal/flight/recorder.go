package flight

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Event is a closed set of metadata fields recorded for each request.
// It never includes raw SQL, execution plans, result cells, driver errors, or paths.
type Event struct {
	Decision
	Source         string    `json:"source"`
	Trace          string    `json:"trace_id"`
	Started        time.Time `json:"started_at"`
	DurationMS     int64     `json:"duration_ms"`
	Tool           string    `json:"tool"`
	Database       string    `json:"database_id"`
	Fingerprint    string    `json:"fingerprint"`
	Rows           int       `json:"returned_rows"`
	Redacted       int       `json:"redacted_cells"`
	Reason         string    `json:"truncation_reason,omitempty"`
	TruncatedCells int       `json:"truncated_cells"`
	Example        string    `json:"example,omitempty"`
}

func openRecorder(ctx context.Context, path string) (*sql.DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0600)
	if err != nil {
		return nil, err
	}
	if err := f.Close(); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", uri(path, false))
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	// Reject any file containing foreign tables so flight_events cannot be
	// written into an existing application database by mistake.
	var foreign int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_schema
 WHERE type='table' AND name NOT IN ('flight_events','sqlite_sequence')`).Scan(&foreign); err != nil || foreign != 0 {
		return nil, errors.Join(errors.New("expected a dedicated event database"), db.Close())
	}
	var mode string
	if err := db.QueryRowContext(ctx, "PRAGMA journal_mode=WAL").Scan(&mode); err != nil || mode != "wal" {
		return nil, errors.Join(errors.New("WAL unavailable"), db.Close())
	}
	if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS flight_events(
  id INTEGER PRIMARY KEY, trace_id TEXT UNIQUE NOT NULL, decision TEXT NOT NULL, event TEXT NOT NULL
 )`); err != nil {
		return nil, errors.Join(err, db.Close())
	}
	return db, nil
}

func record(ctx context.Context, db *sql.DB, event Event) error {
	data, err := json.Marshal(event)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, "INSERT INTO flight_events(trace_id,decision,event) VALUES(?,?,?)", event.Trace, string(event.Status), string(data))
	return err
}

func readEvents(ctx context.Context, path, query string, visit func(Event), args ...any) (resultErr error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	db, err := sql.Open("sqlite", uri(path, true))
	if err != nil {
		return err
	}
	defer func() { resultErr = errors.Join(resultErr, db.Close()) }()
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer func() { resultErr = errors.Join(resultErr, rows.Close()) }()
	for rows.Next() {
		var data []byte
		if err := rows.Scan(&data); err != nil {
			return err
		}
		var event Event
		if err := json.Unmarshal(data, &event); err != nil {
			return err
		}
		visit(event)
	}
	return rows.Err()
}

// Replay reads recorded metadata from path without opening or executing against
// the original source database. When trace is empty, the 50 newest events are returned.
func Replay(ctx context.Context, path, trace string) ([]Event, error) {
	events := []Event{}
	add := func(e Event) { events = append(events, e) }
	if trace == "" {
		err := readEvents(ctx, path, "SELECT event FROM flight_events ORDER BY id DESC LIMIT 50", add)
		return events, err
	}
	err := readEvents(ctx, path, "SELECT event FROM flight_events WHERE trace_id=?", add, trace)
	if err == nil && len(events) == 0 {
		err = sql.ErrNoRows
	}
	return events, err
}

// Case represents a de-identified offline policy regression test case.
type Case struct {
	Trace  string `json:"trace_id"`
	SQL    string `json:"sql"`
	Code   string `json:"expected_code"`
	Policy string `json:"recorded_policy"`
}

// Suite holds exported replayable denial cases and the count of non-replayable denials.
type Suite struct {
	Cases   []Case `json:"cases"`
	Skipped int    `json:"skipped"`
}

// Export collects replayable static denial cases from the flight recorder at path.
func Export(ctx context.Context, path string) (Suite, error) {
	suite := Suite{Cases: []Case{}}
	err := readEvents(ctx, path, "SELECT event FROM flight_events WHERE decision='DENIED' ORDER BY id", func(e Event) {
		if e.Example == "" {
			suite.Skipped++
			return
		}
		suite.Cases = append(suite.Cases, Case{e.Trace, e.Example, e.Code, e.Policy})
	})
	return suite, err
}

// Verify checks every exported case offline against the current static policy.
// An empty suite fails verification so silent regressions cannot pass.
func (s Suite) Verify() error {
	if len(s.Cases) == 0 {
		return errors.New("no replayable cases")
	}
	for i, c := range s.Cases {
		if c.Code == "" || Check(c.SQL).Code != c.Code {
			return fmt.Errorf("case %d did not reproduce the denial", i+1)
		}
	}
	return nil
}
