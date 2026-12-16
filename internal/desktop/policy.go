package desktop

import (
	"net/http"
	"strings"
)

// ContentSecurityPolicy is the policy every page of the window is served with.
//
// The window sits on a core that can start agents and merge code, so it gets
// the least it needs: scripts, styles, images and fonts come from the app
// itself and from nowhere else, nothing inline runs, and the only thing a
// script can talk to is the app.
//
// Frames are forbidden outright. Wails cannot tell a frame from the page that
// holds it on every system (advisory GHSA-2p5f-2gx8-mh8m), so a frame could
// reach the calls bound to the window. With no frame there is nothing to tell
// apart.
var ContentSecurityPolicy = strings.Join([]string{
	"default-src 'none'",
	"script-src 'self'",
	"style-src 'self'",
	"img-src 'self'",
	"font-src 'self'",
	"connect-src 'self'",
	"frame-src 'none'",
	"object-src 'none'",
	"base-uri 'none'",
	"form-action 'none'",
	"frame-ancestors 'none'",
}, "; ")

// withSecurityHeaders serves every asset with the window's policy.
func withSecurityHeaders(next http.Handler) http.Handler {
	if !PolicyEnforced {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := w.Header()
		header.Set("Content-Security-Policy", ContentSecurityPolicy)
		header.Set("X-Content-Type-Options", "nosniff")
		header.Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}
