package config

import (
	"fmt"
	"os"
	"strings"

	"gopkg.in/yaml.v3"
)

// YAMLConfig represents a declarative YAML agent configuration.
type YAMLConfig struct {
	Version  int        `yaml:"version"`
	Agent    AgentSpec  `yaml:"agent"`
	Tools    []ToolSpec `yaml:"tools,omitempty"`
	Database *DBSpec    `yaml:"database,omitempty"`
}

// AgentSpec defines agent behavior in YAML configs.
type AgentSpec struct {
	Model             string            `yaml:"model"`
	FallbackModels    []string          `yaml:"fallback_models,omitempty"`
	SystemPrompt      string            `yaml:"system_prompt"`
	MaxTokens         int               `yaml:"max_tokens,omitempty"`
	MaxToolIterations int               `yaml:"max_tool_iterations,omitempty"`
	Commands          map[string]string `yaml:"commands,omitempty"`
}

// ToolSpec enables or configures a tool in YAML configs.
type ToolSpec struct {
	Name    string   `yaml:"name,omitempty"`
	Enabled bool     `yaml:"enabled,omitempty"`
	Type    string   `yaml:"type,omitempty"`
	Path    string   `yaml:"path,omitempty"`
	Command string   `yaml:"command,omitempty"`
	Args    []string `yaml:"args,omitempty"`
}

// IsTypeBased reports whether this tool spec uses v2 type-based configuration.
func (t *ToolSpec) IsTypeBased() bool {
	return t.Type != ""
}

// DBSpec defines the database path in YAML configs.
type DBSpec struct {
	Path string `yaml:"path"`
}

// LoadYAML parses a YAML agent configuration file.
func LoadYAML(path string) (*YAMLConfig, error) {
	data, err := os.ReadFile(path) // #nosec G304 -- CLI tool, file path from user input
	if err != nil {
		return nil, fmt.Errorf("reading YAML config: %w", err)
	}

	var cfg YAMLConfig
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parsing YAML config: %w", err)
	}

	return &cfg, nil
}

// IsYAMLConfig reports whether path has a .yaml or .yml extension.
func IsYAMLConfig(path string) bool {
	return strings.HasSuffix(path, ".yaml") || strings.HasSuffix(path, ".yml")
}

// ToConfig converts YAMLConfig into the runtime Config format.
func (c *YAMLConfig) ToConfig() *Config {
	maxTokens := c.Agent.MaxTokens
	if maxTokens == 0 {
		maxTokens = 8192
	}

	cfg := &Config{
		Agents: AgentConfig{
			Defaults: AgentDefaults{
				ModelName:      c.Agent.Model,
				MaxTokens:      maxTokens,
				SystemPrompt:   c.Agent.SystemPrompt,
				FallbackModels: c.Agent.FallbackModels,
			},
		},
	}

	if c.Agent.Model != "" {
		parts := strings.SplitN(c.Agent.Model, "/", 2)
		vendor := ""
		modelID := c.Agent.Model
		if len(parts) == 2 {
			vendor = parts[0]
			modelID = parts[1]
		}
		cfg.ModelList = []ModelEntry{
			{
				ModelName: modelID,
				Model:     c.Agent.Model,
				APIKey:    resolveAPIKey(vendor),
			},
		}
	}

	return cfg
}

func resolveAPIKey(vendor string) string {
	if vendor != "" {
		if key := os.Getenv(strings.ToUpper(vendor) + "_API_KEY"); key != "" {
			return key
		}
	}
	return os.Getenv("GOLEM_API_KEY")
}
