package frontend

import (
	"encoding/json"
	"os"
	"regexp"
	"testing"
)

// The script side of Wails (@wailsio/runtime) and its Go side talk a private
// protocol, so the two must be the same release.
func TestTheRuntimeIsTheReleaseOfTheWailsModule(t *testing.T) {
	goMod, err := os.ReadFile("../go.mod")
	if err != nil {
		t.Fatal(err)
	}
	match := regexp.MustCompile(`(?m)^\s*github\.com/wailsapp/wails/v3 v(\S+)`).FindSubmatch(goMod)
	if match == nil {
		t.Fatal("go.mod does not require github.com/wailsapp/wails/v3")
	}
	module := string(match[1])

	manifest, err := os.ReadFile("package.json")
	if err != nil {
		t.Fatal(err)
	}
	var parsed struct {
		Dependencies map[string]string `json:"dependencies"`
	}
	if err := json.Unmarshal(manifest, &parsed); err != nil {
		t.Fatal(err)
	}

	if runtime := parsed.Dependencies["@wailsio/runtime"]; runtime != module {
		t.Fatalf("package.json pins @wailsio/runtime to %q and go.mod requires Wails %q: they must be equal", runtime, module)
	}
}
