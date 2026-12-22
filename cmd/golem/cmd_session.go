package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/strings77wzq/golem/internal/store"
)

func newSessionCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "session",
		GroupID: "agent",
		Short:   "Manage conversation sessions",
	}

	cmd.AddCommand(
		newSessionListCommand(),
		newSessionShowCommand(),
		newSessionDeleteCommand(),
		newSessionExportCommand(),
		newSessionImportCommand(),
	)

	return cmd
}

func newSessionListCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List all saved sessions",
		RunE: func(cmd *cobra.Command, _ []string) error {
			st, err := openSessionStore(cmd)
			if err != nil {
				return err
			}
			defer st.Close() //nolint:errcheck

			sessions := st.List()
			if len(sessions) == 0 {
				fmt.Println("No sessions found.")
				return nil
			}

			fmt.Printf("%-36s  %-8s  %-20s\n", "SESSION ID", "MESSAGES", "UPDATED")
			for _, s := range sessions {
				fmt.Printf("%-36s  %-8d  %s\n",
					s.ID, s.MessageCount(), s.UpdatedAt.Format("2006-01-02 15:04:05"))
			}
			return nil
		},
	}
}

func newSessionShowCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "show <session-id>",
		Short: "Show messages in a session",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			st, err := openSessionStore(cmd)
			if err != nil {
				return err
			}
			defer st.Close() //nolint:errcheck

			sess, ok := st.Get(args[0])
			if !ok {
				return fmt.Errorf("session %q not found", args[0])
			}

			msgs := sess.GetMessages()
			fmt.Printf("Session: %s (%d messages)\n\n", sess.ID, len(msgs))
			for i, msg := range msgs {
				fmt.Printf("[%d] %s:\n%s\n\n", i+1, msg.Role, msg.Content)
			}
			return nil
		},
	}
}

func newSessionDeleteCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "delete <session-id>",
		Short: "Delete a session",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			st, err := openSessionStore(cmd)
			if err != nil {
				return err
			}
			defer st.Close() //nolint:errcheck

			if err := st.Delete(args[0]); err != nil {
				return fmt.Errorf("deleting session: %w", err)
			}
			fmt.Printf("Deleted session %s\n", args[0])
			return nil
		},
	}
}

func openSessionStore(cmd *cobra.Command) (*store.SQLiteStore, error) {
	configPath, err := getConfigPath(cmd)
	if err != nil {
		return nil, err
	}
	if err := ensureConfigDir(configPath); err != nil {
		return nil, err
	}
	dbPath := filepath.Join(filepath.Dir(configPath), "sessions.db")
	return store.NewSQLiteStore(dbPath)
}

func newSessionExportCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "export <session-id>",
		Short: "Export a session to JSON file",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			st, err := openSessionStore(cmd)
			if err != nil {
				return err
			}
			defer st.Close() //nolint:errcheck

			sess, ok := st.Get(args[0])
			if !ok {
				return fmt.Errorf("session %q not found", args[0])
			}

			jsonData, err := sess.ExportToJSON()
			if err != nil {
				return fmt.Errorf("exporting session: %w", err)
			}

			outputFile := args[0] + ".json"
			if err := os.WriteFile(outputFile, jsonData, 0o600); err != nil {
				return fmt.Errorf("writing export file: %w", err)
			}

			fmt.Printf("Session exported to %s\n", outputFile)
			return nil
		},
	}
}

func newSessionImportCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "import <file>",
		Short: "Import a session from JSON file",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			st, err := openSessionStore(cmd)
			if err != nil {
				return err
			}
			defer st.Close() //nolint:errcheck

			jsonData, err := os.ReadFile(args[0]) // #nosec G304 -- CLI tool, file path from user input
			if err != nil {
				return fmt.Errorf("reading import file: %w", err)
			}

			sess, err := store.ImportFromJSON(jsonData)
			if err != nil {
				return fmt.Errorf("importing session: %w", err)
			}

			if err := st.Save(sess); err != nil {
				return fmt.Errorf("saving imported session: %w", err)
			}

			fmt.Printf("Session imported: %s\n", sess.ID)
			return nil
		},
	}
}
