package inspect

import (
	"bytes"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"
)

// Kind tells HTTP requests and stream sessions apart.
type Kind string

const (
	KindHTTP   Kind = "http"
	KindStream Kind = "stream"
)

// Event is one HTTP request or one stream session as nginx reported it. Fields
// that do not apply to the kind, or that nginx left empty, are zero.
type Event struct {
	Kind Kind      `json:"kind"`
	Time time.Time `json:"time"`

	// Connection, client and server.
	RequestID    string `json:"request_id,omitempty"`
	Connection   uint64 `json:"connection"`
	ConnRequests int    `json:"connection_requests,omitempty"`
	RemoteAddr   string `json:"remote_addr"`
	// Country is the ISO code of the country of RemoteAddr, when the
	// lookup is on and the address is in the database.
	Country    string `json:"country,omitempty"`
	RemotePort int    `json:"remote_port"`
	// PeerAddr and PeerPort are the address that connected to nginx when
	// it differs from the client, such as a stream server on 443 that
	// passes connections to an http server with the PROXY protocol. The
	// client is then the address the PROXY protocol header carried.
	PeerAddr string `json:"peer_addr,omitempty"`
	PeerPort int    `json:"peer_port,omitempty"`
	// ProxyProtocol is true when the request came over a listener with the
	// PROXY protocol on, whether or not the realip module already took the
	// client from it.
	ProxyProtocol bool   `json:"proxy_protocol,omitempty"`
	RemoteUser    string `json:"remote_user,omitempty"`
	ServerAddr    string `json:"server_addr"`
	ServerPort    int    `json:"server_port"`
	ServerName    string `json:"server_name,omitempty"`

	// Request.
	Host          string `json:"host,omitempty"`
	Scheme        string `json:"scheme,omitempty"`
	Method        string `json:"method,omitempty"`
	URI           string `json:"uri,omitempty"`
	Query         string `json:"query,omitempty"`
	Protocol      string `json:"protocol,omitempty"`
	UserAgent     string `json:"user_agent,omitempty"`
	Referer       string `json:"referer,omitempty"`
	ContentLength int64  `json:"content_length,omitempty"`
	// AuthScheme is the scheme of the Authorization header, such as Basic or
	// Bearer. The credentials themselves are never kept.
	AuthScheme      string            `json:"auth_scheme,omitempty"`
	RequestHeaders  map[string]string `json:"request_headers,omitempty"`
	ResponseHeaders map[string]string `json:"response_headers,omitempty"`
	Body            string            `json:"body,omitempty"`
	BodyTruncated   bool              `json:"body_truncated,omitempty"`

	// Response.
	Status        int     `json:"status"`
	RequestLength int64   `json:"request_length,omitempty"`
	BytesSent     int64   `json:"bytes_sent"`
	BodyBytesSent int64   `json:"body_bytes_sent,omitempty"`
	BytesReceived int64   `json:"bytes_received,omitempty"`
	Duration      float64 `json:"duration"`

	// Upstream. The lists hold one value per server nginx tried.
	UpstreamAddr          string  `json:"upstream_addr,omitempty"`
	UpstreamStatus        string  `json:"upstream_status,omitempty"`
	UpstreamResponseTime  float64 `json:"upstream_response_time,omitempty"`
	UpstreamConnectTime   float64 `json:"upstream_connect_time,omitempty"`
	UpstreamHeaderTime    float64 `json:"upstream_header_time,omitempty"`
	UpstreamFirstByteTime float64 `json:"upstream_first_byte_time,omitempty"`
	UpstreamCacheStatus   string  `json:"upstream_cache_status,omitempty"`
	UpstreamBytesSent     int64   `json:"upstream_bytes_sent,omitempty"`
	UpstreamBytesReceived int64   `json:"upstream_bytes_received,omitempty"`

	// TLS as terminated by nginx.
	TLSProtocol     string `json:"tls_protocol,omitempty"`
	TLSCipher       string `json:"tls_cipher,omitempty"`
	TLSServerName   string `json:"tls_server_name,omitempty"`
	TLSSessionReuse bool   `json:"tls_session_reused,omitempty"`
	TLSClientVerify string `json:"tls_client_verify,omitempty"`
	TLSALPN         string `json:"tls_alpn,omitempty"`

	// Stream only: the transport and what ssl_preread saw of TLS passed
	// through without being terminated.
	Transport       string `json:"transport,omitempty"`
	PrereadSNI      string `json:"preread_sni,omitempty"`
	PrereadALPN     string `json:"preread_alpn,omitempty"`
	PrereadProtocol string `json:"preread_protocol,omitempty"`
}

