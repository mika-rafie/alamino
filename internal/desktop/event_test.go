package desktop

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// The page listens for the event by its name, written in frontend/src/core.ts.
// When the two names differ, the window never hears of a change.
func TestThePageListensForTheEventTheAppSends(t *testing.T) {
	module, err := os.ReadFile(filepath.Join("..", "..", "frontend", "src", "core.ts"))
	if err != nil {
		t.Fatal(err)
	}
	if want := "const changedEvent = " + strconv.Quote(ChangedEvent) + ";"; !strings.Contains(string(module), want) {
		t.Fatalf("frontend/src/core.ts does not hold %s", want)
	}
}
