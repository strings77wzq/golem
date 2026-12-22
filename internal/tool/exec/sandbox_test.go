package exec

import "testing"

func TestSandboxValidatePath(t *testing.T) {
	sandbox := NewSandbox(SandboxConfig{
		AllowedPaths: []string{"/home/user/workspace"},
		DeniedPaths:  []string{"/home/user/workspace/secrets"},
	})

	if err := sandbox.ValidatePath("/home/user/workspace/project/file.txt"); err != nil {
		t.Errorf("expected nil error for allowed path, got %v", err)
	}
}

func TestSandboxDeniedPath(t *testing.T) {
	sandbox := NewSandbox(SandboxConfig{
		AllowedPaths: []string{"/home/user/workspace"},
		DeniedPaths:  []string{"/home/user/workspace/secrets"},
	})

	if err := sandbox.ValidatePath("/home/user/workspace/secrets/key.txt"); err == nil {
		t.Error("expected error for denied path, got nil")
	}
}

func TestSandboxValidateCommand(t *testing.T) {
	sandbox := NewSandbox(SandboxConfig{
		DeniedCommands: []string{"rm", "shutdown"},
	})

	if err := sandbox.ValidateCommand("ls -la"); err != nil {
		t.Errorf("expected nil error for allowed command, got %v", err)
	}
}

func TestSandboxDeniedCommand(t *testing.T) {
	sandbox := NewSandbox(SandboxConfig{
		DeniedCommands: []string{"rm", "shutdown"},
	})

	if err := sandbox.ValidateCommand("rm -rf /"); err == nil {
		t.Error("expected error for denied command, got nil")
	}
	if err := sandbox.ValidateCommand("RM -rf /"); err == nil {
		t.Error("expected error for denied command (case insensitive), got nil")
	}
}

func TestSandboxPathTraversal(t *testing.T) {
	sandbox := NewSandbox(SandboxConfig{
		AllowedPaths: []string{"/home/user/workspace"},
	})

	if err := sandbox.ValidatePath("/home/user/workspace/../etc/passwd"); err == nil {
		t.Error("expected error for path traversal escape, got nil")
	}
}
