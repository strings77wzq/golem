// Package database provides SQL tools for database operations.
package database

import (
	"context"
	"fmt"

	"github.com/strings77wzq/golem/internal/client/db"
	"github.com/strings77wzq/golem/internal/tool"
)

// SQLSchemaTool returns database schema information.
type SQLSchemaTool struct {
	registry *db.Registry
}

// NewSQLSchemaTool creates a new SQL schema tool.
func NewSQLSchemaTool(registry *db.Registry) *SQLSchemaTool {
	return &SQLSchemaTool{registry: registry}
}

func (t *SQLSchemaTool) Name() string { return "sql_schema" }
func (t *SQLSchemaTool) Description() string {
	return "Get database schema information (tables, columns, types)"
}

func (t *SQLSchemaTool) Parameters() []tool.ToolParameter {
	return []tool.ToolParameter{
		{Name: "database", Type: "string", Description: "Database name", Required: false},
		{Name: "table", Type: "string", Description: "Specific table name (omit for full schema)", Required: false},
	}
}

func (t *SQLSchemaTool) Execute(ctx context.Context, args map[string]interface{}) (*tool.ToolResult, error) {
	dbName := t.getDefaultDB(args)
	table, _ := args["table"].(string)

	driver, err := t.registry.GetSQL(dbName)
	if err != nil {
		return &tool.ToolResult{ForLLM: fmt.Sprintf("Error: %v", err), IsError: true}, nil
	}

	var schema string
	if table != "" {
		// Guard: validate the LLM-supplied table identifier against the strict
		// charset AND the live schema before interpolating it into a query. This
		// blocks identifier-injection (e.g. "users; DROP TABLE users--") by
		// rejecting any payload that is not a known table name.
		if _, err := validateTableIdentifier(ctx, driver, table); err != nil {
			return &tool.ToolResult{
				ForLLM:  fmt.Sprintf("Error: invalid table identifier: %v", err),
				IsError: true,
			}, nil
		}
		schema, err = driver.GetSchemaForTable(ctx, table)
	} else {
		schema, err = driver.GetSchema(ctx)
	}

	if err != nil {
		return &tool.ToolResult{ForLLM: fmt.Sprintf("Schema error: %v", err), IsError: true}, nil
	}

	return &tool.ToolResult{ForLLM: schema, ForUser: "Schema retrieved"}, nil
}

func (t *SQLSchemaTool) getDefaultDB(args map[string]interface{}) string {
	if db, ok := args["database"].(string); ok && db != "" {
		return db
	}
	return t.registry.Default()
}
