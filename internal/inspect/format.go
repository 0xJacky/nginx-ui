// Package inspect follows the traffic of the sites and streams a person chose
// to inspect. Nginx sends one JSON line per HTTP request or stream session to
// Nginx UI over syslog; Nginx UI checks it for attacks, keeps it for a while in
// a database of its own and sums it up per minute. See DESIGN.md.
package inspect

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/0xJacky/Nginx-UI/internal/inspect/inherit"
)

// Format names and the syslog tag. A tag may only hold letters, digits and
// underscores.
const (
	HTTPFormatName   = "nginx_ui_inspect"
	StreamFormatName = "nginx_ui_inspect_stream"
	SyslogTag        = inherit.SyslogTag
	// FormatVersion is the "v" every line carries. It changes when a field
	// changes its meaning.
	FormatVersion = 1
)

// Capabilities says which optional variables the running nginx knows. A log
// format naming a variable of a module that is not built in fails the
// configuration test, so only known ones are used.
type Capabilities struct {
	// HTTPSSL is ngx_http_ssl_module: $ssl_protocol, $ssl_cipher, ...
	HTTPSSL bool `json:"http_ssl"`
	// ALPN is $ssl_alpn_protocol, nginx 1.21.4 and later.
	ALPN bool `json:"alpn"`
	// Stream is ngx_stream_module.
	Stream bool `json:"stream"`
	// StreamSSL is ngx_stream_ssl_module.
	StreamSSL bool `json:"stream_ssl"`
	// StreamSSLPreread is ngx_stream_ssl_preread_module, which reads the SNI
	// and ALPN of TLS that is passed through without being terminated.
	StreamSSLPreread bool `json:"stream_ssl_preread"`
}

// FormatOptions selects what the HTTP format records beyond the fixed fields.
type FormatOptions struct {
	// Headers are extra request header names.
	Headers []string
	// RequestBody records $request_body.
	RequestBody bool
}

// field is one key of a JSON line and the nginx value written for it.
type field struct {
	key   string
	value string
}

// DefaultHeaders are the request headers every HTTP event records, in
// addition to the ones that have a field of their own.
var DefaultHeaders = []string{
	"accept",
	"accept-encoding",
	"accept-language",
	"cache-control",
	"cf-connecting-ip",
	"connection",
	"content-type",
	"cookie",
	"forwarded",
	"origin",
	"sec-ch-ua",
	"sec-ch-ua-platform",
	"sec-fetch-dest",
	"sec-fetch-mode",
	"sec-fetch-site",
	"upgrade",
	"x-forwarded-for",
	"x-forwarded-host",
	"x-forwarded-proto",
	"x-real-ip",
	"x-requested-with",
}

// ResponseHeaders are the response headers every HTTP event records.
var ResponseHeaders = []string{
	"cache-control",
	"content-type",
	"location",
	"server",
}

var headerName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

