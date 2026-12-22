package config

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

// ValidateResult holds the outcome of validating a configuration file.
type ValidateResult struct {
	Valid  bool
	Errors []string
}

func (r ValidateResult) String() string {
	if r.Valid {
		return "✓ valid"
	}
	return "✗ " + strings.Join(r.Errors, "\n  ✗ ")
}

// ValidateFile loads and validates a JSON or YAML configuration file.
func ValidateFile(configPath string) ValidateResult {
	var result ValidateResult

	if IsYAMLConfig(configPath) {
		ycfg, err := LoadYAML(configPath)
		if err != nil {
			result.Errors = append(result.Errors, fmt.Sprintf("cannot read config: %v", err))
			return result
		}
		if ycfg.Agent.Model == "" {
			result.Errors = append(result.Errors, "agent.model is required")
		} else if !strings.Contains(ycfg.Agent.Model, "/") {
			result.Errors = append(result.Errors, fmt.Sprintf(
				"model name %q should be in vendor/model format (e.g., openai/gpt-4o)", ycfg.Agent.Model))
		}
		result.Valid = len(result.Errors) == 0
		return result
	}

	data, err := os.ReadFile(configPath) // #nosec G304 -- CLI tool, file path from user input
	if err != nil {
		result.Errors = append(result.Errors, fmt.Sprintf("cannot read config: %v", err))
		return result
	}

	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		result.Errors = append(result.Errors, fmt.Sprintf("invalid JSON: %v", err))
		return result
	}

	if cfg.Agents.Defaults.ModelName == "" {
		result.Errors = append(result.Errors, "agents.defaults.model_name is required")
	}

	if cfg.Agents.Defaults.ModelName != "" && !strings.Contains(cfg.Agents.Defaults.ModelName, "/") {
		result.Errors = append(result.Errors, fmt.Sprintf(
			"model name %q should be in vendor/model format (e.g., openai/gpt-4)", cfg.Agents.Defaults.ModelName))
	}

	if len(cfg.ModelList) == 0 && cfg.Agents.Defaults.ModelName != "" {
		result.Errors = append(result.Errors, "model_list is empty but model_name is set — add at least one model entry")
	}

	if cfg.Agents.Defaults.ModelName != "" && len(cfg.ModelList) > 0 {
		found := false
		for _, m := range cfg.ModelList {
			if m.ModelName == cfg.Agents.Defaults.ModelName || m.Model == cfg.Agents.Defaults.ModelName {
				found = true
				break
			}
		}
		if !found {
			result.Errors = append(result.Errors, fmt.Sprintf(
				"default model %q not found in model_list", cfg.Agents.Defaults.ModelName))
		}
	}

	for _, m := range cfg.ModelList {
		if m.Model == "" {
			result.Errors = append(result.Errors, fmt.Sprintf("model_list entry %q has empty model field", m.ModelName))
		}
	}

	result.Valid = len(result.Errors) == 0
	return result
}
