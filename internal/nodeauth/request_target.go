package nodeauth

import (
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
)

var (
	// errNodePathDotSegment refuses a request whose path a server may resolve
	// to another one than the caller built.
	errNodePathDotSegment = errors.New("the path of a node request must not contain a . or .. segment or be escaped more than five times")
	// errNodeRedirect refuses a redirect that leads away from the target.
	errNodeRedirect = errors.New("the node redirects the request to another address, check the URL of the node")
)

func refuseNodeRequest(request *http.Request, err error) (*http.Response, error) {
	closeRequestBody(request)
	return nil, err
}

// nodePathTransport checks the path of the requests Nginx UI makes itself.
// Their paths are built from the names of sites and streams, which may hold
// slashes, dots and escapes. A relayed request keeps the path of its client,
// which the node proxy checks.
type nodePathTransport struct {
	next http.RoundTripper
}

func (t *nodePathTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	if HasDotSegment(request.URL.EscapedPath()) {
		return refuseNodeRequest(request, errNodePathDotSegment)
	}
	return t.next.RoundTrip(request)
}

// maxPathDecodes bounds the work for a path that is escaped over and over.
const maxPathDecodes = 5

// PathReadings returns path as it is and as the servers on the way read it
// after decoding it once, twice and so on. It is not complete for a path that
// can still be decoded after maxPathDecodes, which no name needs.
func PathReadings(path string) (readings []string, complete bool) {
	readings = append(readings, path)
	for {
		decoded := unescapeLenient(path)
		if decoded == path {
			return readings, true
		}
		if len(readings) > maxPathDecodes {
			return readings, false
		}
		readings = append(readings, decoded)
		path = decoded
	}
}

// HasDotSegment reports whether path has a "." or ".." segment in one of its
// readings, or is escaped too often to tell.
func HasDotSegment(path string) bool {
	readings, complete := PathReadings(path)
	if !complete {
		return true
	}
	for _, reading := range readings {
		for _, segment := range strings.FieldsFunc(reading, func(r rune) bool { return strings.ContainsRune(`/\?#`, r) }) {
			if segment == "." || segment == ".." {
				return true
			}
		}
	}
	return false
}

// unescapeLenient decodes the valid escapes of path once and keeps any other
// percent sign, as many servers do.
func unescapeLenient(path string) string {
	var builder strings.Builder
	for i := 0; i < len(path); i++ {
		if path[i] == '%' && i+2 < len(path) {
			if decoded, err := hex.DecodeString(path[i+1 : i+3]); err == nil {
				builder.Write(decoded)
				i += 2
				continue
			}
		}
		builder.WriteByte(path[i])
	}
	return builder.String()
}

// followsNodeRedirect reports whether request is not a redirect, or one that
// only moves the same request to https on the same host, on any port. The
// credential of a node is added to every hop, so no other redirect is
// followed. A redirect that turns a write into a GET is refused too, since the
// write would be lost.
func followsNodeRedirect(request *http.Request) bool {
	if request.Response == nil || request.Response.Request == nil {
		return true
	}
	from, to := request.Response.Request.URL, request.URL
	return request.Method == request.Response.Request.Method &&
		from.Scheme == "http" && to.Scheme == "https" &&
		strings.EqualFold(from.Hostname(), to.Hostname()) &&
		from.EscapedPath() == to.EscapedPath() && from.RawQuery == to.RawQuery
}
