//go:build production

package frontend

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"io/fs"
	"strings"
	"testing"
)

// The window's policy refuses inline scripts and styles and every other
// origin. A page that needs one of them would be broken in the window, so the
// built page is read here, where the failure names the tag.
func TestTheBuiltPageNeedsNothingThePolicyRefuses(t *testing.T) {
	assets, err := Assets()
	if err != nil {
		t.Fatal(err)
	}
	index, err := fs.ReadFile(assets, "index.html")
	if err != nil {
		t.Fatal(err)
	}

	decoder := xml.NewDecoder(bytes.NewReader(index))
	decoder.Strict = false
	decoder.AutoClose = xml.HTMLAutoClose
	decoder.Entity = xml.HTMLEntity

	scripts := 0
	for {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("read index.html: %v", err)
		}
		element, isStart := token.(xml.StartElement)
		if !isStart {
			continue
		}
		tag := strings.ToLower(element.Name.Local)
		attributes := map[string]string{}
		for _, attribute := range element.Attr {
			name := strings.ToLower(attribute.Name.Local)
			attributes[name] = attribute.Value
			if name == "style" {
				t.Errorf("<%s> has a style attribute", tag)
			}
			if strings.HasPrefix(name, "on") {
				t.Errorf("<%s> has the inline handler %s", tag, name)
			}
		}

		switch tag {
		case "style":
			t.Error("the page has a <style> element")
		case "iframe", "frame", "object", "embed", "base":
			t.Errorf("the page has a <%s> element", tag)
		case "script":
			scripts++
			source, external := attributes["src"]
			if !external {
				t.Error("the page has an inline <script>")
				continue
			}
			assertServedByTheApp(t, assets, "script", source)
		case "link":
			assertServedByTheApp(t, assets, "link", attributes["href"])
		case "img":
			assertServedByTheApp(t, assets, "img", attributes["src"])
		case "meta":
			if strings.EqualFold(attributes["http-equiv"], "refresh") {
				t.Error("the page has a <meta http-equiv=refresh>, which would move the window")
			}
		}
	}
	if scripts == 0 {
		t.Error("the page loads no script, so the build is not the interface")
	}
}

func assertServedByTheApp(t *testing.T, assets fs.FS, tag, address string) {
	t.Helper()
	if !strings.HasPrefix(address, "/") || strings.HasPrefix(address, "//") {
		t.Errorf("<%s> points at %q, which is not a path inside the app", tag, address)
		return
	}
	if _, err := fs.Stat(assets, strings.TrimPrefix(address, "/")); err != nil {
		t.Errorf("<%s> points at %q, which the build does not hold: %v", tag, address, err)
	}
}
