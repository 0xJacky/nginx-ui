package capability

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/0xJacky/Nginx-UI/internal/middleware"
	"github.com/0xJacky/Nginx-UI/internal/nodeauth"
	"github.com/0xJacky/Nginx-UI/internal/plugin"
	"github.com/0xJacky/Nginx-UI/internal/plugin/jsonrpc"
	"github.com/0xJacky/Nginx-UI/internal/plugin/npipe"
	"github.com/0xJacky/Nginx-UI/internal/plugin/protocol"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/gin-gonic/gin"
	"github.com/uozi-tech/cosy"
)

const (
	// httpSocketName is the unix socket a plugin's http capability listens on,
	// relative to its data directory.
	httpSocketName = "http.sock"
	// maxRPCBodyBytes bounds the request body the rpc fallback base64 encodes
	// into one JSON-RPC call.
	maxRPCBodyBytes = 4 << 20 // 4 MiB

	// headerPluginUser and headerPluginUserID identify the nginx-ui user
	// behind a proxied request. HTTP header names are case-insensitive, so
	// the exact casing here is cosmetic.
	headerPluginUser   = "Nginx-UI-User"
	headerPluginUserID = "Nginx-UI-User-ID"
	// headerPluginSecret carries the per process secret the plugin requires
	// on every request to its listener.
	headerPluginSecret = "Nginx-UI-Plugin-Secret"
	// headerAccelRedirect is an instruction to nginx, not a response header:
	// nginx serves it internally without changing the browser URL. A plugin
	// that sets it could reach a path outside its own route past the redirect
	// check, so the host never forwards it.
	headerAccelRedirect = "X-Accel-Redirect"
)

// hostCredentialHeaders authenticate a request to nginx-ui itself from
// another node and must never reach a plugin. The credentials a person
// presents are listed by middleware.IsCallerCredentialHeader.
var hostCredentialHeaders = []string{
	"X-Node-ID",
	"X-Node-Secret",
	"Signature",
	"Signature-Input",
	nodeauth.CredentialIDHeader,
	nodeauth.TargetInstanceHeader,
	nodeauth.ReplicatedFromHeader,
}

// isHostHeader reports whether a request header belongs to nginx-ui: a
// credential, or a header in the namespace the host sets for the plugin,
// which a client must not be able to supply.
func isHostHeader(key string) bool {
	if middleware.IsCallerCredentialHeader(key) {
		return true
	}
	for _, name := range hostCredentialHeaders {
		if strings.EqualFold(key, name) {
			return true
		}
	}
	canonical := http.CanonicalHeaderKey(key)
	return strings.HasPrefix(canonical, "Nginx-Ui-") || strings.HasPrefix(canonical, "X-Nginx-Ui-")
}

// stripHostHeaders removes every header isHostHeader matches.
func stripHostHeaders(h http.Header) {
	for key := range h {
		if isHostHeader(key) {
			delete(h, key)
		}
	}
}

// removeHeader removes every value of one header whatever its casing. The rpc
// path merges plugin supplied keys from a plain map, so deleting only the
// canonical key would leave a value under another casing behind.
func removeHeader(h http.Header, name string) {
	for key := range h {
		if strings.EqualFold(key, name) {
			delete(h, key)
		}
	}
}

// errRPCBodyTooLarge marks a request body over maxRPCBodyBytes.
var errRPCBodyTooLarge = errors.New("plugin http body exceeds the rpc limit")

// HTTPHost is the part of the plugin manager the http capability needs.
type HTTPHost interface {
	// Get returns one plugin, so the handler can check it is enabled and
	// declares the http capability.
	Get(id string) (*plugin.Info, error)
	// Manifest returns the manifest of an installed plugin.
	Manifest(id string) (*protocol.Manifest, bool)
	// Acquire returns a client for a plugin and a func that releases it,
	// starting an on_demand plugin. The release func is safe to call even
	// when the error is not nil.
	Acquire(ctx context.Context, id string) (jsonrpc.Caller, func(), error)
	// DataDir is the private writable directory handed to one plugin.
	DataDir(id string) string
	// InitializeResult returns what the running plugin answered during its
	// handshake, used for the Windows loopback port.
	InitializeResult(id string) (protocol.InitializeResult, bool)
	// HTTPSecret returns the secret the running plugin process expects in
	// the headerPluginSecret header of every request.
	HTTPSecret(id string) (string, bool)
}

