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
	for name, event := range map[string]string{
		"changedEvent": ChangedEvent, "checkEvent": CheckEvent, "setupEvent": SetupEvent, "measureEvent": MeasureEvent,
		"openEvent": OpenEvent,
	} {
		if want := "const " + name + " = " + strconv.Quote(event) + ";"; !strings.Contains(string(module), want) {
			t.Errorf("frontend/src/core.ts does not hold %s", want)
		}
	}
}
