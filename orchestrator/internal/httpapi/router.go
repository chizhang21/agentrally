package httpapi

import (
	"context"
	"net/http"
	"net/url"
	"path"
	"sort"
	"strings"

	"github.com/gin-gonic/gin"
)

func newRouter() *gin.Engine {
	router := gin.New()
	// Keep redirects explicit, and decode path parameters once without treating + as a space.
	router.RedirectTrailingSlash = false
	router.UseEscapedPath = true
	router.UnescapePathValues = false
	router.HandleMethodNotAllowed = true
	router.NoRoute(httpHandler(http.NotFound))
	router.NoMethod(methodNotAllowed)
	return router
}

// Adapt only at the HTTP boundary; business handlers do not depend on Gin contexts.
func httpHandler(handler http.HandlerFunc) gin.HandlerFunc {
	return func(c *gin.Context) {
		// In-process requests also need cancellation; otherwise ReverseProxy falls
		// back to Gin's legacy CloseNotify, which requires a real server writer.
		if c.Request.Context().Done() == nil {
			ctx, cancel := context.WithCancel(c.Request.Context())
			defer cancel()
			c.Request = c.Request.WithContext(ctx)
		}
		for _, parameter := range c.Params {
			value := parameter.Value
			if strings.HasSuffix(c.FullPath(), "/*"+parameter.Key) {
				value = strings.TrimPrefix(value, "/")
			}
			if decoded, err := url.PathUnescape(value); err == nil {
				value = decoded
			}
			c.Request.SetPathValue(parameter.Key, value)
		}
		c.Status(http.StatusOK) // Gin's fallback handlers otherwise inherit 404/405.
		handler(c.Writer, c.Request)
	}
}

func get(router gin.IRoutes, route string, handler http.HandlerFunc) {
	router.GET(route, httpHandler(handler))
	router.HEAD(route, httpHandler(handler))
}

func methodNotAllowed(c *gin.Context) {
	methods := strings.Split(c.Writer.Header().Get("Allow"), ", ")
	sort.Strings(methods)
	c.Writer.Header().Set("Allow", strings.Join(methods, ", "))
	http.Error(c.Writer, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
}

func redirectSlash(w http.ResponseWriter, r *http.Request) {
	target := r.URL.EscapedPath() + "/"
	if r.URL.RawQuery != "" {
		target += "?" + r.URL.RawQuery
	}
	http.Redirect(w, r, target, http.StatusMovedPermanently)
}

// Preserve ServeMux's canonical-path redirects without cleaning encoded path segments.
func canonicalRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect {
			original := r.URL.EscapedPath()
			cleaned := path.Clean(original)
			if strings.HasSuffix(original, "/") && cleaned != "/" {
				cleaned += "/"
			}
			if cleaned != original {
				if r.URL.RawQuery != "" {
					cleaned += "?" + r.URL.RawQuery
				}
				http.Redirect(w, r, cleaned, http.StatusMovedPermanently)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}