// NewHTTPHandler exposes the http capability of a plugin as a gin route.
// Listen "unix" reverse proxies (with WebSocket and streaming support) to the
// plugin's own HTTP server, listen "rpc" falls back to a single http.handle
// call for plugins that cannot run a listener of their own.
func NewHTTPHandler(h HTTPHost) gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.Param("id")
		if !plugin.IsValidID(id) {
			c.AbortWithStatus(http.StatusNotFound)
			return
		}

		info, err := h.Get(id)
		if err != nil || !info.Enabled || !slices.Contains(info.Capabilities, protocol.CapabilityHTTP) {
			c.AbortWithStatus(http.StatusNotFound)
			return
		}

		manifest, ok := h.Manifest(id)
		if !ok || manifest.HTTP == nil {
			c.AbortWithStatus(http.StatusNotFound)
			return
		}

		subPath := c.Param("path")
		if subPath == "" {
			subPath = "/"
		}

		switch manifest.HTTP.Listen {
		case "unix":
			serveHTTPUnix(c, h, id, subPath)
		case "rpc":
			serveHTTPRPC(c, h, id, subPath)
		default:
			c.AbortWithStatus(http.StatusNotFound)
		}
	}
}

// serveHTTPUnix reverse proxies the request to the plugin's own HTTP server.
func serveHTTPUnix(c *gin.Context, h HTTPHost, id, subPath string) {
	caller, release, err := h.Acquire(c.Request.Context(), id)
	defer releaseIfSet(release)
	if err != nil {
		respondUnavailable(c.Writer, err)
		return
	}
	_ = caller // Acquire's only role here is starting an on_demand plugin.

	dial, err := dialerFor(h, id)
	if err != nil {
		respondUnavailable(c.Writer, err)
		return
	}

	secret, ok := h.HTTPSecret(id)
	if !ok {
		respondUnavailable(c.Writer, plugin.ErrPluginNotRunning)
		return
	}

	user := currentUser(c)
	upgrade := middleware.IsWebSocketUpgrade(c.Request)
	requestPath := c.Request.URL.Path
	prefix := pluginHTTPPrefix(requestPath, subPath)
	proxy := &httputil.ReverseProxy{
		// A plugin must not replace or clear the cookies of Nginx UI.
		Transport: middleware.NewCookieFilterTransport(
			&http.Transport{DialContext: dial}, middleware.PluginCookieAllowed),
		FlushInterval: -1, // stream every write immediately.
		// Rewrite, not Director: the proxy drops the headers a client names
		// in Connection before Rewrite runs and after Director returns, so a
		// client could have Director's secret and user headers removed.
		Rewrite: func(pr *httputil.ProxyRequest) {
			req := pr.Out
			keepForwardedHeaders(pr)
			req.URL.Scheme = "http"
			req.URL.Host = "plugin"
			req.URL.Path = subPath
			req.URL.RawPath = ""
			if upgrade {
				req.URL.RawQuery = stripHandshakeCredentials(req.URL.RawQuery)
			}
			// Credentials and any copy of the headers below the client sent
			// must never reach the plugin, the host is their only source.
			stripHostHeaders(req.Header)
			req.Header.Set(headerPluginSecret, secret)
			req.Header.Set(headerPluginUser, user.Name)
			req.Header.Set(headerPluginUserID, user.ID)
		},
		// A redirect outside the plugin's own route would be followed by the
		// browser together with the host's credentials, reaching the REST API
		// or another plugin through this backend. Refuse it before any header
		// or body reaches the client.
		ModifyResponse: func(resp *http.Response) error {
			if !redirectLocationsAllowed(resp.StatusCode, resp.Header, requestPath, prefix) {
				return plugin.ErrHTTPRedirectOutside
			}
			// nginx follows X-Accel-Redirect internally without changing the
			// browser URL, so a plugin could use it to reach the REST API
			// past the Location check above. X-Accel-Buffering stays, it only
			// tunes how nginx streams the response.
			removeHeader(resp.Header, headerAccelRedirect)
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
			respondUnavailable(w, err)
		},
	}
	proxy.ServeHTTP(c.Writer, c.Request)
}