// Decode errors.
var (
	ErrNotInspectMessage = errors.New("inspect: not a message of the inspect log format")
	ErrUnknownVersion    = errors.New("inspect: unknown format version")
)

var tagMarker = []byte(SyslogTag + ": ")

// payload returns the JSON of a syslog message nginx sent with the inspect
// tag: "<pri>timestamp tag: message", with or without a hostname.
func payload(datagram []byte) ([]byte, error) {
	if len(datagram) == 0 || datagram[0] != '<' {
		return nil, ErrNotInspectMessage
	}
	i := bytes.Index(datagram, tagMarker)
	if i < 0 {
		return nil, ErrNotInspectMessage
	}
	return bytes.TrimRight(datagram[i+len(tagMarker):], "\r\n\x00"), nil
}

// Decode reads one syslog datagram. maxBody bounds the request body kept.
func Decode(datagram []byte, maxBody int) (*Event, error) {
	body, err := payload(datagram)
	if err != nil {
		return nil, err
	}
	var raw map[string]string
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, err
	}
	if raw["v"] != strconv.Itoa(FormatVersion) {
		return nil, ErrUnknownVersion
	}
	return fromFields(raw, maxBody), nil
}

// value turns the placeholder nginx writes for an unset variable into "".
func value(raw map[string]string, key string) string {
	v := raw[key]
	if v == "-" {
		return ""
	}
	return v
}

// smallInt reads a value that fits in 32 bits, such as a status or a port.
// A larger or invalid value reads as 0.
func smallInt(raw map[string]string, key string) int {
	n, _ := strconv.ParseInt(value(raw, key), 10, 32)
	return int(n)
}

func intValue(raw map[string]string, key string) int64 {
	n, _ := strconv.ParseInt(value(raw, key), 10, 64)
	return n
}

// maxSeconds bounds a duration, about 30 years, so that its milliseconds and
// the sums of many of them fit in an integer.
const maxSeconds = 1e9

// seconds reads a duration in seconds. For a list of upstream values it sums
// the servers that were tried; "-" entries count as 0.
func seconds(raw map[string]string, key string) float64 {
	var total float64
	for _, part := range splitList(value(raw, key)) {
		// ParseFloat reads "NaN" and "Inf" too, which nginx never writes.
		if f, err := strconv.ParseFloat(part, 64); err == nil && f >= 0 && f <= maxSeconds {
			total += f
		}
	}
	return total
}

// sumInt sums an upstream list of byte counts.
func sumInt(raw map[string]string, key string) int64 {
	var total int64
	for _, part := range splitList(value(raw, key)) {
		if n, err := strconv.ParseInt(part, 10, 64); err == nil {
			total += n
		}
	}
	return total
}

// splitList separates the values of an $upstream_* variable: servers tried in
// turn by commas, internal redirects by colons.
func splitList(list string) []string {
	if list == "" {
		return nil
	}
	return strings.FieldsFunc(list, func(r rune) bool { return r == ',' || r == ':' || r == ' ' })
}

