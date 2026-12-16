package desktop

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestParseColour(t *testing.T) {
	red, green, blue, err := parseColour("#fa8018")
	if err != nil {
		t.Fatal(err)
	}
	if red != 0xfa || green != 0x80 || blue != 0x18 {
		t.Fatalf("parseColour(#fa8018) = %x %x %x, want fa 80 18", red, green, blue)
	}

	for _, wrong := range []string{"", "fafaf9", "#fff", "#fafaf", "#fafaf9a", "#gggggg", "#-afaf9"} {
		if _, _, _, err := parseColour(wrong); err == nil {
			t.Errorf("parseColour(%q) was accepted", wrong)
		}
	}
}

// The window is filled with a colour before the stylesheet loads. When that
// colour and the stylesheet's background differ, the window flashes on opening.
func TestTheWindowOpensInTheColourOfThePage(t *testing.T) {
	tokens, err := os.ReadFile(filepath.Join("..", "..", "frontend", "src", "styles", "tokens.css"))
	if err != nil {
		t.Fatal(err)
	}
	light, dark, found := strings.Cut(string(tokens), "@media (prefers-color-scheme: dark)")
	if !found {
		t.Fatal("tokens.css has no dark block")
	}

	background := regexp.MustCompile(`--color-background:\s*(#[0-9a-fA-F]{6});`)
	for _, theme := range []struct {
		name, css, window string
	}{
		{"light", light, lightBackground},
		{"dark", dark, darkBackground},
	} {
		match := background.FindStringSubmatch(theme.css)
		if match == nil {
			t.Fatalf("tokens.css has no --color-background for the %s theme", theme.name)
		}
		if !strings.EqualFold(match[1], theme.window) {
			t.Errorf("the %s window opens in %s and the page is %s", theme.name, theme.window, match[1])
		}
		if _, _, _, err := parseColour(theme.window); err != nil {
			t.Error(err)
		}
	}
}
