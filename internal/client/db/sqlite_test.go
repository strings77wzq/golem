package db

import (
	"context"
	"path/filepath"
	"testing"
)

func TestRegistrySQL(t *testing.T) {
	reg := NewRegistry()

	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "test.db")

	driver := NewSQLiteDriver("test-sqlite", dbPath)
	if err := driver.Connect(context.Background()); err != nil {
		t.Fatalf("Connect failed: %v", err)
	}
	defer driver.Close()

	if err := reg.RegisterSQL("test-sqlite", driver); err != nil {
		t.Fatalf("RegisterSQL failed: %v", err)
	}

	got, err := reg.GetSQL("test-sqlite")
	if err != nil {
		t.Fatalf("GetSQL failed: %v", err)
	}
	if got.Name() != "test-sqlite" {
		t.Errorf("Name = %q, want %q", got.Name(), "test-sqlite")
	}

	list := reg.List()
	if _, ok := list["test-sqlite"]; !ok {
		t.Error("expected test-sqlite in list")
	}
}

func TestRegistrySQLDuplicate(t *testing.T) {
	reg := NewRegistry()
	driver := NewSQLiteDriver("test", ":memory:")

	if err := reg.RegisterSQL("test", driver); err != nil {
		t.Fatal(err)
	}

	if err := reg.RegisterSQL("test", driver); err == nil {
		t.Error("expected error for duplicate registration")
	}
}

func TestRegistryDefault(t *testing.T) {
	reg := NewRegistry()
	reg.SetDefault("mydb")

	if reg.Default() != "mydb" {
		t.Errorf("Default = %q, want %q", reg.Default(), "mydb")
	}
}

func TestRegistryGetNotFound(t *testing.T) {
	reg := NewRegistry()
	if _, err := reg.GetSQL("nonexistent"); err == nil {
		t.Error("expected error for nonexistent SQL driver")
	}
}

func TestRegistryClose(t *testing.T) {
	reg := NewRegistry()

	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "test.db")

	driver := NewSQLiteDriver("test-sqlite", dbPath)
	if err := driver.Connect(context.Background()); err != nil {
		t.Fatal(err)
	}
	reg.RegisterSQL("test-sqlite", driver)

	if err := reg.Close(); err != nil {
		t.Errorf("Close failed: %v", err)
	}
}

func TestSQLiteDriver(t *testing.T) {
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "test.db")

	driver := NewSQLiteDriver("test", dbPath)
	ctx := context.Background()

	if err := driver.Connect(ctx); err != nil {
		t.Fatalf("Connect failed: %v", err)
	}
	defer driver.Close()

	if _, err := driver.Execute(ctx, "CREATE TABLE users (id INTEGER PRIMARY KEY, name TEXT, email TEXT)"); err != nil {
		t.Fatalf("Create table failed: %v", err)
	}

	if _, err := driver.Execute(ctx, "INSERT INTO users (name, email) VALUES (?, ?)", "alice", "alice@example.com"); err != nil {
		t.Fatalf("Insert failed: %v", err)
	}

	rows, err := driver.Query(ctx, "SELECT * FROM users WHERE name = ?", "alice")
	if err != nil {
		t.Fatalf("Query failed: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("expected 1 row, got %d", len(rows))
	}
	if rows[0]["name"] != "alice" {
		t.Errorf("name = %v, want alice", rows[0]["name"])
	}

	schema, err := driver.GetSchema(ctx)
	if err != nil {
		t.Fatalf("GetSchema failed: %v", err)
	}
	if schema == "" {
		t.Error("expected non-empty schema")
	}

	if err := driver.Ping(ctx); err != nil {
		t.Errorf("Ping failed: %v", err)
	}
}

func TestSQLiteDriverNotConnected(t *testing.T) {
	driver := NewSQLiteDriver("test", ":memory:")
	if _, err := driver.Query(context.Background(), "SELECT 1"); err == nil {
		t.Error("expected error for disconnected driver")
	}
}

func TestNewRegistry(t *testing.T) {
	reg := NewRegistry()
	if reg == nil {
		t.Fatal("expected non-nil registry")
	}
	if len(reg.List()) != 0 {
		t.Errorf("expected empty list, got %d", len(reg.List()))
	}
}
