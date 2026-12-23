package inspect

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"
)

// renderLine plays nginx: it joins the quoted parts of a log_format and
// replaces every variable with a value, so the result must be valid JSON.
func renderLine(t *testing.T, directive string) map[string]string {
	t.Helper()
	var line strings.Builder
	for _, part := range regexp.MustCompile(`'([^']*)'`).FindAllStringSubmatch(directive, -1) {
		line.WriteString(part[1])
	}
	value := regexp.MustCompile(`\$[a-z_0-9]+`).ReplaceAllString(line.String(), "x")
	var out map[string]string
	if err := json.Unmarshal([]byte(value), &out); err != nil {
		t.Fatalf("the format does not render JSON: %v\n%s", err, value)
	}
	return out
}

func TestHTTPFormatRendersJSONWithOnlyKnownVariables(t *testing.T) {
	plain := HTTPFormat(Capabilities{}, FormatOptions{})
	if !strings.HasPrefix(plain, "log_format "+HTTPFormatName+" escape=json\n") || !strings.HasSuffix(plain, "}';") {
		t.Fatalf("unexpected directive:\n%s", plain)
	}
	fields := renderLine(t, plain)
	for _, key := range []string{"v", "k", "ts", "id", "ra", "h", "m", "u", "q", "s", "rt", "rh:cookie", "sh:location"} {
		if _, ok := fields[key]; !ok {
			t.Errorf("missing field %q", key)
		}
	}
	if strings.Contains(plain, "$ssl_") {
		t.Fatal("a format for nginx without SSL must not name SSL variables")
	}
	if strings.Contains(plain, "$request_body") {
		t.Fatal("the body is only recorded when asked for")
	}

	full := HTTPFormat(Capabilities{HTTPSSL: true, ALPN: true}, FormatOptions{
		Headers:     []string{"X-Api-Key", "accept", "bad header", "X-API-KEY"},
		RequestBody: true,
	})
	fields = renderLine(t, full)
	for _, key := range []string{"tp", "tn", "ta", "rh:x-api-key", "b"} {
		if _, ok := fields[key]; !ok {
			t.Errorf("missing field %q", key)
		}
	}
	if strings.Count(full, "$http_accept\"") != 1 || strings.Count(full, "$http_x_api_key") != 1 {
		t.Fatalf("headers must be recorded once:\n%s", full)
	}
}

func TestStreamFormatFollowsModules(t *testing.T) {
	if StreamFormat(Capabilities{}) != "" {
		t.Fatal("no stream format without the stream module")
	}
	plain := StreamFormat(Capabilities{Stream: true})
	fields := renderLine(t, plain)
	if fields["k"] != "stream" {
		t.Fatalf("kind = %q", fields["k"])
	}
	if strings.Contains(plain, "$ssl_") {
		t.Fatal("no SSL variables without the stream SSL modules")
	}
	full := renderLine(t, StreamFormat(Capabilities{Stream: true, StreamSSL: true, StreamSSLPreread: true}))
	for _, key := range []string{"tp", "pn", "pa"} {
		if _, ok := full[key]; !ok {
			t.Errorf("missing field %q", key)
		}
	}
}

func TestAccessLogDirective(t *testing.T) {
	got := AccessLogDirective("127.0.0.1:51400", HTTPFormatName)
	want := "access_log syslog:server=127.0.0.1:51400,facility=local7,severity=info,tag=nginx_ui_inspect,nohostname nginx_ui_inspect;"
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

func TestNormalizeHeaders(t *testing.T) {
	got := NormalizeHeaders([]string{"X-B", "x-a", "Host", "Authorization", "", "x-a", "x_bad"})
	if strings.Join(got, ",") != "x-a,x-b" {
		t.Fatalf("got %v", got)
	}
}
