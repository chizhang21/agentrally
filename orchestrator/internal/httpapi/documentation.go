package httpapi

import (
	"bytes"
	"embed"
	"net/http"
	"strings"
	"time"

	"agentrally/api"
	"github.com/gin-gonic/gin"
)

//go:embed documentation/index.html documentation/initialize.js documentation/swagger-ui-bundle.js documentation/swagger-ui.css documentation/LICENSE
var documentationFiles embed.FS

func registerDocumentation(router *gin.Engine) {
	get(router, "/openapi.json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeContent(w, r, "openapi.json", time.Time{}, bytes.NewReader(api.OpenAPIDocument()))
	})
	get(router, "/docs", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/docs/", http.StatusTemporaryRedirect)
	})
	get(router, "/docs/", func(w http.ResponseWriter, r *http.Request) {
		serveDocumentation(w, r, "index.html")
	})
	get(router, "/docs/:asset", func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("asset")
		switch name {
		case "initialize.js", "swagger-ui-bundle.js", "swagger-ui.css", "LICENSE":
			serveDocumentation(w, r, name)
		default:
			http.NotFound(w, r)
		}
	})
}

func serveDocumentation(w http.ResponseWriter, r *http.Request, name string) {
	data, err := documentationFiles.ReadFile("documentation/" + name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'")
	switch {
	case strings.HasSuffix(name, ".js"):
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	case strings.HasSuffix(name, ".css"):
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
	case strings.HasSuffix(name, ".html"):
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
	default:
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	}
	http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(data))
}
