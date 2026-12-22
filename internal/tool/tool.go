// Package tool defines the [Tool] interface and [Registry] shared by all agent tools.
// Tools are pure functions that return dual-channel output (ForLLM and ForUser).
// The registry returns tools in alphabetical order to maximize LLM KV-cache reuse.
package tool

import "context"

// Tool defines the interface every agent tool must implement.
type Tool interface {
	Name() string
	Description() string
	Parameters() []ToolParameter
	Execute(ctx context.Context, args map[string]interface{}) (*ToolResult, error)
}

// ToolParameter describes a single parameter for a tool.
type ToolParameter struct {
	Name        string `json:"name"`
	Type        string `json:"type"`
	Description string `json:"description"`
	Required    bool   `json:"required"`
}

// ToolResult contains the dual-channel output from tool execution.
type ToolResult struct {
	ForLLM  string // always sent to LLM
	ForUser string // displayed to user immediately (can be empty)
	IsError bool   // indicates tool execution failed
	Silent  bool   // if true, don't display ForUser even if non-empty
}

// ToolDefinition is the JSON-serializable schema for a tool.
type ToolDefinition struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Parameters  []ToolParameter `json:"parameters"`
}

// ToDefinition converts a Tool to its JSON-serializable definition.
func ToDefinition(t Tool) ToolDefinition {
	return ToolDefinition{
		Name:        t.Name(),
		Description: t.Description(),
		Parameters:  t.Parameters(),
	}
}
