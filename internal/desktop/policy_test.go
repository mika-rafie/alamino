package desktop

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func directives(policy string) map[string][]string {
	parsed := map[string][]string{}
	for _, directive := range strings.Split(policy, ";") {
		fields := strings.Fields(directive)
		if len(fields) == 0 {
			continue
		}
		parsed[fields[0]] = fields[1:]
	}
	return parsed
}

func TestThePolicyAllowsOnlyTheAppItself(t *testing.T) {
	got := directives(ContentSecurityPolicy)

	want := map[string][]string{
		"default-src":     {"'none'"},
		"script-src":      {"'self'"},
		"style-src":       {"'self'"},
		"img-src":         {"'self'"},
		"font-src":        {"'self'"},
		"connect-src":     {"'self'"},
		"frame-src":       {"'none'"},
		"object-src":      {"'none'"},
		"base-uri":        {"'none'"},
		"form-action":     {"'none'"},
		"frame-ancestors": {"'none'"},
	}
	for name, sources := range want {
		if !slices.Equal(got[name], sources) {
			t.Errorf("%s is %v, want %v", name, got[name], sources)
		}
	}
	for name := range got {
		if _, known := want[name]; !known {
			t.Errorf("the policy has the directive %s, which this test does not know", name)
		}
	}
}

func TestThePolicyHasNoWayAroundIt(t *testing.T) {
	for _, loophole := range []string{"unsafe-inline", "unsafe-eval", "unsafe-hashes", "wasm-unsafe-eval", "*", "http:", "https:", "data:", "blob:", "ws:", "wss:"} {
		for name, sources := range directives(ContentSecurityPolicy) {
			for _, source := range sources {
				if strings.Trim(source, "'") == loophole {
					t.Errorf("%s allows %s", name, source)
				}
			}
		}
	}
}

func TestEveryAssetIsServedWithThePolicy(t *testing.T) {
	assets := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/missing.js" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte("ok"))
	})
	handler := withSecurityHeaders(assets)

	for _, path := range []string{"/", "/index.html", "/assets/app.js", "/missing.js"} {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))

		header := recorder.Result().Header
		if got := header.Get("Content-Security-Policy"); got != ContentSecurityPolicy {
			t.Errorf("%s is served with the policy %q, want %q", path, got, ContentSecurityPolicy)
		}
		if got := header.Get("X-Content-Type-Options"); got != "nosniff" {
			t.Errorf("%s is served with X-Content-Type-Options %q, want nosniff", path, got)
		}
	}
}

func TestNewNeedsTheBuiltFrontend(t *testing.T) {
	if _, err := New(Options{}); err == nil {
		t.Fatal("New built a window with no frontend")
	}
}
