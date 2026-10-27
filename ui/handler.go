// Package ui serves the AgentRally console. All instance management goes through /v1.
package ui

import (
	"bytes"
	"embed"
	"io/fs"
	"net/http"
	"regexp"
	"time"
)

//go:embed static
var assets embed.FS

// Keep page fallback separate from APIs and missing static assets. Matching
// paths have explicit counterparts in static/router.js.
var pagePath = regexp.MustCompile(`^/sdk-access/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}/?$|^/(overview|clusters|agent-groups|instances|definitions|tool-gateways|sdk-access|authentication|settings|login|register|users|password)/?$|^/clusters/[a-z0-9]([-a-z0-9]*[a-z0-9])?(/(capabilities|events|agent-groups|definitions|instances))?/?$|^/clusters/[a-z0-9]([-a-z0-9]*[a-z0-9])?/agent-groups/[a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*(/(definitions|instances|secrets|pvcs|members|tool-gateway))?/?$|^/clusters/[a-z0-9]([-a-z0-9]*[a-z0-9])?/agent-groups/[a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*/(definitions|instances)/[a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*/?$`)

func Handler() http.Handler {
	root, err := fs.Sub(assets, "static")
	if err != nil {
		panic(err)
	}
	files := http.FileServer(http.FS(root))
	index, err := fs.ReadFile(root, "index.html")
	if err != nil {
		panic(err)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src 'self' data:; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if r.URL.Path == "/" || pagePath.MatchString(r.URL.Path) {
			http.ServeContent(w, r, "index.html", time.Time{}, bytes.NewReader(index))
			return
		}
		files.ServeHTTP(w, r)
	})
}
