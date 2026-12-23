package audit

import (
	"fmt"
	"io"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// AccessLogger returns gin's request logger writing the same line format as
// gin.Logger, except that the values of credential query parameters are
// replaced before the line is written. WebSocket handshakes cannot send an
// Authorization header, so they carry the session token in the query string,
// and the request line must not copy it into the process output. A nil out
// writes to gin.DefaultWriter.
func AccessLogger(out io.Writer) gin.HandlerFunc {
	return gin.LoggerWithConfig(gin.LoggerConfig{
		Output:    out,
		Formatter: formatAccessLog,
	})
}

// formatAccessLog mirrors gin's default log formatter on a redacted path.
func formatAccessLog(param gin.LogFormatterParams) string {
	// gin joins the decoded path and the raw query, so a "%3F" in the path
	// would be taken for the start of the query. Redact the raw query itself.
	if param.Request != nil && param.Request.URL != nil && param.Request.URL.RawQuery != "" {
		requestURL := param.Request.URL
		param.Path = requestURL.Path + "?" + redactRawQuery(requestURL.Path, requestURL.RawQuery)
	} else {
		param.Path = RedactRequestURI(param.Path)
	}

	var statusColor, methodColor, resetColor, latencyColor string
	if param.IsOutputColor() {
		statusColor = param.StatusCodeColor()
		methodColor = param.MethodColor()
		resetColor = param.ResetColor()
		latencyColor = param.LatencyColor()
	}

	switch {
	case param.Latency > time.Minute:
		param.Latency = param.Latency.Truncate(time.Second * 10)
	case param.Latency > time.Second:
		param.Latency = param.Latency.Truncate(time.Millisecond * 10)
	case param.Latency > time.Millisecond:
		param.Latency = param.Latency.Truncate(time.Microsecond * 10)
	}

	return fmt.Sprintf("[GIN] %v |%s %3d %s|%s %8v %s| %15s |%s %-7s %s %#v\n%s",
		param.TimeStamp.Format("2006/01/02 - 15:04:05"),
		statusColor, param.StatusCode, resetColor,
		latencyColor, param.Latency, resetColor,
		param.ClientIP,
		methodColor, param.Method, resetColor,
		param.Path,
		param.ErrorMessage,
	)
}

// RedactRequestURI replaces the values of credential query parameters in a
// request path that may carry a query string. Every other parameter keeps its
// original position and encoding, so the line still shows what was requested.
func RedactRequestURI(requestURI string) string {
	requestPath, rawQuery, hasQuery := strings.Cut(requestURI, "?")
	if !hasQuery || rawQuery == "" {
		return requestURI
	}
	return requestPath + "?" + redactRawQuery(requestPath, rawQuery)
}

// redactRawQuery replaces the values of credential parameters in a raw query
// string of a request to requestPath.
func redactRawQuery(requestPath, rawQuery string) string {
	var redacted strings.Builder
	redacted.Grow(len(rawQuery))
	for rawQuery != "" {
		pair, separator := rawQuery, ""
		if index := strings.IndexAny(rawQuery, "&;"); index >= 0 {
			pair, separator, rawQuery = rawQuery[:index], rawQuery[index:index+1], rawQuery[index+1:]
		} else {
			rawQuery = ""
		}
		redacted.WriteString(redactQueryPair(requestPath, pair))
		redacted.WriteString(separator)
	}
	return redacted.String()
}

func redactQueryPair(requestPath, pair string) string {
	key, _, _ := strings.Cut(pair, "=")
	name, err := url.QueryUnescape(key)
	if err != nil {
		name = key
	}
	if !isCredentialQueryParam(requestPath, name) {
		return pair
	}
	return key + "=" + redactedValue
}

// credentialQueryParams are the query parameters Nginx UI itself reads a
// credential from. RedactLogLine covers the same ones in the Nginx logs.
var credentialQueryParams = []string{
	"X-Secure-Session-ID",
	"token",
	"mfa_pre_auth",
	"node_secret",
	installSecretQueryKey,
}

// callbackQueryParams are credentials on a login callback only.
var callbackQueryParams = []string{"code", "state"}

// isCredentialQueryParam reports whether a query parameter of a request to
// requestPath carries a credential: a session or WebSocket token, a node or
// install secret, a two-factor session id, an OAuth callback code, or any
// name that looks like a credential.
func isCredentialQueryParam(requestPath, name string) bool {
	if isCallbackParamName(name) &&
		(strings.HasSuffix(requestPath, "/oidc_callback") || strings.HasSuffix(requestPath, "/casdoor_callback")) {
		return true
	}
	return isCredentialParamName(name)
}

// isCallbackParamName reports whether name is a parameter that is a credential
// on a login callback only.
func isCallbackParamName(name string) bool {
	return slices.ContainsFunc(callbackQueryParams, func(param string) bool {
		return strings.EqualFold(param, name)
	})
}

// isCredentialParamName reports whether a parameter carries a credential
// whatever the request is.
func isCredentialParamName(name string) bool {
	return slices.ContainsFunc(credentialQueryParams, func(param string) bool {
		return strings.EqualFold(param, name)
	}) || isCredentialName(name)
}
