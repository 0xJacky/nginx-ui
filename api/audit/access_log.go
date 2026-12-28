package audit

import (
	"fmt"
	"io"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/sso"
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
	loginReturn := isLoginReturn(requestPath, rawQuery)
	var redacted strings.Builder
	redacted.Grow(len(rawQuery))
	for rawQuery != "" {
		pair, separator := rawQuery, ""
		if index := strings.IndexAny(rawQuery, "&;"); index >= 0 {
			pair, separator, rawQuery = rawQuery[:index], rawQuery[index:index+1], rawQuery[index+1:]
		} else {
			rawQuery = ""
		}
		redacted.WriteString(redactQueryPair(loginReturn, pair))
		redacted.WriteString(separator)
	}
	return redacted.String()
}

func redactQueryPair(loginReturn bool, pair string) string {
	key, value, _ := strings.Cut(pair, "=")
	name, err := url.QueryUnescape(key)
	if err != nil {
		name = key
	}
	if !isCredentialQueryParam(loginReturn, name, unescapeQuery(value)) {
		// The value can be an address with parameters of its own.
		return RedactLogLine(pair)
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

// loginReturnParams are the parameters an identity provider sends the browser
// back with. Elsewhere such a name can mean anything, as in ?code=404&state=up.
// With response_mode=query.jwt, which whoever opens the login can ask for, code
// and state are inside a signed response, where anyone can read them.
var loginReturnParams = []string{"code", "state", loginResponseParam}

const loginResponseParam = "response"

// isLoginReturnCredential reports whether the value of one of loginReturnParams
// is a credential. loginReturn tells that the request is known to end a login.
func isLoginReturnCredential(loginReturn bool, param, value string) bool {
	if param == loginResponseParam {
		// Every JWT begins with the encoded form of {".
		return strings.HasPrefix(value, "eyJ")
	}
	return loginReturn || isRandomValue(value)
}

// isLoginReturn reports whether a query is the answer of an identity provider to
// a login at Nginx UI. The provider sends it to the redirect address, which is
// the root of the UI or any other path, so the state is what tells.
func isLoginReturn(requestPath, rawQuery string) bool {
	return strings.HasSuffix(requestPath, "/oidc_callback") || strings.HasSuffix(requestPath, "/casdoor_callback") ||
		hasLoginState(unescapeQuery(rawQuery))
}

// hasLoginState reports whether text holds the state of a login at Nginx UI.
func hasLoginState(text string) bool {
	return strings.Contains(text, sso.OIDCStatePrefix) || strings.Contains(text, sso.CasdoorStatePrefix)
}

// isCredentialQueryParam reports whether a query parameter carries a credential:
// a session or WebSocket token, a node or install secret, a two-factor session
// id, the code or state of a login, or any name that looks like a credential.
func isCredentialQueryParam(loginReturn bool, name, value string) bool {
	return isCredentialParamName(name) || slices.ContainsFunc(loginReturnParams, func(param string) bool {
		return strings.EqualFold(param, name) && isLoginReturnCredential(loginReturn, param, value)
	})
}

const (
	// minRandomValueLength is below the length of the codes identity providers
	// issue. The shortest known ones have 20 characters.
	minRandomValueLength = 16
	// minRandomWordLength is the length from which even letters of one case are
	// no word. Some providers issue codes of a-z and 2-7, which may lack a digit.
	minRandomWordLength = 20
)

// isRandomValue reports whether the value of a code or state parameter can be a
// credential although nothing else shows that the request ends a login: the
// line may be cut off before the state, or the state may not be from Nginx UI.
// Only the text up to the first space counts, so a sentence is judged by its
// first word. A status code, a short word or a name such as ERR_NOT_FOUND is no
// credential. A long word, a name in mixed case or a time is taken for one, as
// hiding too much is the safe side.
func isRandomValue(value string) bool {
	var length int
	var lower, upper, separated, other bool
	for length < len(value) && !isLogSpace(value[length]) {
		switch char := value[length]; {
		case char >= 'a' && char <= 'z':
			lower = true
		case char >= 'A' && char <= 'Z':
			upper = true
		case strings.IndexByte("_-.", char) >= 0:
			separated = true
		default:
			other = true
		}
		length++
	}
	if length < minRandomValueLength {
		return false
	}
	return other || lower && upper || !separated && length >= minRandomWordLength
}

// unescapeQuery decodes a part of a query, or returns it as it is when it is not
// valid.
func unescapeQuery(text string) string {
	if decoded, err := url.QueryUnescape(text); err == nil {
		return decoded
	}
	return text
}

// isCredentialParamName reports whether a parameter carries a credential
// whatever the request is.
func isCredentialParamName(name string) bool {
	return slices.ContainsFunc(credentialQueryParams, func(param string) bool {
		return strings.EqualFold(param, name)
	}) || isCredentialName(name)
}