// forwardedHeaders are the headers the proxy clears ahead of Rewrite.
var forwardedHeaders = []string{"Forwarded", "X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto"}

// keepForwardedHeaders passes the forwarding headers of the request on to the
// plugin and appends the client address to X-Forwarded-For. A plugin behind a
// reverse proxy reads the scheme and host the browser used from them.
func keepForwardedHeaders(pr *httputil.ProxyRequest) {
	for _, name := range forwardedHeaders {
		if values, ok := pr.In.Header[name]; ok {
			pr.Out.Header[name] = slices.Clone(values)
		}
	}
	clientIP, _, err := net.SplitHostPort(pr.In.RemoteAddr)
	if err != nil {
		return
	}
	if prior := pr.Out.Header["X-Forwarded-For"]; len(prior) > 0 {
		clientIP = strings.Join(prior, ", ") + ", " + clientIP
	}
	pr.Out.Header.Set("X-Forwarded-For", clientIP)
}

// stripHandshakeCredentials removes from the query of a WebSocket upgrade the
// parameters a browser WebSocket uses to authenticate with the host and to
// select a node, so the plugin never sees a session token or secure session.
// The query of a plain request belongs to the plugin and is not touched.
func stripHandshakeCredentials(rawQuery string) string {
	values, _ := url.ParseQuery(rawQuery)
	middleware.StripCallerCredentialQuery(values, true)
	values.Del("x_node_id")
	return values.Encode()
}

// pluginHTTPPrefix returns the path of the plugin's own HTTP route from the
// request path and the wildcard sub path. The prefix always ends with a slash,
// so it cannot match a sibling path that merely shares the plugin id.
func pluginHTTPPrefix(requestPath, subPath string) string {
	prefix := strings.TrimSuffix(requestPath, subPath)
	if !strings.HasSuffix(prefix, "/") {
		prefix += "/"
	}
	return prefix
}

// headerNewlineToSpace mirrors net/http, which replaces CR and LF in a header
// value with a space before writing it.
var headerNewlineToSpace = strings.NewReplacer("\r", " ", "\n", " ")

// normalizeHeaderValue returns the value net/http would send to the client:
// headerNewlineToSpace followed by textproto.TrimString, which trims spaces and
// tabs. Validation must use this value, since a plugin can hide a leading
// space or a newline in the raw header that the browser never receives.
func normalizeHeaderValue(value string) string {
	return strings.Trim(headerNewlineToSpace.Replace(value), " \t")
}

// isRedirectLocationAllowed reports whether a response may pass through with
// its Location. A 304 and a response without Location are not redirects and
// stay untouched. Any other 3xx Location must be a relative reference whose
// resolved path stays below prefix: a scheme, a host, a protocol-relative form
// or a backslash (which browsers normalize to a slash) is refused.
//
// The browser follows a redirect with the headers the host attached, so a
// plugin must not be able to redirect a request to the REST API or to another
// plugin through the same origin.
func isRedirectLocationAllowed(status int, location, requestPath, prefix string) bool {
	if status == http.StatusNotModified {
		return true
	}
	if status < http.StatusMultipleChoices || status >= http.StatusBadRequest {
		return true
	}

	location = normalizeHeaderValue(location)
	if location == "" {
		return true
	}

	// Go resolves escaped paths before decoding them, while nginx and browsers
	// decode escapes and merge slashes first. The two can disagree on where an
	// encoded separator or dot segment lands: `%2e/../` cancels out for Go but
	// climbs out of the prefix for a browser. Refuse any escape that decodes to
	// a path separator or a dot outright. Only the raw path is inspected:
	// query and fragment escapes never reach nginx as path data.
	if hasEncodedPathEscape(rawLocationPath(location)) {
		return false
	}

	ref, err := url.Parse(location)
	if err != nil {
		return false
	}
	if ref.Scheme != "" || ref.Host != "" || strings.HasPrefix(location, "//") || strings.ContainsRune(location, '\\') {
		return false
	}

	resolved := (&url.URL{Path: requestPath}).ResolveReference(ref)
	// ResolveReference removes literal dot segments, so a remaining one means
	// the reference did not resolve as expected. Refuse it rather than guess
	// which reader is right.
	if strings.Contains(resolved.Path, "\\") || hasDotPathSegment(resolved.Path) {
		return false
	}
	return strings.HasPrefix(resolved.Path, prefix)
}

