package inspect

import (
	"errors"
	"strings"
	"testing"
)

var testDirective = AccessLogDirective("127.0.0.1:51400", HTTPFormatName)

func TestApplyRoundTrips(t *testing.T) {
	inherited := []string{"access_log /var/log/nginx/access.log main;"}
	cases := map[string]struct {
		in   string
		want []string // lines the enabled file must contain, in this order
		gone []string // lines the enabled file must not contain
	}{
		"own logs": {
			in:   "server {\n    listen 80;\n    server_name a.example;\n    access_log /var/log/nginx/a.log;\n    location / {\n        root /srv;\n    }\n}\n",
			want: []string{"access_log /var/log/nginx/a.log;", testDirective},
			gone: []string{"inherited"},
		},
		"inherits": {
			in:   "server {\n    listen 80;\n    server_name b.example;\n    location / {\n        proxy_pass http://app;\n    }\n}\n",
			want: []string{"server_name b.example;", markerCopy + inherited[0], inherited[0], testDirective, "location /"},
		},
		"off": {
			in:   "server {\n    listen 80;\n    access_log off;\n    return 204;\n}\n",
			want: []string{markerOff, testDirective, "return 204;"},
			gone: []string{"\n    access_log off;"},
		},
		"off as written by hand": {
			in:   "server{listen 80;\n  access_log   off ; # keep it quiet\n\tlocation / { return 204; }\n}\n",
			want: []string{markerReplaces + "access_log   off ;", testDirective, "# keep it quiet", "location /"},
		},
		"off crlf": {
			in:   "server {\r\n    listen 80;\r\n    access_log off; # quiet\r\n}\r\n",
			want: []string{markerOff, testDirective},
		},
		"two servers": {
			in:   "server {\n    listen 80;\n    access_log off;\n}\n\nserver {\n    listen 443 ssl;\n    server_name c.example;\n}\n",
			want: []string{markerOff, testDirective, "listen 443 ssl;", markerCopy, testDirective},
		},
		"crlf": {
			in:   "server {\r\n    listen 80;\r\n    server_name d.example;\r\n}\r\n",
			want: []string{"server_name d.example;", testDirective},
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			enabled, changed, err := ApplyToContent(c.in, testDirective, inherited, true)
			if err != nil || !changed {
				t.Fatalf("enable: changed=%v err=%v", changed, err)
			}
			pos := 0
			for _, line := range c.want {
				i := strings.Index(enabled[pos:], line)
				if i < 0 {
					t.Fatalf("missing or out of order %q in\n%s", line, enabled)
				}
				pos += i + len(line)
			}
			for _, line := range c.gone {
				if strings.Contains(enabled, line) {
					t.Fatalf("unexpected %q in\n%s", line, enabled)
				}
			}
			if all, _, _ := Inspected(enabled); !all {
				t.Fatalf("not every server is inspected:\n%s", enabled)
			}

			again, changed, err := ApplyToContent(enabled, testDirective, inherited, true)
			if err != nil || changed || again != enabled {
				t.Fatalf("enabling twice changed the file: %v\n%s", err, again)
			}

			disabled, changed, err := ApplyToContent(enabled, testDirective, inherited, false)
			if err != nil || !changed {
				t.Fatalf("disable: changed=%v err=%v", changed, err)
			}
			if disabled != c.in {
				t.Fatalf("the file is not restored:\n--- got\n%s\n--- want\n%s", disabled, c.in)
			}
			if _, any, _ := Inspected(disabled); any {
				t.Fatal("still inspected")
			}
		})
	}
}

func TestApplyKeepsLoggingOffAtTheHTTPLevel(t *testing.T) {
	// With "access_log off" in the http block nothing is inherited.
	in := "server {\n    listen 80;\n}\n"
	out, _, err := ApplyToContent(in, testDirective, nil, true)
	if err != nil || strings.Contains(out, "inherited") || !strings.Contains(out, testDirective) {
		t.Fatalf("err=%v\n%s", err, out)
	}
}

