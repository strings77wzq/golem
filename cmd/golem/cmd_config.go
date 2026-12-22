package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/strings77wzq/golem/internal/config"
	logger "github.com/strings77wzq/golem/internal/log"
)

func newConfigCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "config",
		GroupID: "agent",
		Short:   "Manage configuration",
		Long:    "Manage Golem configuration file",
	}

	cmd.AddCommand(
		newConfigSetCommand(),
		newConfigGetCommand(),
		newConfigListCommand(),
		newConfigValidateCommand(),
		newConfigModelCommand(),
	)

	return cmd
}

func newConfigModelCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "model",
		Short: "Configure LLM provider interactively",
		Long:  "Set up your LLM provider: base URL, model name, and API key",
		RunE: func(cmd *cobra.Command, _ []string) error {
			configPath, err := getConfigPath(cmd)
			if err != nil {
				return err
			}
			return runConfigModelWizard(configPath)
		},
	}
}

func newConfigValidateCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "validate",
		Short: "Validate configuration file",
		Long:  "Load and validate the golem configuration, checking required fields and model formats",
		RunE: func(cmd *cobra.Command, _ []string) error {
			configPath, err := getConfigPath(cmd)
			if err != nil {
				return err
			}

			result := config.ValidateFile(configPath)
			out := cmd.OutOrStdout()

			if result.Valid {
				fmt.Fprintln(out, "✓ Configuration is valid")  //nolint:errcheck
				fmt.Fprintf(out, "  Config: %s\n", configPath) //nolint:errcheck
				return nil
			}
			fmt.Fprintf(out, "✗ Configuration has %d error(s):\n", len(result.Errors)) //nolint:errcheck
			for _, e := range result.Errors {
				fmt.Fprintf(out, "  ✗ %s\n", e) //nolint:errcheck
			}
			return fmt.Errorf("config validation failed")
		},
	}
}

func newConfigSetCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "set <key> <value>",
		Short: "Set a configuration value",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			key, value := args[0], args[1]

			configPath, err := getConfigPath(cmd)
			if err != nil {
				return err
			}
			if err := ensureConfigDir(configPath); err != nil {
				return err
			}

			cfg := make(map[string]interface{})
			if data, err := os.ReadFile(configPath); err == nil { // #nosec G304 -- CLI tool, file path from user input
				if err := json.Unmarshal(data, &cfg); err != nil {
					return fmt.Errorf("parsing existing config: %w", err)
				}
			}

			cfg[key] = value
			data, err := json.MarshalIndent(cfg, "", "  ")
			if err != nil {
				return fmt.Errorf("marshaling config: %w", err)
			}
			if err := os.WriteFile(configPath, data, 0o600); err != nil {
				return fmt.Errorf("writing config: %w", err)
			}

			fmt.Printf("Set %s = %s\n", key, value)
			return nil
		},
	}
}

func newConfigGetCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "get <key>",
		Short: "Get a configuration value",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			key := args[0]

			configPath, err := getConfigPath(cmd)
			if err != nil {
				return err
			}

			data, err := os.ReadFile(configPath) // #nosec G304 -- CLI tool, file path from user input
			if err != nil {
				if os.IsNotExist(err) {
					return fmt.Errorf("config file does not exist: %s", configPath)
				}
				return fmt.Errorf("reading config: %w", err)
			}

			cfg := make(map[string]interface{})
			if err := json.Unmarshal(data, &cfg); err != nil {
				return fmt.Errorf("parsing config: %w", err)
			}

			value, ok := cfg[key]
			if !ok {
				return fmt.Errorf("key %q not found in config", key)
			}

			fmt.Println(value)
			return nil
		},
	}
}

func newConfigListCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List all configuration values",
		RunE: func(cmd *cobra.Command, _ []string) error {
			configPath, err := getConfigPath(cmd)
			if err != nil {
				return err
			}

			data, err := os.ReadFile(configPath) // #nosec G304 -- CLI tool, file path from user input
			if err != nil {
				if os.IsNotExist(err) {
					fmt.Println("{}")
					return nil
				}
				return fmt.Errorf("reading config: %w", err)
			}

			var cfg interface{}
			if err := json.Unmarshal(data, &cfg); err != nil {
				return fmt.Errorf("parsing config: %w", err)
			}

			formatted, err := json.MarshalIndent(cfg, "", "  ")
			if err != nil {
				return fmt.Errorf("formatting config: %w", err)
			}

			fmt.Println(string(formatted))
			return nil
		},
	}
}

func getConfigPath(cmd *cobra.Command) (string, error) {
	configPath, _ := cmd.Root().PersistentFlags().GetString("config")
	if configPath == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("getting home directory: %w", err)
		}
		configPath = filepath.Join(home, ".golem", "config.json")
	}
	return configPath, nil
}

func ensureConfigDir(configPath string) error {
	dir := filepath.Dir(configPath)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("creating config directory: %w", err)
	}
	return nil
}

func runConfigModelWizard(configPath string) error {
	log := logger.New(logger.DefaultOptions())
	r := bufio.NewReader(os.Stdin)

	fmt.Println("=== Configure LLM ===")
	fmt.Println()

	fmt.Print("Base URL: ")
	baseURL, err := r.ReadString('\n')
	if err != nil {
		return fmt.Errorf("reading base URL: %w", err)
	}
	baseURL = strings.TrimSpace(baseURL)
	if baseURL == "" {
		return fmt.Errorf("base URL cannot be empty")
	}

	fmt.Print("Model: ")
	model, err := r.ReadString('\n')
	if err != nil {
		return fmt.Errorf("reading model name: %w", err)
	}
	model = strings.TrimSpace(model)
	if model == "" {
		return fmt.Errorf("model name cannot be empty")
	}

	fmt.Print("API key: ")
	apiKey, err := r.ReadString('\n')
	if err != nil {
		return fmt.Errorf("reading API key: %w", err)
	}
	apiKey = strings.TrimSpace(apiKey)
	if apiKey == "" {
		return fmt.Errorf("API key cannot be empty")
	}

	cfg, _, loadErr := config.LoadAny(configPath)
	if loadErr != nil || cfg == nil {
		cfg = config.DefaultConfig()
	}

	cfg.Agents.Defaults.ModelName = model
	cfg.ModelList = []config.ModelEntry{{
		ModelName: model,
		Model:     model,
		APIKey:    apiKey,
		APIBase:   baseURL,
	}}

	if err := ensureConfigDir(configPath); err != nil {
		return err
	}

	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("serializing config: %w", err)
	}
	if err := os.WriteFile(configPath, data, 0o600); err != nil {
		return fmt.Errorf("writing config: %w", err)
	}

	fmt.Println()
	log.Info("config saved", "path", configPath, "base_url", baseURL, "model", model)
	fmt.Println()
	fmt.Println(`Try it: golem agent -m "Hello"`)

	return nil
}
