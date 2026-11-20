// Package httpx bridges Ziz's existing net/http handlers onto Gin's routing
// engine, so routing goes through Gin while every handler already written
// against the stdlib (func(w http.ResponseWriter, r *http.Request), with
// r.PathValue for params) keeps working unchanged.
//
// Only the route-pattern syntax actually used in this codebase is supported:
// "METHOD /path/{param}" (net/http's Go 1.22+ ServeMux syntax), the
// root-only marker "METHOD /{$}", and a single trailing wildcard
// "METHOD /path/{name...}". There is no general ServeMux-pattern compiler
// here — patterns outside that set will panic at startup rather than route
// silently wrong.
package httpx

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/gin-gonic/gin"
)

// NewEngine returns a bare gin.Engine with no built-in middleware. Callers
// add their own (recovery, logging, security headers) exactly as they did
// around the http.ServeMux this replaces — Handler() call sites are
// unaffected since *gin.Engine implements http.Handler.
func NewEngine() *gin.Engine {
	gin.SetMode(gin.ReleaseMode)
	e := gin.New()
	e.RedirectTrailingSlash = false
	e.RedirectFixedPath = false
	return e
}

var paramPattern = regexp.MustCompile(`\{([a-zA-Z0-9_]+)(\.\.\.)?\}`)

// Handle registers a net/http ServeMux-style pattern on e. h keeps the
// stdlib http.HandlerFunc signature; path parameters Gin matches are copied
// onto the request via http.Request.SetPathValue before h runs, so existing
// handlers calling r.PathValue(name) see exactly what they would from
// http.ServeMux.
func Handle(e *gin.Engine, pattern string, h http.HandlerFunc) {
	method, path, ok := strings.Cut(pattern, " ")
	if !ok || method == "" || path == "" {
		panic("httpx: pattern missing \"METHOD /path\": " + pattern)
	}

	if path == "/{$}" {
		e.Handle(method, "/", func(c *gin.Context) { h(c.Writer, c.Request) })
		return
	}

	wildcard := ""
	ginPath := paramPattern.ReplaceAllStringFunc(path, func(m string) string {
		sub := paramPattern.FindStringSubmatch(m)
		name, trailing := sub[1], sub[2]
		if trailing != "" {
			if wildcard != "" {
				panic(fmt.Sprintf("httpx: pattern has more than one trailing wildcard: %s", pattern))
			}
			wildcard = name
			return "*" + name
		}
		return ":" + name
	})

	e.Handle(method, ginPath, func(c *gin.Context) {
		for _, p := range c.Params {
			v := p.Value
			if p.Key == wildcard {
				v = strings.TrimPrefix(v, "/")
			}
			c.Request.SetPathValue(p.Key, v)
		}
		h(c.Writer, c.Request)
	})
}

// WriteJSON writes v as the JSON response body with status, the one
// response-writing helper shared by every HTTP server in this process
// (previously duplicated verbatim across internal/httpapi, internal/desktop
// and internal/app's mobile API).
func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
