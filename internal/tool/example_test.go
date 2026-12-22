package tool_test

import (
	"fmt"

	"github.com/strings77wzq/golem/internal/tool"
)

func ExampleNewRegistry() {
	registry := tool.NewRegistry()

	t := &tool.MockTool{
		ToolName:        "echo",
		ToolDescription: "echoes input",
	}

	registry.Register(t) //nolint:errcheck

	retrieved, ok := registry.Get("echo")
	if ok {
		fmt.Println(retrieved.Name())
	}
	// Output: echo
}

func ExampleRegistry_ListDefinitions() {
	registry := tool.NewRegistry()

	tool1 := &tool.MockTool{
		ToolName:        "echo",
		ToolDescription: "echoes input",
	}
	tool2 := &tool.MockTool{
		ToolName:        "calc",
		ToolDescription: "performs calculation",
	}

	registry.Register(tool1) //nolint:errcheck
	registry.Register(tool2) //nolint:errcheck

	for _, def := range registry.ListDefinitions() {
		fmt.Println(def.Name)
	}
	// Output:
	// calc
	// echo
}
