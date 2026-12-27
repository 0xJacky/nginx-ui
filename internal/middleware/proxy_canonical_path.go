package middleware

import (
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"unicode"

	"github.com/0xJacky/Nginx-UI/internal/nodeauth"
	"github.com/gin-gonic/gin"
)

// encodedPathSeparators are the escapes of the octets whose meaning in a path
// depends on who decodes it: a dot builds dot segments once decoded, and an
// encoded slash or backslash is a separator to some proxies and data to
// others. No client needs them: a dot is unreserved and never escaped, and
// both Gin and the plugin passthrough decode a path before routing, so an
// encoded slash means the same as a plain one on every route Proxy serves.
var encodedPathSeparators = []string{"%2e", "%2f", "%5c"}

// isCanonicalProxyPath reports whether the path of r means the same thing to
// every hop between the controller and a child node.
//
// The controller authorizes a request by the route it matched on the decoded
// path, then forwards the path as received. A proxy in front of the child may
// normalize the path first, resolving dot segments, decoding escaped dots and
// slashes, treating backslashes as separators or merging slashes, so the child
// can serve another route than the one authorized. A path is canonical when no
// such normalization can change it:
//   - the decoded path is absolute and has no "." or ".." segment, no empty
//     segment other than a trailing slash, and no backslash or NUL;
//   - the raw path has no escaped dot, slash or backslash.
//
// A path may still hold escapes that were escaped themselves, see
// hidesPathSeparator.
//
// Dots inside a segment, such as "example.com.conf" or "a..b", are kept.
func isCanonicalProxyPath(r *http.Request) bool {
	decoded := r.URL.Path
	if !strings.HasPrefix(decoded, "/") || strings.ContainsAny(decoded, "\\\x00") {
		return false
	}
	segments := strings.Split(decoded[1:], "/")
	for i, segment := range segments {
		switch segment {
		case ".", "..":
			return false
		case "":
			if i != len(segments)-1 {
				return false
			}
		}
	}

	// The HTTP proxy forwards the escaped path, the WebSocket proxy the
	// request URI; check both raw forms.
	rawPaths := []string{r.URL.EscapedPath()}
	if r.RequestURI != "" {
		requestPath, _, _ := strings.Cut(r.RequestURI, "?")
		rawPaths = append(rawPaths, requestPath)
	}
	for _, raw := range rawPaths {
		raw = strings.ToLower(raw)
		for _, encoded := range encodedPathSeparators {
			if strings.Contains(raw, encoded) {
				return false
			}
		}
	}
	return true
}

// mayNameAnotherRoute reports whether the path of c could name another route
// than the matched one to a server that receives it decoded, once or more
// often. Neither a plugin path, a settings section nor an ID holds an escaped
// separator, while the name of a site or a DNS record may.
func mayNameAnotherRoute(c *gin.Context) bool {
	if strings.HasPrefix(c.FullPath(), "/api/plugins/") && hidesPathSeparator(c.Request.URL.Path) {
		return true
	}
	for _, param := range c.Params {
		if param.Key != "id" && param.Key != "section" {
			continue
		}
		// A question mark or a hash in the value was escaped in the path.
		if strings.ContainsAny(param.Value, "?#") || hidesPathSeparator(param.Value) {
			return true
		}
	}
	return false
}

