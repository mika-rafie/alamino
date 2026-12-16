package main

import (
	"os/exec"
	"strings"
	"testing"
)

// The CLI is built without cgo and runs where there is no display, so it must
// never pull in the window. This holds as long as nothing it imports reaches
// Wails or the built frontend.
func TestTheCLIDoesNotDependOnTheWindow(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", ".").CombinedOutput()
	if err != nil {
		t.Fatalf("go list -deps: %v\n%s", err, out)
	}

	for _, dependency := range strings.Fields(string(out)) {
		for _, windowOnly := range []string{
			"github.com/wailsapp/",
			"github.com/mika-rafie/alamino/internal/desktop",
			"github.com/mika-rafie/alamino/internal/bridge",
			"github.com/mika-rafie/alamino/frontend",
		} {
			if strings.HasPrefix(dependency, windowOnly) {
				t.Errorf("the CLI depends on %s", dependency)
			}
		}
	}
}
