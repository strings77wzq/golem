package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
)

var envVarPattern = regexp.MustCompile(`\$\{([^}]+)\}`)

// Load reads a JSON config file, expanding ${ENV_VAR} patterns and validating fields.
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path) // #nosec G304 -- CLI tool, file path from user input
	if err != nil {
		return nil, fmt.Errorf("reading config file: %w", err)
	}

	expanded := expandEnvVars(string(data))

	var cfg Config
	if err := json.Unmarshal([]byte(expanded), &cfg); err != nil {
		return nil, fmt.Errorf("parsing config: %w", err)
	}

	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("validating config: %w", err)
	}

	return &cfg, nil
}

// LoadAny loads either a YAML or JSON config file depending on extension.
// If the file does not exist, it returns DefaultConfig() with no error.
// The second return value is the optional database path declared in YAML configs.
func LoadAny(path string) (*Config, string, error) {
	if IsYAMLConfig(path) {
		ycfg, err := LoadYAML(path)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return DefaultConfig(), "", nil
			}
			return nil, "", err
		}
		var dbPath string
		if ycfg.Database != nil {
			dbPath = ycfg.Database.Path
		}
		return ycfg.ToConfig(), dbPath, nil
	}

	cfg, err := Load(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return DefaultConfig(), "", nil
		}
		return nil, "", err
	}
	return cfg, "", nil
}

func expandEnvVars(s string) string {
	return envVarPattern.ReplaceAllStringFunc(s, func(match string) string {
		varName := envVarPattern.FindStringSubmatch(match)[1]
		if val, ok := os.LookupEnv(varName); ok {
			escaped, err := json.Marshal(val)
			if err != nil {
				return match
			}
			return string(escaped[1 : len(escaped)-1])
		}
		return match
	})
}

// Validate checks the config for required fields.
func (c *Config) Validate() error {
	if c.Agents.Defaults.ModelName == "" {
		return fmt.Errorf("agents.defaults.model_name is required")
	}
	if len(c.ModelList) == 0 {
		return fmt.Errorf("model_list must contain at least one entry")
	}
	for i, m := range c.ModelList {
		if m.ModelName == "" {
			return fmt.Errorf("model_list[%d].model_name is required", i)
		}
		if m.Model == "" {
			return fmt.Errorf("model_list[%d].model is required", i)
		}
	}
	return nil
}

// FindModel finds a model entry by model_name.
func (c *Config) FindModel(name string) (*ModelEntry, error) {
	for i := range c.ModelList {
		if c.ModelList[i].ModelName == name {
			return &c.ModelList[i], nil
		}
	}
	return nil, fmt.Errorf("model %q not found in model_list", name)
}

// DefaultModel returns the default model entry.
func (c *Config) DefaultModel() (*ModelEntry, error) {
	return c.FindModel(c.Agents.Defaults.ModelName)
}
