// Package db provides the SQLite database driver and connection registry used by agent tools.
package db

import "context"

// Row represents a single database row as a map of column names to values.
type Row map[string]interface{}

// Result represents the result of a non-SELECT query.
type Result struct {
	RowsAffected int64
	LastInsertID int64
}

// SQLDriver is the interface for SQL databases.
type SQLDriver interface {
	Name() string
	Query(ctx context.Context, sql string, args ...interface{}) ([]Row, error)
	Execute(ctx context.Context, sql string, args ...interface{}) (Result, error)
	GetSchema(ctx context.Context) (string, error)
	GetSchemaForTable(ctx context.Context, table string) (string, error)
	Ping(ctx context.Context) error
	Close() error
}
