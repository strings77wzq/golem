// Package mcp exposes Golem's read-only Flight Recorder SQLite endpoint over MCP stdio.
package mcp

import (
	"context"
	"encoding/json"
	"fmt"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/strings77wzq/golem/internal/flight"
)

// Server-side argument size cap so a remote MCP client cannot OOM the process.
const maxCallArgumentsBytes = 1 << 20 // 1 MiB

// Server wraps an MCP SDK server configured with Flight Recorder's closed tool set.
type Server struct {
	sdk *sdk.Server
}

// NewFlightServer builds a closed read-only SQLite MCP server from flight.Tools.
// TextContent contains one complete JSON flight.Response, including on denials/errors.
func NewFlightServer(engine *flight.Engine, version string) *Server {
	server := sdk.NewServer(&sdk.Implementation{Name: "golem-flight", Version: version}, nil)
	for _, spec := range flight.Tools {
		tool := spec
		schema := map[string]any{
			"type":                 "object",
			"properties":           map[string]any{},
			"required":             []string{},
			"additionalProperties": false,
		}
		if tool.RequiresSQL {
			schema["properties"] = map[string]any{
				"sql": map[string]any{"type": "string", "description": "One SQLite SELECT statement."},
			}
			schema["required"] = []string{"sql"}
		}
		server.AddTool(&sdk.Tool{
			Name:        tool.Name,
			Description: tool.Description,
			InputSchema: schema,
			Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true},
		}, func(ctx context.Context, req *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
			var raw json.RawMessage
			if req.Params != nil {
				raw = req.Params.Arguments
			}
			name, query := flightArgs(tool, raw)
			r := engine.Call(ctx, name, query)
			data, err := json.Marshal(r)
			if err != nil {
				return nil, fmt.Errorf("marshal flight response: %w", err)
			}
			return &sdk.CallToolResult{
				IsError: r.Status != flight.StatusOK,
				Content: []sdk.Content{&sdk.TextContent{Text: string(data)}},
			}, nil
		})
	}
	return &Server{sdk: server}
}

// Run serves on stdio until ctx is cancelled or stdin closes.
func (s *Server) Run(ctx context.Context) error {
	return s.sdk.Run(ctx, &sdk.StdioTransport{})
}

// Connect binds the server to an explicit transport (used with in-memory transports in tests).
func (s *Server) Connect(ctx context.Context, transport sdk.Transport) (*sdk.ServerSession, error) {
	return s.sdk.Connect(ctx, transport, nil)
}

func flightArgs(spec flight.ToolSpec, raw json.RawMessage) (string, string) {
	if !spec.RequiresSQL && (len(raw) == 0 || string(raw) == "null") {
		return spec.Name, ""
	}
	var args map[string]*string
	if len(raw) > maxCallArgumentsBytes || json.Unmarshal(raw, &args) != nil || args == nil {
		return "invalid", ""
	}
	if !spec.RequiresSQL && len(args) == 0 {
		return spec.Name, ""
	}
	if spec.RequiresSQL && len(args) == 1 && args["sql"] != nil {
		return spec.Name, *args["sql"]
	}
	return "invalid", ""
}
