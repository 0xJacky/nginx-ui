package middleware

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/nodeauth"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// Every path built from a few critical parts either is refused or stays on its
// route, whatever up to three servers in front of the child make of it. Gin
// itself tells which route the child serves.
func TestReadsAsAnotherRouteAgreesWithGin(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.RedirectTrailingSlash = false
	var served string
	var refused bool
	record := func(c *gin.Context) {
		served = c.FullPath()
		refused = readsAsAnotherRoute(c)
	}
	for _, route := range []string{
		"/api/sites", "/api/sites/:name", "/api/sites/:name/logs", "/api/sites/:name/https",
		"/api/kinds/:kind", "/api/kinds/known",
	} {
		engine.GET(route, record)
	}
	UseRegisteredRoutes(engine.Routes())
	t.Cleanup(ResetRegisteredRoutes)
	serve := func(path string) (route string, isRefused bool) {
		served, refused = "", false
		request := httptest.NewRequest(http.MethodGet, "/", nil)
		request.URL = &url.URL{Path: path}
		engine.ServeHTTP(httptest.NewRecorder(), request)
		return served, refused
	}

	// hop returns what one server may hand on of path: it decodes it, after
	// any of the other rewrites.
	slashes := regexp.MustCompile(`/+`)
	hop := func(path string) map[string]bool {
		results := map[string]bool{path: true}
		for _, rewrite := range []func(string) string{
			func(p string) string { before, _, _ := strings.Cut(p, "?"); return before },
			func(p string) string { before, _, _ := strings.Cut(p, "#"); return before },
			func(p string) string { return strings.ReplaceAll(p, `\`, "/") },
			func(p string) string { return slashes.ReplaceAllString(p, "/") },
		} {
			for result := range results {
				results[rewrite(result)] = true
			}
		}
		decoded := map[string]bool{}
		for result := range results {
			readings, _ := nodeauth.PathReadings(result)
			decoded[readings[min(1, len(readings)-1)]] = true
		}
		return decoded
	}

	parts := []string{"a", "https", "logs", "known", "%2f", "%252f", "%5c", "?", "%3f", "#", "%23", "%68ttps"}
	names := []string{""}
	checked, relayed := 0, 0
	for range 4 {
		var longer []string
		for _, name := range names {
			for _, part := range parts {
				longer = append(longer, name+part)
			}
		}
		names = longer
		for _, prefix := range []string{"/api/sites/", "/api/kinds/"} {
			for _, name := range names {
				route, isRefused := serve(prefix + name)
				checked++
				if isRefused || !strings.ContainsAny(name, "%?#") {
					continue
				}
				relayed++
				paths := map[string]bool{prefix + name: true}
				for range 3 {
					for path := range paths {
						for next := range hop(path) {
							paths[next] = true
						}
					}
				}
				for path := range paths {
					if reached, _ := serve(path); reached != "" && reached != route {
						t.Fatalf("%q is relayed for %s and may arrive as %q on %s", prefix+name, route, path, reached)
					}
				}
			}
		}
	}
	require.Greater(t, relayed, checked/10)
}

func TestMatchRoutePrefersFixedSegments(t *testing.T) {
	routes := gin.RoutesInfo{
		{Method: http.MethodGet, Path: "/api/nodes/:id"},
		{Method: http.MethodGet, Path: "/api/nodes/enabled"},
		{Method: http.MethodPost, Path: "/api/nodes/:id/sync"},
		{Method: http.MethodGet, Path: "/api/plugins/:id/http/*path"},
		{Method: http.MethodGet, Path: "/api/plugins/:id/http/status"},
	}
	for path, want := range map[string]string{
		"/api/nodes/enabled":         "/api/nodes/enabled",
		"/api/nodes/enabled/":        "/api/nodes/enabled",
		"/api/nodes/7":               "/api/nodes/:id",
		"/api/nodes/7/sync":          "",
		"/api/nodes":                 "",
		"/api/plugins/a/http/":       "/api/plugins/:id/http/*path",
		"/api/plugins/a/http/b/c":    "/api/plugins/:id/http/*path",
		"/api/plugins/a/http/status": "/api/plugins/:id/http/status",
	} {
		require.Equal(t, want, matchRoute(routes, http.MethodGet, path), path)
	}
}

// The work for a path has a limit, whatever it consists of, and no name of a
// file reaches it.
func TestRewrittenPathsHaveALimit(t *testing.T) {
	levels := func(part string) string {
		var path strings.Builder
		for _, percent := range []string{"%", "%25", "%2525", "%252525"} {
			for range 50 {
				path.WriteString(strings.ReplaceAll(part, "%", percent))
			}
		}
		return path.String()
	}
	for _, part := range []string{"%2f%5c", "%2f%5c%3f", "%3f%23", "%23a%3fb%5c%2f", "%25"} {
		paths, _ := rewrittenPaths("/api/sites/" + levels(part))
		require.LessOrEqual(t, len(paths), maxRewrittenPaths, part)
	}

	name := strings.Repeat("%E4%B8%AD", 80) + "?a#b"
	for range 3 {
		name = url.PathEscape(name)
	}
	require.Less(t, len("/api/sites/"+name), maxInspectedPathLength)
	_, complete := rewrittenPaths("/api/sites/" + name)
	require.True(t, complete)
}
