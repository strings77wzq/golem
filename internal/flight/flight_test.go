package flight

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPolicy(t *testing.T) {
	for _, tc := range []struct{ sql, code string }{
		{"", "EMPTY_SQL"}, {"-- comment", "EMPTY_SQL"}, {"select from", "PARSE_FAILED"}, {"SELECT 1\x00", "PARSE_FAILED"},
		{"SELECT ';' AS x; -- single", ""}, {"SELECT 1; SELECT 2", "MULTI_STATEMENT_FORBIDDEN"},
		{"SELECT 1 UNION ALL SELECT 2", ""}, {"WITH a AS (SELECT 1 AS n) SELECT n FROM a", ""},
		{"SELECT (SELECT unknown_func(1))", "DENIED_FUNCTION"}, {"SELECT count(*) FROM users", ""},
		{"SELECT ?", "UNSUPPORTED_OPERATION"}, {"PRAGMA user_version", "UNSUPPORTED_OPERATION"},
		{"SELECT * FROM pragma_table_info('users')", "UNSUPPORTED_OPERATION"},
		{"DELETE FROM users", "READ_ONLY_MODE_VIOLATION"}, {"WITH a AS (SELECT 1) DELETE FROM users", "READ_ONLY_MODE_VIOLATION"},
		{"CREATE TABLE demo(id INTEGER)", "UNSUPPORTED_OPERATION"}, {strings.Repeat(" ", 32769), "SQL_TOO_LARGE"},
	} {
		got := Check(tc.sql)
		if got.Code != tc.code || (got.Status == "ALLOW") != (tc.code == "") {
			t.Errorf("%.60q: %+v want %s", tc.sql, got, tc.code)
		}
	}
}