// NormalizeHeaders lowercases header names, drops invalid ones and the ones
// that already have a field, and removes duplicates.
func NormalizeHeaders(names []string) []string {
	seen := map[string]bool{}
	for _, name := range DefaultHeaders {
		seen[name] = true
	}
	for _, name := range []string{"host", "user-agent", "referer", "content-length", "authorization"} {
		seen[name] = true
	}
	var out []string
	for _, name := range names {
		name = strings.ToLower(strings.TrimSpace(name))
		if !headerName.MatchString(name) || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

func headerVariable(prefix, name string) string {
	return "$" + prefix + strings.ReplaceAll(name, "-", "_")
}

// httpFields lists the fields of an HTTP event in the order they are written.
func httpFields(caps Capabilities, opts FormatOptions) []field {
	fields := []field{
		{"v", fmt.Sprint(FormatVersion)},
		{"k", "http"},
		{"ts", "$msec"},
		{"id", "$request_id"},
		{"cn", "$connection"},
		{"cr", "$connection_requests"},
		{"ra", "$remote_addr"},
		{"rp", "$remote_port"},
		{"xa", "$proxy_protocol_addr"},
		{"xp", "$proxy_protocol_port"},
		{"ru", "$remote_user"},
		{"sa", "$server_addr"},
		{"sp", "$server_port"},
		{"sn", "$server_name"},
		{"h", "$host"},
		{"sc", "$scheme"},
		{"m", "$request_method"},
		{"u", "$uri"},
		{"q", "$args"},
		{"pr", "$server_protocol"},
		{"s", "$status"},
		{"rl", "$request_length"},
		{"bs", "$bytes_sent"},
		{"bb", "$body_bytes_sent"},
		{"rt", "$request_time"},
		{"ua", "$http_user_agent"},
		{"rf", "$http_referer"},
		{"cl", "$content_length"},
		// Only whether credentials were sent and their scheme are kept; the
		// receiver drops the rest before anything is stored.
		{"au", "$http_authorization"},
		{"ga", "$upstream_addr"},
		{"gs", "$upstream_status"},
		{"gt", "$upstream_response_time"},
		{"gc", "$upstream_connect_time"},
		{"gh", "$upstream_header_time"},
		{"gk", "$upstream_cache_status"},
	}
	if caps.HTTPSSL {
		fields = append(fields,
			field{"tp", "$ssl_protocol"},
			field{"tc", "$ssl_cipher"},
			field{"tn", "$ssl_server_name"},
			field{"tr", "$ssl_session_reused"},
			field{"tv", "$ssl_client_verify"},
		)
		if caps.ALPN {
			fields = append(fields, field{"ta", "$ssl_alpn_protocol"})
		}
	}
	for _, name := range append(append([]string{}, DefaultHeaders...), NormalizeHeaders(opts.Headers)...) {
		fields = append(fields, field{"rh:" + name, headerVariable("http_", name)})
	}
	for _, name := range ResponseHeaders {
		fields = append(fields, field{"sh:" + name, headerVariable("sent_http_", name)})
	}
	if opts.RequestBody {
		fields = append(fields, field{"b", "$request_body"})
	}
	return fields
}

// streamFields lists the fields of a stream event.
func streamFields(caps Capabilities) []field {
	fields := []field{
		{"v", fmt.Sprint(FormatVersion)},
		{"k", "stream"},
		{"ts", "$msec"},
		{"cn", "$connection"},
		{"ra", "$remote_addr"},
		{"rp", "$remote_port"},
		{"xa", "$proxy_protocol_addr"},
		{"xp", "$proxy_protocol_port"},
		{"sa", "$server_addr"},
		{"sp", "$server_port"},
		{"pt", "$protocol"},
		{"s", "$status"},
		{"bs", "$bytes_sent"},
		{"br", "$bytes_received"},
		{"st", "$session_time"},
		{"ga", "$upstream_addr"},
		{"gb", "$upstream_bytes_sent"},
		{"gr", "$upstream_bytes_received"},
		{"gc", "$upstream_connect_time"},
		{"gf", "$upstream_first_byte_time"},
	}
	if caps.StreamSSL {
		fields = append(fields,
			field{"tp", "$ssl_protocol"},
			field{"tc", "$ssl_cipher"},
			field{"tn", "$ssl_server_name"},
		)
	}
	if caps.StreamSSLPreread {
		fields = append(fields,
			field{"pn", "$ssl_preread_server_name"},
			field{"pa", "$ssl_preread_alpn_protocols"},
			field{"pv", "$ssl_preread_protocol"},
		)
	}
	return fields
}

// renderFormat writes a log_format directive with escape=json, one field per
// line so that the result stays readable in the configuration.
func renderFormat(name string, fields []field) string {
	var b strings.Builder
	b.WriteString("log_format ")
	b.WriteString(name)
	b.WriteString(" escape=json\n")
	for i, f := range fields {
		b.WriteString("    '")
		if i == 0 {
			b.WriteString("{")
		}
		fmt.Fprintf(&b, `"%s":"%s"`, f.key, f.value)
		if i == len(fields)-1 {
			b.WriteString("}';")
		} else {
			b.WriteString(",'\n")
		}
	}
	return b.String()
}

// HTTPFormat returns the log_format directive for the http block.
func HTTPFormat(caps Capabilities, opts FormatOptions) string {
	return renderFormat(HTTPFormatName, httpFields(caps, opts))
}

// StreamFormat returns the log_format directive for the stream block, or ""
// when nginx has no stream module.
func StreamFormat(caps Capabilities) string {
	if !caps.Stream {
		return ""
	}
	return renderFormat(StreamFormatName, streamFields(caps))
}

// SyslogTarget is the first parameter of an access_log directive that sends
// to the receiver at address.
func SyslogTarget(address string) string {
	return "syslog:server=" + address + ",facility=local7,severity=info,tag=" + SyslogTag + ",nohostname"
}

// AccessLogDirective returns the access_log directive an inspected server
// gets: format is HTTPFormatName or StreamFormatName.
func AccessLogDirective(address, format string) string {
	return "access_log " + SyslogTarget(address) + " " + format + ";"
}
