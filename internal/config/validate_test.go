package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestValidateFile_ValidConfig(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "config.json")
	content := `{
		"agents": {
			"defaults": {
				"model_name": "deepseek/deepseek-chat",
				"max_tokens": 4096
			}
		},
		"model_list": [
			{
				"model_name": "deepseek/deepseek-chat",
				"model": "deepseek/deepseek-chat",
				"api_key": "sk-test"
			}
		]
	}`
	if err := os.WriteFile(configPath, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	result := ValidateFile(configPath)
	if !result.Valid {
		t.Errorf("expected valid, got errors: %v", result.Errors)
	}
}

func TestValidateFile_MissingModelName(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "config.json")
	content := `{
		"agents": {
			"defaults": {
				"max_tokens": 4096
			}
		},
		"model_list": []
	}`
	if err := os.WriteFile(configPath, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	result := ValidateFile(configPath)
	if result.Valid {
		t.Error("expected invalid due to missing model_name")
	}
}

func TestValidateFile_InvalidModelFormat(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "config.json")
	content := `{
		"agents": {
			"defaults": {
				"model_name": "invalid-model-no-slash"
			}
		},
		"model_list": [
			{
				"model_name": "invalid-model-no-slash",
				"model": "invalid-model-no-slash"
			}
		]
	}`
	if err := os.WriteFile(configPath, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	result := ValidateFile(configPath)
	if result.Valid {
		t.Error("expected invalid due to model format (missing vendor/)")
	}
}

func TestValidateFile_MissingFile(t *testing.T) {
	result := ValidateFile("/nonexistent/config.json")
	if result.Valid {
		t.Error("expected invalid for missing file")
	}
}

func TestValidateFile_MaxTokensZero(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "config.json")
	content := `{
		"agents": {
			"defaults": {
				"model_name": "openai/gpt-4"
			}
		},
		"model_list": [
			{
				"model_name": "openai/gpt-4",
				"model": "openai/gpt-4"
			}
		]
	}`
	if err := os.WriteFile(configPath, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	result := ValidateFile(configPath)
	if !result.Valid {
		t.Errorf("expected valid with zero max_tokens (uses default), got: %v", result.Errors)
	}
}

func TestValidateFile_MultiSlashModelName(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "config.json")
	content := `{
		"agents": {
			"defaults": {
				"model_name": "bedrock/us.anthropic.claude-3-5-sonnet-20241022-v2:0"
			}
		},
		"model_list": [
			{
				"model_name": "bedrock/us.anthropic.claude-3-5-sonnet-20241022-v2:0",
				"model": "bedrock/us.anthropic.claude-3-5-sonnet-20241022-v2:0"
			}
		]
	}`
	if err := os.WriteFile(configPath, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	result := ValidateFile(configPath)
	if !result.Valid {
		t.Errorf("multi-slash model name should be valid, got errors: %v", result.Errors)
	}
}

func TestValidateFile_ModelMismatch(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "config.json")
	content := `{
		"agents": {
			"defaults": {
				"model_name": "openai/gpt-4"
			}
		},
		"model_list": [
			{
				"model_name": "anthropic/claude-3",
				"model": "anthropic/claude-3"
			}
		]
	}`
	if err := os.WriteFile(configPath, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	result := ValidateFile(configPath)
	if result.Valid {
		t.Error("config with mismatched default model and model_list should be invalid")
	}
}

func TestValidateResult_String(t *testing.T) {
	result := ValidateResult{
		Valid:  false,
		Errors: []string{"missing model_name", "invalid model format"},
	}
	if len(result.String()) == 0 {
		t.Error("String() should return non-empty string")
	}
}