func fromFields(raw map[string]string, maxBody int) *Event {
	ev := &Event{
		Kind:       Kind(value(raw, "k")),
		Time:       msecTime(value(raw, "ts")),
		RequestID:  value(raw, "id"),
		RemoteAddr: value(raw, "ra"),
		RemoteUser: value(raw, "ru"),
		ServerAddr: value(raw, "sa"),
		ServerName: value(raw, "sn"),
		Status:     smallInt(raw, "s"),
		BytesSent:  intValue(raw, "bs"),

		UpstreamAddr:        value(raw, "ga"),
		UpstreamConnectTime: seconds(raw, "gc"),

		TLSProtocol:   value(raw, "tp"),
		TLSCipher:     value(raw, "tc"),
		TLSServerName: value(raw, "tn"),
	}
	ev.Connection = uint64(intValue(raw, "cn"))
	ev.RemotePort = smallInt(raw, "rp")
	ev.ServerPort = smallInt(raw, "sp")

	// Behind the PROXY protocol, $remote_addr is the proxy unless the realip
	// module already replaced it; the header holds the client. It is set only
	// on a listener with the PROXY protocol on, so a request can not forge it.
	if pa := value(raw, "xa"); pa != "" {
		ev.ProxyProtocol = true
		if pa != ev.RemoteAddr {
			ev.PeerAddr, ev.PeerPort = ev.RemoteAddr, ev.RemotePort
			ev.RemoteAddr, ev.RemotePort = pa, smallInt(raw, "xp")
		}
	}

	if ev.Kind == KindStream {
		ev.Transport = value(raw, "pt")
		ev.BytesReceived = intValue(raw, "br")
		ev.Duration = seconds(raw, "st")
		ev.UpstreamBytesSent = sumInt(raw, "gb")
		ev.UpstreamBytesReceived = sumInt(raw, "gr")
		ev.UpstreamFirstByteTime = seconds(raw, "gf")
		ev.PrereadSNI = value(raw, "pn")
		ev.PrereadALPN = value(raw, "pa")
		ev.PrereadProtocol = value(raw, "pv")
		return ev
	}

	ev.Kind = KindHTTP
	ev.ConnRequests = smallInt(raw, "cr")
	ev.Host = value(raw, "h")
	ev.Scheme = value(raw, "sc")
	ev.Method = value(raw, "m")
	ev.URI = value(raw, "u")
	ev.Query = value(raw, "q")
	ev.Protocol = value(raw, "pr")
	ev.UserAgent = value(raw, "ua")
	ev.Referer = value(raw, "rf")
	ev.ContentLength = intValue(raw, "cl")
	ev.AuthScheme = authScheme(value(raw, "au"))
	ev.RequestLength = intValue(raw, "rl")
	ev.BodyBytesSent = intValue(raw, "bb")
	ev.Duration = seconds(raw, "rt")
	ev.UpstreamStatus = value(raw, "gs")
	ev.UpstreamResponseTime = seconds(raw, "gt")
	ev.UpstreamHeaderTime = seconds(raw, "gh")
	ev.UpstreamCacheStatus = value(raw, "gk")
	ev.TLSSessionReuse = value(raw, "tr") == "r"
	ev.TLSClientVerify = value(raw, "tv")
	ev.TLSALPN = value(raw, "ta")

	for key := range raw {
		v := value(raw, key)
		if v == "" {
			continue
		}
		if name, ok := strings.CutPrefix(key, "rh:"); ok {
			if ev.RequestHeaders == nil {
				ev.RequestHeaders = map[string]string{}
			}
			ev.RequestHeaders[name] = v
		} else if name, ok := strings.CutPrefix(key, "sh:"); ok {
			if ev.ResponseHeaders == nil {
				ev.ResponseHeaders = map[string]string{}
			}
			ev.ResponseHeaders[name] = v
		}
	}

	if body := value(raw, "b"); body != "" && maxBody > 0 {
		if len(body) > maxBody {
			body = truncateUTF8(body, maxBody)
			ev.BodyTruncated = true
		}
		ev.Body = body
	}
	return ev
}

// msecTime reads $msec, seconds with a millisecond fraction.
func msecTime(s string) time.Time {
	secs, frac, _ := strings.Cut(s, ".")
	sec, err := strconv.ParseInt(secs, 10, 64)
	if err != nil {
		return time.Now()
	}
	ms, _ := strconv.ParseInt((frac + "000")[:3], 10, 64)
	return time.Unix(sec, ms*int64(time.Millisecond))
}

// authScheme keeps the scheme of an Authorization header.
func authScheme(header string) string {
	if header == "" {
		return ""
	}
	scheme, _, ok := strings.Cut(strings.TrimSpace(header), " ")
	if !ok || len(scheme) > 32 {
		return "present"
	}
	return scheme
}

func truncateUTF8(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && n < len(s) && s[n]&0xC0 == 0x80 {
		n--
	}
	return s[:n]
}
