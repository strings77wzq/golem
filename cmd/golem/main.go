// Package main is the thin CLI entrypoint and composition root for Golem.
package main

import (
	"errors"
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

var (
	version = "0.12.0"
	commit  = "unknown"
	date    = "unknown"
)

// NewRootCommand constructs the Golem root CLI with separated command groups.
func NewRootCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "golem",
		Short:   "Golem — Go-native database AI agent & flight recorder",
		Long:    "A single static Go binary pairing a deterministic read-only SQLite MCP flight recorder with an interactive AI agent runtime.",
		Example: "  golem mcp --db .golem-demo.db\n  golem query --db .golem-demo.db --sql \"SELECT COUNT(*) FROM users\"\n  golem agent -m \"Hello\"\n  golem gateway",
	}

	cmd.PersistentFlags().StringP("config", "c", "", "config file path (default: ~/.golem/config.json)")

	cmd.AddGroup(
		&cobra.Group{ID: "flight", Title: "Flight Recorder (Deterministic SQLite MCP):"},
		&cobra.Group{ID: "agent", Title: "AI Agent Runtime:"},
	)

	cmd.AddCommand(
		// Flight recorder commands
		newMCPCmd(),
		newQueryCmd(),
		newCheckCmd(),
		newReplayCmd(),
		newDemoCommand(),

		// AI agent runtime commands
		newAgentCommand(),
		newGatewayCommand(),
		newInitCommand(),
		newConfigCommand(),
		newSessionCommand(),
		newStatusCommand(),
		newDebugCommand(nil),
		newVersionCommand(),
	)

	return cmd
}

func newVersionCommand() *cobra.Command {
	return &cobra.Command{
		Use:     "version",
		GroupID: "agent",
		Short:   "Print version information",
		RunE: func(_ *cobra.Command, _ []string) error {
			fmt.Printf("golem version %s\n", version)
			fmt.Printf("commit: %s\n", commit)
			fmt.Printf("date: %s\n", date)
			return nil
		},
	}
}

func main() {
	cmd := NewRootCommand()
	if err := cmd.Execute(); err != nil {
		if errors.Is(err, errDenied) {
			os.Exit(2)
		}
		os.Exit(1)
	}
}