// hidesPathSeparator reports whether a decoded path or a part of one would
// gain a separator or a dot when it is decoded again, as "a%252fb" does. Such
// a path passes isCanonicalProxyPath and reads differently behind a proxy that
// hands on the path it decoded. A path that is escaped too often to tell
// counts too.
func hidesPathSeparator(path string) bool {
	readings, complete := nodeauth.PathReadings(path)
	if !complete {
		return true
	}
	for i := 1; i < len(readings); i++ {
		for _, separator := range []string{"/", `\`, ".", "?", "#"} {
			if strings.Count(readings[i], separator) > strings.Count(readings[i-1], separator) {
				return true
			}
		}
	}
	return false
}

// registeredRoutes are the routes of this instance. A child node of the same
// version serves them too.
var registeredRoutes atomic.Pointer[gin.RoutesInfo]

// UseRegisteredRoutes tells the node proxy which routes exist. Call it once
// all routes are registered.
func UseRegisteredRoutes(routes gin.RoutesInfo) {
	registeredRoutes.Store(&routes)
}

// The limits of a path that readsAsAnotherRoute looks into. A file name has at
// most 255 bytes, so no name comes near them.
const (
	maxInspectedPathLength = 8 << 10
	maxRewrittenPaths      = 256
)

// readsAsAnotherRoute reports whether the servers on the way to a child may
// turn the path of c into one of another registered route than the matched
// one, as with "/api/sites/a%252fhttps". A name that only gains a separator,
// such as "a%252fb", stays on its route or matches none. A path that cannot be
// told counts too: one beyond the limits above, or with a control character,
// which may end the request line.
func readsAsAnotherRoute(c *gin.Context) bool {
	path := c.Request.URL.Path
	if strings.ContainsFunc(path, unicode.IsControl) {
		return true
	}
	if !strings.ContainsAny(path, "%?#") {
		return false
	}
	routes := registeredRoutes.Load()
	if routes == nil || len(path) > maxInspectedPathLength {
		return true
	}
	paths, complete := rewrittenPaths(path)
	if !complete {
		return true
	}
	for _, rewritten := range paths {
		if strings.ContainsFunc(rewritten, unicode.IsControl) {
			return true
		}
		if route := matchRoute(*routes, c.Request.Method, rewritten); route != "" && route != c.FullPath() {
			return true
		}
	}
	return false
}

var repeatedSlashes = regexp.MustCompile(`//+`)

// rewrittenPaths returns path and all that becomes of it when servers decode
// it, cut it at a question mark or at a hash, take a backslash for a slash or
// merge slashes, each of them or not, in any order. It is not complete for a
// path that is escaped too often or has more than maxRewrittenPaths readings.
func rewrittenPaths(path string) (paths []string, complete bool) {
	if _, complete = nodeauth.PathReadings(path); !complete {
		return nil, false
	}
	paths = []string{path}
	for i := 0; i < len(paths); i++ {
		current := paths[i]
		readings, _ := nodeauth.PathReadings(current)
		beforeQuery, _, _ := strings.Cut(current, "?")
		beforeFragment, _, _ := strings.Cut(current, "#")
		for _, next := range []string{
			readings[min(1, len(readings)-1)],
			beforeQuery,
			beforeFragment,
			strings.ReplaceAll(current, `\`, "/"),
			repeatedSlashes.ReplaceAllString(current, "/"),
		} {
			if slices.Contains(paths, next) {
				continue
			}
			if len(paths) == maxRewrittenPaths {
				return nil, false
			}
			paths = append(paths, next)
		}
	}
	return paths, true
}

// matchRoute returns the route Gin serves path on, or redirects it to when
// only a trailing slash differs, and an empty string when there is none. Like
// Gin it prefers a fixed segment to a parameter and a parameter to a wildcard,
// from left to right.
func matchRoute(routes gin.RoutesInfo, method, path string) string {
	segments := strings.Split(strings.TrimSuffix(path, "/"), "/")
	best, bestRank := "", ""
	for _, route := range routes {
		if route.Method != method {
			continue
		}
		if rank, ok := rankRoute(strings.Split(route.Path, "/"), segments); ok && (best == "" || rank < bestRank) {
			best, bestRank = route.Path, rank
		}
	}
	return best
}

// rankRoute reports whether pattern matches segments. Of two matching routes,
// the one Gin prefers has the lower rank.
func rankRoute(pattern, segments []string) (rank string, ok bool) {
	for i, part := range pattern {
		if strings.HasPrefix(part, "*") {
			return rank + "2", true
		}
		if i == len(segments) {
			return "", false
		}
		switch {
		case strings.HasPrefix(part, ":"):
			rank += "1"
		case part == segments[i]:
			rank += "0"
		default:
			return "", false
		}
	}
	return rank, len(pattern) == len(segments)
}
