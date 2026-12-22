package flight

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
)

const (
	maxRows = 100
	// Reserve space for trace metadata and the MCP result envelope. Account
	// for JSON string escaping because MCP returns JSON in a text block.
	rowBudget = 60 << 10
)

// Response is the structured result returned by CLI query and MCP tool calls.
type Response struct {
	Decision
	Trace          string   `json:"trace_id"`
	Columns        []string `json:"columns,omitempty"`
	Rows           [][]any  `json:"rows"`
	Redacted       int      `json:"redacted_cells"`
	Truncated      bool     `json:"truncated"`
	Reason         string   `json:"truncation_reason,omitempty"`
	TruncatedCells int      `json:"truncated_cells"`
	Trust          string   `json:"data_trust,omitempty"`
}

func wireSize(value any) (int, error) {
	b, err := json.Marshal(value)
	if err != nil {
		return 0, err
	}
	quoted, err := json.Marshal(string(b))
	return len(quoted), err
}

func scan(ctx context.Context, rows *sql.Rows, aliases maskedAliases) (reply Response, resultErr error) {
	defer func() { resultErr = errors.Join(resultErr, rows.Close()) }()
	cols, err := rows.Columns()
	if err != nil {
		return Response{}, err
	}
	sensitive := make([]bool, len(cols))
	for i, name := range cols {
		sensitive[i] = privateColumn.MatchString(name) || aliases[strings.ToLower(name)]
		if privateValue.MatchString(name) {
			cols[i] = "[REDACTED]"
		}
	}
	size, err := wireSize(cols)
	if err != nil || size > rowBudget {
		return Response{}, errors.New("column headers exceed budget")
	}
	out := Response{Columns: cols, Rows: [][]any{}, Trust: "untrusted_external_data"}
	dst := make([]any, len(cols))
	for rows.Next() {
		if err := ctx.Err(); err != nil {
			return Response{}, err
		}
		// Probe one row past maxRows (not appended) so we distinguish an exact
		// 100-row result (truncated=false) from a truncated result (reason="rows").
		if len(out.Rows) >= maxRows {
			out.Reason = "rows"
			break
		}
		row := make([]any, len(cols))
		for i := range row {
			dst[i] = &row[i]
		}
		if err := rows.Scan(dst...); err != nil {
			return Response{}, err
		}
		redacted, short := 0, 0
		for i, v := range row {
			cell, mask, cut := masked(v, sensitive[i])
			if mask {
				redacted++
			}
			if cut {
				short++
			}
			row[i] = cell
		}
		n, err := wireSize(row)
		if err != nil {
			return Response{}, err
		}
		size += n + 1
		if size > rowBudget {
			out.Reason = "bytes"
			break
		}
		out.Redacted += redacted
		out.TruncatedCells += short
		out.Rows = append(out.Rows, row)
	}
	if err := errors.Join(rows.Err(), ctx.Err()); err != nil {
		return Response{}, err
	}
	if out.Reason == "" && out.TruncatedCells > 0 {
		out.Reason = "cells"
	}
	out.Truncated = out.Reason != ""
	return out, nil
}