func TestApplySyncedInheritedLogs(t *testing.T) {
	for _, c := range []struct {
		name, file, format string
	}{
		{"http", HTTPInheritedFile, HTTPFormatName},
		{"stream", StreamInheritedFile, StreamFormatName},
	} {
		t.Run(c.name, func(t *testing.T) {
			original := "server {\n    listen 80;\n}\n"
			include := IncludeDirective(c.file)
			directive := AccessLogDirective("127.0.0.1:51400", c.format)
			enabled, changed, err := ApplyToContent(original, directive, []string{include}, true)
			if err != nil || !changed || !strings.Contains(enabled, markerInclude+"\n    "+include) {
				t.Fatalf("enable: changed=%v err=%v\n%s", changed, err, enabled)
			}
			again, changed, err := ApplyToContent(enabled, directive, []string{include}, true)
			if err != nil || changed || again != enabled {
				t.Fatalf("enable again: changed=%v err=%v\n%s", changed, err, again)
			}
			disabled, changed, err := ApplyToContent(enabled, directive, nil, false)
			if err != nil || !changed || disabled != original {
				t.Fatalf("disable: changed=%v err=%v\n%s", changed, err, disabled)
			}
			edited := strings.Replace(enabled, include, "include custom.conf;", 1)
			disabled, _, err = ApplyToContent(edited, directive, nil, false)
			if err != nil || !strings.Contains(disabled, "include custom.conf;") {
				t.Fatalf("edited include was removed: %v\n%s", err, disabled)
			}
		})
	}
}

func TestApplyNeedsAServer(t *testing.T) {
	if _, _, err := ApplyToContent("upstream app { server 127.0.0.1:8080; }\n", testDirective, nil, true); err != ErrNoServerBlock {
		t.Fatalf("err = %v", err)
	}
	if _, _, err := ApplyToContent("server {", testDirective, nil, true); err == nil {
		t.Fatal("a broken file is refused")
	}
}

// Earlier builds wrote a marker without the directive.
func TestRemoveRestoresAPlainMarker(t *testing.T) {
	in := "server {\n    listen 80;\n    # nginx-ui inspect: replaces access_log off\n    " + testDirective + "\n}\n"
	out, changed, err := ApplyToContent(in, testDirective, nil, false)
	if want := "server {\n    listen 80;\n    access_log off;\n}\n"; err != nil || !changed || out != want {
		t.Fatalf("err=%v changed=%v\n%s", err, changed, out)
	}
}

// What a person wrote between the marker and the log is kept.
func TestRemoveKeepsACommentInBetween(t *testing.T) {
	in := "server {\n    listen 80;\n    # nginx-ui inspect: replaces access_log off;\n    # mine\n    " + testDirective + "\n}\n"
	out, _, err := ApplyToContent(in, testDirective, nil, false)
	if want := "server {\n    listen 80;\n    access_log off;\n    # mine\n}\n"; err != nil || out != want {
		t.Fatalf("err=%v\n%s", err, out)
	}
}

