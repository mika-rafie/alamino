package desktop

import (
	"errors"
	"strings"
	"testing"
)

func TestSandboxProblem(t *testing.T) {
	refused := func() (string, error) {
		return "bwrap: setting up uid map: Permission denied", errors.New("exit status 1")
	}
	works := func() (string, error) { return "", nil }
	silent := func() (string, error) { return "", errors.New("exit status 1") }
	noBwrap := func() (string, error) { return "", errNoProbe }
	neverTried := func() (string, error) {
		t.Error("the sandbox was tried on a system that restricts nothing")
		return "", errors.New("exit status 1")
	}

	tests := []struct {
		name       string
		restricted bool
		tryBwrap   func() (string, error)
		want       string // part of the problem, or empty for none
	}{
		{"a system that restricts nothing is not tried", false, neverTried, ""},
		{"a restricted system where the sandbox starts", true, works, ""},
		{"a restricted system where the sandbox is refused", true, refused, "setting up uid map: Permission denied"},
		{"a refusal that prints nothing still has a reason", true, silent, "exit status 1"},
		{"a restricted system with no bwrap to try", true, noBwrap, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := sandboxProblem(tt.restricted, tt.tryBwrap)

			if tt.want == "" {
				if err != nil {
					t.Fatalf("sandboxProblem() = %v, want no problem", err)
				}
				return
			}
			if err == nil {
				t.Fatal("sandboxProblem() found no problem")
			}
			for _, want := range []string{tt.want, "AppArmor profile", "README", "CONTRIBUTING.md"} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("the problem does not say %q:\n%v", want, err)
				}
			}
		})
	}
}