func fixture(t *testing.T) (string, string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "demo #1.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`CREATE TABLE users(id INTEGER PRIMARY KEY, email TEXT, secret TEXT);
 INSERT INTO users VALUES(1,'one@example.com','private-needle'),(2,NULL,NULL);
 CREATE TABLE nums(n INTEGER PRIMARY KEY);
 WITH RECURSIVE gen(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM gen WHERE i<200) INSERT INTO nums SELECT i FROM gen;`)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	return path, filepath.Join(dir, "private", "flight.db")
}

func openFixture(t *testing.T) (*Engine, string) {
	t.Helper()
	path, log := fixture(t)
	engine, err := Open(t.Context(), path, log)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := engine.Close(); err != nil {
			t.Error(err)
		}
	})
	return engine, log
}

func TestQueryLimits(t *testing.T) {
	e, _ := openFixture(t)
	for _, tc := range []struct {
		limit  string
		n      int
		reason string
	}{
		{"LIMIT 0", 0, ""}, {"LIMIT (1+1) OFFSET 2", 2, ""}, {"LIMIT 100", 100, ""}, {"LIMIT 101", 100, "rows"}, {"", 100, "rows"},
	} {
		r := e.Call(t.Context(), "db_query", "SELECT n AS k,n+1 AS k FROM nums ORDER BY n "+tc.limit)
		if r.Status != "OK" || len(r.Rows) != tc.n || fmt.Sprint(r.Columns) != "[k k]" || r.Truncated != (tc.reason != "") || r.Reason != tc.reason {
			t.Fatalf("%s: %+v", tc.limit, r)
		}
		if tc.n == 2 && fmt.Sprint(r.Rows[0]) != "[3 4]" {
			t.Fatal(r.Rows)
		}
	}
	r := e.Call(t.Context(), "db_query", "SELECT email,secret,id,'one@example.com' AS note FROM users ORDER BY id")
	if r.Redacted != 4 || fmt.Sprint(r.Rows) != "[[[REDACTED] [REDACTED] 1 [REDACTED]] [<nil> <nil> 2 [REDACTED]]]" {
		t.Fatal(r)
	}
	r = e.Call(t.Context(), "db_query", "SELECT '"+strings.Repeat("美", 600)+"' AS txt FROM nums")
	b, err := json.Marshal(r)
	if err != nil || len(b) > 65536 || !r.Truncated || r.Reason != "bytes" || len(r.Rows) == 0 || r.TruncatedCells != len(r.Rows) || len([]rune(r.Rows[0][0].(string))) > 512 {
		t.Fatalf("bytes=%d cells=%d rows=%d status=%s", len(b), r.TruncatedCells, len(r.Rows), r.Status)
	}
	if r := e.Call(t.Context(), "db_query", "SELECT zeroblob(8) AS b"); r.Redacted != 1 {
		t.Fatal(r)
	}
}

func TestReadOnlyAndErrors(t *testing.T) {
	path, log := fixture(t)
	ctx := t.Context()
	if _, err := Open(ctx, path, path); err == nil {
		t.Fatal("same file")
	}
	if _, err := Open(ctx, path+"-missing", log); err == nil {
		t.Fatal("missing file")
	}
	if _, err := os.Stat(path + "-missing"); !os.IsNotExist(err) {
		t.Fatal("created source")
	}
	e, err := Open(ctx, path, log)
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	if _, err := e.reader.ExecContext(ctx, "DELETE FROM users"); err == nil {
		t.Fatal("driver allowed mutation")
	}
	for _, q := range []string{"SELECT * FROM missing_private", "SELECT abs(-9223372036854775808)", "SELECT 1 UNION ALL SELECT abs(-9223372036854775808)"} {
		r := e.Call(ctx, "db_query", q)
		if r.Status != "ERROR" || len(r.Rows) > 0 || strings.Contains(fmt.Sprint(r), "missing_private") {
			t.Fatalf("%q: %+v", q, r)
		}
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if r := e.Call(cancelled, "db_query", "SELECT 1"); r.Status != "ERROR" || len(r.Rows) > 0 {
		t.Fatal(r)
	}
	if r := e.Call(ctx, "db_explain", "DELETE FROM users"); r.Status != "DENIED" {
		t.Fatal(r)
	}
	if err := e.recorder.Close(); err != nil {
		t.Fatal(err)
	}
	if r := e.Call(ctx, "db_query", "SELECT * FROM users"); r.Code != "RECORDER_UNAVAILABLE" || len(r.Rows) > 0 {
		t.Fatal(r)
	}
}

func TestRecorder(t *testing.T) {
	e, path := openFixture(t)
	ctx := t.Context()
	bad := e.Call(ctx, "db_query", "/* private-needle */ UPDATE users SET email='private-needle' WHERE id=99")
	e.Call(ctx, "db_query", "SELECT email FROM users")
	e.Call(ctx, "db_query", "SELECT 1; SELECT 55")
	e.Call(ctx, "db_query", "SELECT FROM")
	events, err := Replay(ctx, path, "")
	if err != nil || len(events) != 4 {
		t.Fatalf("%+v %v", events, err)
	}
	one, err := Replay(ctx, path, bad.Trace)
	if err != nil || len(one) != 1 || one[0].Status != "DENIED" || one[0].Policy == "" || one[0].Database == "" || one[0].Fingerprint == "" {
		t.Fatalf("%+v %v", one, err)
	}
	if _, err := Replay(ctx, path, "missing"); err == nil {
		t.Fatal("missing trace")
	}
	suite, err := Export(ctx, path)
	if err != nil || len(suite.Cases) != 2 || suite.Skipped != 1 || suite.Verify() != nil {
		t.Fatalf("%+v %v", suite, err)
	}
	data, err := json.Marshal([]any{events, suite})
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"private-needle", "users", "email", "one@example.com", "demo #1.db"} {
		if bytes.Contains(data, []byte(secret)) {
			t.Fatalf("%s revealed in %s", secret, data)
		}
	}
	suite.Cases[0].SQL = "SELECT 1"
	if suite.Verify() == nil || (Suite{}).Verify() == nil {
		t.Fatal("invalid suite passed")
	}
	for _, suffix := range []string{"", "-wal"} {
		b, err := os.ReadFile(path + suffix)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(b, []byte("private-needle")) {
			t.Fatal("raw input on disk")
		}
	}
}
func TestSensitiveAliases(t *testing.T) {
	e, _ := openFixture(t)
	for _, q := range []string{
		"SELECT secret AS note FROM users WHERE id=1",
		"SELECT u.secret AS x FROM users u WHERE id=1",
		"SELECT 'one@example.com'",
	} {
		r := e.Call(t.Context(), "db_query", q)
		raw, err := json.Marshal(r)
		if err != nil || r.Status != "OK" || r.Redacted != 1 || bytes.Contains(raw, []byte("private-needle")) || bytes.Contains(raw, []byte("one@example.com")) {
			t.Errorf("sensitive projection was not masked for %q", q)
		}
	}
}

func TestConcurrentEvents(t *testing.T) {
	e, path := openFixture(t)
	ctx := t.Context()
	const calls = 20
	replies := make(chan Response, calls)
	for range calls {
		go func() { replies <- e.Call(ctx, "db_query", "SELECT id FROM users ORDER BY id") }()
	}
	want := map[string]bool{}
	for range calls {
		r := <-replies
		if r.Status != "OK" || len(r.Rows) != 2 || r.Trace == "" || want[r.Trace] {
			t.Fatal(r)
		}
		want[r.Trace] = true
	}
	events, err := Replay(ctx, path, "")
	if err != nil || len(events) != calls {
		t.Fatalf("recorded %d events: %v", len(events), err)
	}
	for _, event := range events {
		if !want[event.Trace] || event.Rows != 2 {
			t.Fatal(event)
		}
		delete(want, event.Trace)
	}
}

func TestSourceIsolation(t *testing.T) {
	path, log := fixture(t)
	ctx := t.Context()
	if err := os.Rename(path, path+"?mode=rw"); err != nil {
		t.Fatal(err)
	}
	path += "?mode=rw"
	alt := filepath.Join(filepath.Dir(path), "alias.db")
	if err := os.Link(path, alt); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(ctx, path, alt); err == nil {
		t.Fatal("hard-linked recorder")
	}
	if _, err := Open(ctx, path, path+"-wal"); err == nil {
		t.Fatal("WAL collision")
	}
	other, _ := fixture(t)
	if _, err := Open(ctx, path, other); err == nil {
		t.Fatal("foreign recorder")
	}
	e, err := Open(ctx, path, log)
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	if r := e.Call(ctx, "db_query", "SELECT COUNT(*) FROM users"); r.Status != "OK" {
		t.Fatal(r)
	}
	if r := e.Call(ctx, "db_query", "SELECT zeroblob(2000000)"); r.Status != "ERROR" {
		t.Fatal("cell size limit")
	}
	if r := e.Call(ctx, "db_schema", ""); r.Status != "OK" || len(r.Rows) != 4 {
		t.Fatal(r)
	}
	if _, err := Replay(ctx, path+"missing", ""); err == nil {
		t.Fatal("missing recorder")
	}
}