// Whatever a person did to the lines meanwhile, turning inspection off leaves
// their text and the logging they want.
func TestRemoveAfterEditsByHand(t *testing.T) {
	inherited := []string{"access_log /var/log/nginx/access.log main;"}
	marker := markerReplaces + "access_log off;"
	server := func(lines ...string) string {
		return "server {\n    listen 80;\n    " + strings.Join(lines, "\n    ") + "\n}\n"
	}
	for name, c := range map[string]struct{ in, want string }{
		"blank line below the marker": {
			server(marker, "", testDirective, "return 204;"),
			server("access_log off;", "", "return 204;"),
		},
		"directive below the marker": {
			server(marker, "root /srv;", testDirective),
			server("access_log off;", "root /srv;"),
		},
		"log added instead of off": {
			server(marker, testDirective, "access_log /var/log/nginx/site.log;"),
			server("access_log /var/log/nginx/site.log;"),
		},
		"off added again": {
			server(marker, testDirective, "access_log off;"),
			server("access_log off;"),
		},
		"inherited copy changed": {
			server(markerCopy+inherited[0], "access_log /var/log/nginx/site.log;", testDirective),
			server("access_log /var/log/nginx/site.log;"),
		},
		"own log further down": {
			server(markerCopy+inherited[0], "", "access_log /var/log/nginx/site.log;", testDirective),
			server("", "access_log /var/log/nginx/site.log;"),
		},
		"plain inherited marker": {
			server(markerInherited, inherited[0], testDirective, "return 204;"),
			server("return 204;"),
		},
		"comment on an inherited copy": {
			server(markerCopy+inherited[0], "# keep for the audit", inherited[0], testDirective, "return 204;"),
			server("# keep for the audit", "return 204;"),
		},
		"blank line below an inherited marker": {
			server(markerCopy+inherited[0], "", inherited[0], testDirective, "return 204;"),
			server("", "return 204;"),
		},
		"inherited copy deleted": {
			server(markerInherited, "root /srv;", testDirective),
			server("root /srv;"),
		},
		"marker with something else": {
			server(markerReplaces+"access_log off; deny all;", testDirective),
			server("access_log off;"),
		},
		"windows line endings": {
			strings.ReplaceAll(server(marker, "# mine", testDirective, "return 204;"), "\n", "\r\n"),
			strings.ReplaceAll(server("access_log off;", "# mine", "return 204;"), "\n", "\r\n"),
		},
	} {
		got, changed, err := ApplyToContent(c.in, testDirective, inherited, false)
		if err != nil || !changed || got != c.want {
			t.Errorf("%s: changed=%v err=%v\n--- got\n%s--- want\n%s", name, changed, err, got, c.want)
		}
	}
}

// "access_log off" turns off the logs next to it. Without it they would start.
func TestApplyRefusesOffNextToOtherLogs(t *testing.T) {
	in := "server {\n    listen 80;\n    access_log /var/log/nginx/a.log;\n    access_log off;\n}\n"
	if _, _, err := ApplyToContent(in, testDirective, nil, true); !errors.Is(err, ErrOffWithLogs) {
		t.Fatalf("err = %v", err)
	}
}

// A change of the listen address moves the logs that send to the old one.
func TestRetargetContent(t *testing.T) {
	oldTarget, target := SyslogTarget("127.0.0.1:5000"), SyslogTarget("127.0.0.1:51400")
	in := "server {\n    listen 80;\n    access_log off;\n}\n\nserver {\n    listen 81;\n    server_name b.example;\n}\n\nserver {\n    listen 82;\n}\n"
	old, _, err := ApplyToContent(in, AccessLogDirective("127.0.0.1:5000", HTTPFormatName), nil, true)
	if err != nil {
		t.Fatal(err)
	}
	// A parameter a person added stays, and so does another target.
	old = strings.Replace(old, HTTPFormatName+";", HTTPFormatName+" if=$loggable;", 1)
	last := strings.LastIndex(old, "127.0.0.1:5000")
	old = old[:last] + "nginx-ui:51400" + old[last+len("127.0.0.1:5000"):]
	if got := inspectTargets(old); len(got) != 3 || got[0] != oldTarget {
		t.Fatalf("targets = %v", got)
	}

	moved, changed, err := retarget(old, []string{SyslogTarget("127.0.0.1:4000"), oldTarget}, target)
	if err != nil || !changed {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	if strings.Contains(moved, ":5000") || strings.Count(moved, target) != 2 ||
		!strings.Contains(moved, " if=$loggable;") || !strings.Contains(moved, "server=nginx-ui:51400") {
		t.Fatalf("moved:\n%s", moved)
	}
	restored, _, err := ApplyToContent(moved, testDirective, nil, false)
	if err != nil || restored != in {
		t.Fatalf("restored, %v:\n%s", err, restored)
	}
	if _, changed, err := retarget(moved, []string{oldTarget}, target); err != nil || changed {
		t.Fatalf("moved twice: %v", err)
	}
}