// rawLocationPath returns the path part of a raw Location value, cut at the
// first literal `?` or `#`, so encodings in the query and fragment stay
// allowed.
func rawLocationPath(location string) string {
	if i := strings.IndexAny(location, "?#"); i >= 0 {
		return location[:i]
	}
	return location
}

// hasEncodedPathEscape reports whether a raw path carries a percent-encoded
// slash, backslash or dot in any casing.
func hasEncodedPathEscape(path string) bool {
	lower := strings.ToLower(path)
	return strings.Contains(lower, "%2f") || strings.Contains(lower, "%5c") || strings.Contains(lower, "%2e")
}

// hasDotPathSegment reports whether path still contains a `.` or `..` segment.
func hasDotPathSegment(path string) bool {
	for _, segment := range strings.Split(path, "/") {
		if segment == "." || segment == ".." {
			return true
		}
	}
	return false
}

// redirectLocationsAllowed reports whether every Location value of headers
// may pass through. A browser follows the first Location it receives, and a
// duplicate-tolerant client may follow any later one, so each value must stay
// inside prefix. No Location values means the response carries no redirect and
// stays allowed.
func redirectLocationsAllowed(status int, headers http.Header, requestPath, prefix string) bool {
	for _, location := range headers.Values("Location") {
		if !isRedirectLocationAllowed(status, location, requestPath, prefix) {
			return false
		}
	}
	return true
}

// dialerFor resolves how to reach the plugin's http capability: a unix socket
// everywhere but Windows, where the plugin reports a named pipe, or a loopback
// TCP port when it cannot open one. All carry the same secret header.
func dialerFor(h HTTPHost, id string) (func(ctx context.Context, network, addr string) (net.Conn, error), error) {
	if runtime.GOOS != "windows" {
		socketPath := filepath.Join(h.DataDir(id), httpSocketName)
		return func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", socketPath)
		}, nil
	}

	result, ok := h.InitializeResult(id)
	if !ok {
		return nil, plugin.ErrPluginNotRunning
	}
	if pipe := result.HTTPPipe; pipe != "" {
		return func(ctx context.Context, _, _ string) (net.Conn, error) {
			return npipe.Dial(ctx, pipe)
		}, nil
	}
	if result.HTTPPort == 0 {
		return nil, plugin.ErrPluginNotRunning
	}
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(result.HTTPPort))
	return func(ctx context.Context, _, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "tcp", addr)
	}, nil
}

