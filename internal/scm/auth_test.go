package scm

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestAuthCheckCommand(t *testing.T) {
	tests := []struct {
		provider Provider
		want     []string
	}{
		{ProviderGitHub, []string{"gh", "auth", "status"}},
		{ProviderUnknown, nil},
	}

	for _, tt := range tests {
		got := tt.provider.AuthCheckCommand()
		if len(got) != len(tt.want) {
			t.Fatalf("%q AuthCheckCommand len = %d, want %d", tt.provider, len(got), len(tt.want))
		}
		for i := range got {
			if got[i] != tt.want[i] {
				t.Fatalf("%q AuthCheckCommand[%d] = %q, want %q", tt.provider, i, got[i], tt.want[i])
			}
		}
	}
}

func TestCLIAvailable(t *testing.T) {
	binDir := t.TempDir()
	// Set PATH to JUST the temp dir so a real gh installed on the host does
	// not leak in and make the absent-CLI assertion below flaky.
	t.Setenv("PATH", binDir)

	if CLIAvailable(ProviderGitHub) {
		t.Fatal("did not expect gh to be available before it is on PATH")
	}

	name := "gh"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if err := os.WriteFile(filepath.Join(binDir, name), []byte(""), 0o755); err != nil {
		t.Fatal(err)
	}

	if !CLIAvailable(ProviderGitHub) {
		t.Fatal("expected gh to be available")
	}
	if CLIAvailable(ProviderUnknown) {
		t.Fatal("did not expect unknown provider to be available")
	}
}
