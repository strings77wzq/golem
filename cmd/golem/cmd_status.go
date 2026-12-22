package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/strings77wzq/golem/internal/tool"
)

func newStatusCommand() *cobra.Command {
	return &cobra.Command{
		Use:     "status",
		GroupID: "agent",
		Short:   "Show system status",
		Long:    "Display version, configuration, tools, and gateway health information",
		RunE: func(cmd *cobra.Command, _ []string) error {
			out := cmd.OutOrStdout()

			fmt.Fprintln(out, "Golem Status")         //nolint:errcheck
			fmt.Fprintln(out, "====================") //nolint:errcheck
			fmt.Fprintln(out)                         //nolint:errcheck

			fmt.Fprintf(out, "Version:    %s\n", version) //nolint:errcheck
			fmt.Fprintf(out, "Commit:     %s\n", commit)  //nolint:errcheck
			fmt.Fprintf(out, "Build Date: %s\n\n", date)  //nolint:errcheck

			configPath, err := getConfigPath(cmd)
			if err != nil {
				return err
			}

			fmt.Fprintf(out, "Config:     %s\n", configPath) //nolint:errcheck
			if _, err := os.Stat(configPath); err == nil {
				fmt.Fprintln(out, "            (exists)") //nolint:errcheck
				if err := showConfigModels(out, configPath); err != nil {
					fmt.Fprintf(out, "            error reading config: %v\n", err) //nolint:errcheck
				}
			} else {
				fmt.Fprintln(out, "            (not found)") //nolint:errcheck
			}

			fmt.Fprintln(out) //nolint:errcheck

			workspace, _ := os.Getwd()
			registry := buildTools(workspace)
			showStatusTools(out, registry)

			fmt.Fprintln(out) //nolint:errcheck
			checkGatewayHealth(out, "http://localhost:18790/health")

			return nil
		},
	}
}

func showStatusTools(out io.Writer, registry *tool.Registry) {
	count := registry.Count()
	if count == 0 {
		fmt.Fprintf(out, "Tools:      0 tools registered\n") //nolint:errcheck
		return
	}

	fmt.Fprintf(out, "Tools:      %d tools registered\n", count) //nolint:errcheck
	for _, t := range registry.ListTools() {
		fmt.Fprintf(out, "              - %s\n", t.Name()) //nolint:errcheck
	}
	fmt.Fprintln(out) //nolint:errcheck
}

func showConfigModels(out io.Writer, configPath string) error {
	data, err := os.ReadFile(configPath) // #nosec G304 -- CLI tool, file path from user input
	if err != nil {
		return err
	}

	var cfg struct {
		Agents struct {
			Defaults struct {
				ModelName string `json:"model_name"`
			} `json:"defaults"`
		} `json:"agents"`
		ModelList []struct {
			ModelName string `json:"model_name"`
			Model     string `json:"model"`
		} `json:"model_list"`
	}

	if err := json.Unmarshal(data, &cfg); err != nil {
		return err
	}

	if cfg.Agents.Defaults.ModelName != "" {
		fmt.Fprintf(out, "            default model: %s\n", cfg.Agents.Defaults.ModelName) //nolint:errcheck
	}

	if len(cfg.ModelList) > 0 {
		fmt.Fprintf(out, "            configured models: %d\n", len(cfg.ModelList)) //nolint:errcheck
		for _, m := range cfg.ModelList {
			fmt.Fprintf(out, "              - %s (%s)\n", m.ModelName, m.Model) //nolint:errcheck
		}
	}

	return nil
}

func checkGatewayHealth(out io.Writer, healthURL string) {
	fmt.Fprintf(out, "Gateway:    ") //nolint:errcheck
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get(healthURL) // #nosec G107 -- local health check endpoint
	if err != nil {
		fmt.Fprintln(out, "stopped (not reachable)") //nolint:errcheck
		return
	}
	defer resp.Body.Close() //nolint:errcheck

	if resp.StatusCode == http.StatusOK {
		fmt.Fprintln(out, "running (http://localhost:18790)") //nolint:errcheck
	} else {
		fmt.Fprintf(out, "unhealthy (status: %d)\n", resp.StatusCode) //nolint:errcheck
	}
}