// serveHTTPRPC sends one http.handle call and writes the reply back. It is
// the fallback for plugins that cannot run their own HTTP listener.
func serveHTTPRPC(c *gin.Context, h HTTPHost, id, subPath string) {
	body, err := readLimitedBody(c.Request.Body)
	if err != nil {
		if errors.Is(err, errRPCBodyTooLarge) {
			c.AbortWithStatus(http.StatusRequestEntityTooLarge)
			return
		}
		c.AbortWithStatus(http.StatusBadRequest)
		return
	}

	caller, release, err := h.Acquire(c.Request.Context(), id)
	defer releaseIfSet(release)
	if err != nil {
		respondUnavailable(c.Writer, err)
		return
	}

	requestPath := c.Request.URL.Path
	query := c.Request.URL.RawQuery
	if middleware.IsWebSocketUpgrade(c.Request) {
		query = stripHandshakeCredentials(query)
	}
	params := protocol.HTTPHandleParams{
		Method:     c.Request.Method,
		Path:       subPath,
		Query:      query,
		Headers:    sanitizedHeaders(c.Request.Header),
		BodyBase64: base64.StdEncoding.EncodeToString(body),
		User:       currentUser(c),
	}

	var result protocol.HTTPHandleResult
	if err = caller.Call(c.Request.Context(), protocol.MethodHTTPHandle, params, &result); err != nil {
		respondUnavailable(c.Writer, plugin.WrapRPCError(err))
		return
	}

	status := result.Status
	if status == 0 {
		status = http.StatusOK
	}
	// The plugin fills a plain map, so the same header may appear under several
	// casings. Merge every value into one canonical header first, then check and
	// write only from it: a value validated under one key must not travel under
	// another.
	headers := make(http.Header, len(result.Headers))
	for key, values := range result.Headers {
		for _, value := range values {
			headers.Add(key, value)
		}
	}
	// Drop X-Accel-Redirect whatever its casing: nginx follows it internally
	// without changing the browser URL, so it would bypass the Location check
	// below. X-Accel-Buffering stays, it only tunes streaming.
	removeHeader(headers, headerAccelRedirect)
	middleware.FilterCookieHeaders(headers, middleware.PluginCookieAllowed)
	// Check the Location before any header or body is written: an rpc plugin
	// must not redirect out of its own route, as the unix proxy does not.
	if !redirectLocationsAllowed(status, headers, requestPath, pluginHTTPPrefix(requestPath, subPath)) {
		respondUnavailable(c.Writer, plugin.ErrHTTPRedirectOutside)
		return
	}

	decoded, err := base64.StdEncoding.DecodeString(result.BodyBase64)
	if err != nil {
		respondUnavailable(c.Writer, plugin.ErrPluginHandshake)
		return
	}
	for key, values := range headers {
		for _, value := range values {
			c.Writer.Header().Add(key, value)
		}
	}
	c.Writer.WriteHeader(status)
	_, _ = c.Writer.Write(decoded)
}

// readLimitedBody reads at most maxRPCBodyBytes+1, so a body that is exactly
// on the limit is accepted and anything past it is reported.
func readLimitedBody(r io.Reader) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(r, maxRPCBodyBytes+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxRPCBodyBytes {
		return nil, errRPCBodyTooLarge
	}
	return body, nil
}

// sanitizedHeaders copies the request headers for the rpc fallback. The user
// identity travels only through HTTPHandleParams.User, so credentials and any
// client supplied identity headers never reach the plugin.
func sanitizedHeaders(h http.Header) map[string][]string {
	out := make(map[string][]string, len(h))
	for key, values := range h {
		if isHostHeader(key) {
			continue
		}
		out[key] = values
	}
	return out
}

// currentUser reads the user AuthRequired put in the context. It returns a
// zero value for unauthenticated requests, which should not happen since the
// route sits behind AuthRequired.
func currentUser(c *gin.Context) protocol.HTTPUser {
	raw, ok := c.Get("user")
	if !ok {
		return protocol.HTTPUser{}
	}
	u, ok := raw.(*model.User)
	if !ok {
		return protocol.HTTPUser{}
	}
	return protocol.HTTPUser{ID: strconv.FormatUint(u.ID, 10), Name: u.Name}
}

// releaseIfSet calls release when Acquire returned one. Acquire always
// returns a non-nil func, this only guards test doubles that do not.
func releaseIfSet(release func()) {
	if release != nil {
		release()
	}
}

// respondUnavailable answers 503 with a cosy shaped error body, so a plugin
// client sees the same error envelope as the rest of the API.
func respondUnavailable(w http.ResponseWriter, err error) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusServiceUnavailable)
	_ = json.NewEncoder(w).Encode(cosyError(err))
}

// cosyError extracts the cosy error shape from err, falling back to
// ErrPluginNotRunning when err does not already carry one, e.g. a dial
// failure against a missing socket.
func cosyError(err error) *cosy.Error {
	var cErr *cosy.Error
	if err != nil && errors.As(err, &cErr) {
		return cErr
	}
	errors.As(plugin.ErrPluginNotRunning, &cErr)
	return cErr
}
