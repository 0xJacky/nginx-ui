package nginx

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/ngxconf/parser"
)

// TestBuildConfig_UpstreamCommentIsNotRepeated guards against a comment on one
// upstream directive leaking onto every following directive that has none.
func TestBuildConfig_UpstreamCommentIsNotRepeated(t *testing.T) {
	content := `upstream backend {
    # primary node
    server 10.0.0.1:8080;
    server 10.0.0.2:8080;
    server 10.0.0.3:8080;
}
`

	ngxConfig, err := ParseNgxConfigByContent(content)
	if err != nil {
		t.Fatalf("ParseNgxConfigByContent() error = %v", err)
	}

	built, err := ngxConfig.BuildConfig()
	if err != nil {
		t.Fatalf("BuildConfig() error = %v", err)
	}

	if got := strings.Count(built, "# primary node"); got != 1 {
		t.Fatalf("BuildConfig() emitted the comment %d times, want 1:\n%s", got, built)
	}

	for _, server := range []string{"server 10.0.0.1:8080;", "server 10.0.0.2:8080;", "server 10.0.0.3:8080;"} {
		if !strings.Contains(built, server) {
			t.Fatalf("BuildConfig() = %q, want it to contain %q", built, server)
		}
	}
}

// TestBuildConfig_UpstreamPerDirectiveComments keeps each directive paired with
// its own comment rather than with whichever comment came last.
func TestBuildConfig_UpstreamPerDirectiveComments(t *testing.T) {
	content := `upstream backend {
    # first
    server 10.0.0.1:8080;
    # second
    server 10.0.0.2:8080;
    server 10.0.0.3:8080;
}
`

	ngxConfig, err := ParseNgxConfigByContent(content)
	if err != nil {
		t.Fatalf("ParseNgxConfigByContent() error = %v", err)
	}

	built, err := ngxConfig.BuildConfig()
	if err != nil {
		t.Fatalf("BuildConfig() error = %v", err)
	}

	firstIdx := strings.Index(built, "# first")
	secondIdx := strings.Index(built, "# second")
	thirdIdx := strings.Index(built, "server 10.0.0.3:8080;")
	if firstIdx == -1 || secondIdx == -1 || thirdIdx == -1 {
		t.Fatalf("BuildConfig() = %q, want it to contain both comments and the last server", built)
	}
	if got := strings.Count(built, "# first"); got != 1 {
		t.Fatalf("BuildConfig() emitted %q %d times, want 1:\n%s", "# first", got, built)
	}
	if got := strings.Count(built, "# second"); got != 1 {
		t.Fatalf("BuildConfig() emitted %q %d times, want 1:\n%s", "# second", got, built)
	}
	// The uncommented third server must not inherit the second comment.
	if secondIdx > thirdIdx {
		t.Fatalf("BuildConfig() placed %q after the uncommented server:\n%s", "# second", built)
	}
}

// hasCommentLine reports whether built contains comment as a whole line,
// ignoring the indentation the dumper chooses.
func hasCommentLine(built, comment string) bool {
	for _, line := range strings.Split(built, "\n") {
		if strings.TrimSpace(line) == comment {
			return true
		}
	}
	return false
}

// TestBuildConfig_CommentKeepsInnerHash guards the # characters that belong to
// the comment text, such as a URL fragment or an issue number. The four places
// a comment is read are covered: server, location, directive and upstream.
func TestBuildConfig_CommentKeepsInnerHash(t *testing.T) {
	content := `# server #0 terminates TLS
server {
    # see https://example.com/docs#tls
    listen 80;

    # route #1 of #2
    location / {
        proxy_pass http://backend;
    }
}

upstream backend {
    # shard #2 of #3
    server 10.0.0.1:8080;
}
`

	ngxConfig, err := ParseNgxConfigByContent(content)
	if err != nil {
		t.Fatalf("ParseNgxConfigByContent() error = %v", err)
	}

	built, err := ngxConfig.BuildConfig()
	if err != nil {
		t.Fatalf("BuildConfig() error = %v", err)
	}

	for _, comment := range []string{
		"# server #0 terminates TLS",
		"# see https://example.com/docs#tls",
		"# route #1 of #2",
		"# shard #2 of #3",
	} {
		if !hasCommentLine(built, comment) {
			t.Fatalf("BuildConfig() = %q, want it to contain the line %q", built, comment)
		}
	}
}

// TestBuildConfig_CommentMarkerIsNormalised pins the marker handling that was
// already in place, so only the comment text changes.
func TestBuildConfig_CommentMarkerIsNormalised(t *testing.T) {
	content := `server {
    ## double marker
    listen 80;
}

upstream backend {
    #no space
    server 10.0.0.1:8080;
}
`

	ngxConfig, err := ParseNgxConfigByContent(content)
	if err != nil {
		t.Fatalf("ParseNgxConfigByContent() error = %v", err)
	}

	built, err := ngxConfig.BuildConfig()
	if err != nil {
		t.Fatalf("BuildConfig() error = %v", err)
	}

	for _, comment := range []string{"# double marker", "# no space"} {
		if !hasCommentLine(built, comment) {
			t.Fatalf("BuildConfig() = %q, want it to contain the line %q", built, comment)
		}
	}
}

// TestBuildConfig_KeepsInlineComments guards comments written after a
// directive on the same line, such as the "# managed by Certbot" markers.
func TestBuildConfig_KeepsInlineComments(t *testing.T) {
	content := `upstream backend {
    server 10.0.0.1:8080; # primary node
}

server {
    listen 443 ssl; # managed by Certbot
    if ($host = example.com) {
        return 301 https://$host$request_uri; # redirect to https
    }

    location / {
        proxy_pass http://backend; # app server
    }
}
`

	ngxConfig, err := ParseNgxConfigByContent(content)
	if err != nil {
		t.Fatalf("ParseNgxConfigByContent() error = %v", err)
	}

	built, err := ngxConfig.BuildConfig()
	if err != nil {
		t.Fatalf("BuildConfig() error = %v", err)
	}

	for _, comment := range []string{
		"# primary node",
		"# managed by Certbot",
		"# redirect to https",
		"# app server",
	} {
		if got := strings.Count(built, comment); got != 1 {
			t.Fatalf("BuildConfig() emitted %q %d times, want 1:\n%s", comment, got, built)
		}
	}

	for _, directive := range []string{
		"server 10.0.0.1:8080;",
		"listen 443 ssl;",
		"return 301 https://$host$request_uri;",
		"proxy_pass http://backend;",
	} {
		if !strings.Contains(built, directive) {
			t.Fatalf("BuildConfig() = %q, want it to contain %q", built, directive)
		}
	}
}

// TestBuildConfig_KeepsServerLuaBlock guards the code of a server level Lua
// block, which has no nginx directives for the block walk to copy.
func TestBuildConfig_KeepsServerLuaBlock(t *testing.T) {
	content := `server {
    listen 443 ssl;
    server_name example.com;
    ssl_certificate_by_lua_block {
        auto_ssl:ssl_certificate()
    }
    location / {
        return 204;
    }
}
`

	ngxConfig, err := ParseNgxConfigByContent(content)
	if err != nil {
		t.Fatalf("ParseNgxConfigByContent() error = %v", err)
	}

	built, err := ngxConfig.BuildConfig()
	if err != nil {
		t.Fatalf("BuildConfig() error = %v", err)
	}

	if strings.Count(built, "ssl_certificate_by_lua_block") != 1 || !strings.Contains(built, "auto_ssl:ssl_certificate()") {
		t.Fatalf("BuildConfig() = %q, want the Lua block kept with its code", built)
	}
	if !strings.Contains(built, "return 204;") {
		t.Fatalf("BuildConfig() = %q, want the location kept", built)
	}
}

// rebuildConfig parses content and builds it again from the JSON the block
// editor gets and sends back.
func rebuildConfig(t *testing.T, content string) string {
	t.Helper()

	parsed, err := ParseNgxConfigByContent(content)
	if err != nil {
		t.Fatalf("ParseNgxConfigByContent() error = %v", err)
	}
	data, err := json.Marshal(parsed)
	if err != nil {
		t.Fatalf("Marshal() error = %v", err)
	}
	var edited NgxConfig
	if err = json.Unmarshal(data, &edited); err != nil {
		t.Fatalf("Unmarshal() error = %v", err)
	}
	built, err := edited.BuildConfig()
	if err != nil {
		t.Fatalf("BuildConfig() error = %v", err)
	}
	return built
}

// TestBuildConfig_KeepsBlocksOutsideServers guards the content of the blocks
// that are not in a server: those of an upstream and those at the top level.
func TestBuildConfig_KeepsBlocksOutsideServers(t *testing.T) {
	tests := []struct {
		name    string
		content string
	}{
		{
			name: "top level Lua block",
			content: `# runs once
init_by_lua_block {
    ngx.log(ngx.NOTICE, "started")
}

# one zone for all sites
proxy_cache_path /tmp/cache levels=1:2 keys_zone=img:50m; # images

server {
    listen 80;
}
`,
		},
		{
			name: "upstream Lua block",
			content: `upstream app {
    # pick a peer
    balancer_by_lua_block {
        local balancer = require("ngx.balancer")
        balancer.set_current_peer("10.0.0.1", 8080)
    }
    keepalive 16;
    server 0.0.0.1;
}

server {
    listen 80;
}
`,
		},
		{
			name: "stream block that is not alone in the file",
			content: `load_module modules/ngx_stream_module.so;

# databases
stream {
    # primary only
    upstream db {
        server 10.0.0.1:5432; # primary
    }

    server {
        # local clients
        listen 127.0.0.1:5432;
        proxy_pass db; # no TLS
    }
}
`,
		},
		{
			name: "events and http blocks",
			content: `events {
    worker_connections 1024;
}

http {
    map $http_upgrade $connection_upgrade {
        default upgrade; # WebSocket
        '' close;
    }

    server {
        listen 80;
        location / {
            if ($request_method = POST) {
                return 405;
            }
            proxy_pass http://10.0.0.1:8080;
        }
    }
}
`,
		},
	}

	// A rebuild may change the white space, nothing else.
	withoutSpace := func(s string) string {
		return strings.Join(strings.Fields(s), "")
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			built := rebuildConfig(t, tt.content)
			if withoutSpace(built) != withoutSpace(tt.content) {
				t.Fatalf("BuildConfig() =\n%s\nwant\n%s", built, tt.content)
			}
		})
	}
}

// TestBuildConfig_KeepsMultilineStrings guards the line breaks inside a quoted
// parameter. Whitespace there is part of the value, so it must not be indented
// along with the block around it.
func TestBuildConfig_KeepsMultilineStrings(t *testing.T) {
	const value = "\"User-agent: *\nDisallow: /admin/\n\""

	tests := map[string]struct {
		content string
		want    string
	}{
		"location": {
			content: "server {\n    location = /robots.txt {\n        return 200 " + value + ";\n    }\n}\n",
			want:    "return 200 " + value + ";",
		},
		"nested location": {
			content: "server {\n    location / {\n        location = /robots.txt {\n            return 200 " + value + ";\n        }\n    }\n}\n",
			want:    "return 200 " + value + ";",
		},
		"root block": {
			content: "http {\n    server {\n        return 200 " + value + ";\n    }\n}\n",
			want:    "return 200 " + value + ";",
		},
		"server block directive": {
			content: "server {\n    if ($request_uri = /robots.txt) {\n        return 200 " + value + ";\n    }\n}\n",
			want:    "return 200 " + value + ";",
		},
		"upstream directive": {
			content: "upstream backend {\n    server 10.0.0.1:8080;\n    check_http_send " + value + ";\n}\n",
			want:    "check_http_send " + value + ";",
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			content := tt.content
			// The block editor rebuilds the config on every save.
			for save := 1; save <= 2; save++ {
				ngxConfig, err := ParseNgxConfigByContent(content)
				if err != nil {
					t.Fatalf("save %d: ParseNgxConfigByContent() error = %v", save, err)
				}

				content, err = ngxConfig.BuildConfig()
				if err != nil {
					t.Fatalf("save %d: BuildConfig() error = %v", save, err)
				}

				if !strings.Contains(content, tt.want) {
					t.Fatalf("save %d: BuildConfig() = %q, want it to contain %q", save, content, tt.want)
				}
			}
		})
	}
}

// TestBuildConfig_RawDirectiveKeepsMultilineString covers the directives that
// maintenance mode copies from the source verbatim.
func TestBuildConfig_RawDirectiveKeepsMultilineString(t *testing.T) {
	const raw = "add_header Content-Security-Policy \"default-src 'self';\nimg-src *\";"

	t.Run("server raw directive", func(t *testing.T) {
		ngxConfig := &NgxConfig{Servers: []*NgxServer{{Directives: []*NgxDirective{{Raw: raw}}}}}
		built, err := ngxConfig.BuildConfig()
		if err != nil {
			t.Fatalf("BuildConfig() error = %v", err)
		}
		if !strings.Contains(built, raw) {
			t.Fatalf("BuildConfig() = %q, want it to contain %q", built, raw)
		}
	})

	t.Run("upstream raw directive", func(t *testing.T) {
		const upstreamRaw = "check_http_send \"GET / HTTP/1.0\nHost: example.com\n\";"
		ngxConfig := &NgxConfig{Upstreams: []*NgxUpstream{{
			Name:       "backend",
			Directives: []*NgxDirective{{Raw: upstreamRaw}},
		}}}
		built, err := ngxConfig.BuildConfig()
		if err != nil {
			t.Fatalf("BuildConfig() error = %v", err)
		}
		if !strings.Contains(built, upstreamRaw) {
			t.Fatalf("BuildConfig() = %q, want it to contain %q", built, upstreamRaw)
		}
	})
}

// TestBuildConfig_EdgeCases guards quoted parameters, empty Lua blocks,
// variable braces at the end of a simple directive, and nested blocks.
func TestBuildConfig_EdgeCases(t *testing.T) {
	content := `map "$http_upgrade:$connection" $ws_conn {
    default upgrade;
    '' close;
}

server {
    listen 443 ssl;
    ssl_certificate "/etc/nginx/certs/my cert.pem";
    set $target ${host};
    ssl_certificate_by_lua_block {
    }

    location = "/a b" {
        content_by_lua_block {
        }
    }

    location /nested {
        limit_except GET {
            deny all;
        }
        proxy_pass http://127.0.0.1:8080;
    }
}
`

	built := rebuildConfig(t, content)
	for _, want := range []string{
		`map "$http_upgrade:$connection" $ws_conn {`,
		`'' close;`,
		`ssl_certificate "/etc/nginx/certs/my cert.pem";`,
		`set $target ${host};`,
		`ssl_certificate_by_lua_block {`,
		`location = "/a b" {`,
		`content_by_lua_block {`,
		`limit_except GET {`,
		`deny all;`,
	} {
		if !strings.Contains(built, want) {
			t.Fatalf("BuildConfig() missing %q:\n%s", want, built)
		}
	}
}

// commentTexts extracts normalized text for every full-line comment in content.
func commentTexts(content string) []string {
	var out []string
	for _, line := range strings.Split(content, "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "#") {
			continue
		}
		out = append(out, strings.TrimSpace(strings.TrimLeft(trimmed, "#")))
	}
	return out
}

func trailingCommentCases() []struct {
	name    string
	content string
} {
	return []struct {
		name    string
		content string
	}{
		{
			name: "server",
			content: `server {
    listen 80;
    location / {
        proxy_pass http://10.0.0.1:8080;
        # in location
    }

    #location ~ /\.ht {
    #    deny  all;
    #}
}
# after server
`,
		},
		{
			name: "http block",
			content: `# before http
http {
    server {
        listen 80;
    }

    # HTTPS server
    #server {
    #    listen 443 ssl;
    #}
}
# after http
`,
		},
		{
			name: "upstream",
			content: `upstream app {
    server 10.0.0.1:8080;
    #server 10.0.0.2:8080;
}
`,
		},
		{
			name: "custom",
			content: `map $uri $new {
    /a /b;
    #/c /d;
}
`,
		},
		{
			name: "only comments",
			content: `# first
#server {
#    listen 80;
#}
`,
		},
	}
}

// TestBuildConfig_KeepsCommentsAtTheEnd guards trailing comments inside server,
// http, upstream, custom, and comment-only configs across repeated block-editor
// JSON round-trips, including their exact block positions.
func TestBuildConfig_KeepsCommentsAtTheEnd(t *testing.T) {
	for _, tt := range trailingCommentCases() {
		t.Run(tt.name, func(t *testing.T) {
			want := commentTexts(tt.content)
			current := tt.content

			for save := 1; save <= 2; save++ {
				current = rebuildConfig(t, current)
				got := commentTexts(current)
				if !slices.Equal(got, want) {
					t.Fatalf("save %d: commentTexts = %q, want %q\nconfig:\n%s", save, got, want, current)
				}

				cfg, err := parser.ParseString(current)
				if err != nil {
					t.Fatalf("save %d: ParseString() error = %v\nconfig:\n%s", save, err, current)
				}

				switch tt.name {
				case "server":
					if len(cfg.Block.Directives) != 1 || cfg.Block.Directives[0].Name != Server {
						t.Fatalf("save %d: expected single server directive, got %d", save, len(cfg.Block.Directives))
					}
					srv := cfg.Block.Directives[0]
					if len(srv.Block.TrailingComments) != 3 {
						t.Fatalf("save %d: server TrailingComments = %+v, want 3 lines inside server", save, srv.Block.TrailingComments)
					}
					if len(cfg.Block.TrailingComments) != 1 || strings.TrimSpace(strings.TrimLeft(cfg.Block.TrailingComments[0].Raw, "#")) != "after server" {
						t.Fatalf("save %d: root TrailingComments = %+v, want '# after server' after server", save, cfg.Block.TrailingComments)
					}
				case "http block":
					if len(cfg.Block.Directives) != 1 || cfg.Block.Directives[0].Name != Http {
						t.Fatalf("save %d: expected single http directive, got %d", save, len(cfg.Block.Directives))
					}
					httpDir := cfg.Block.Directives[0]
					if len(httpDir.LeadingComments) != 1 || strings.TrimSpace(strings.TrimLeft(httpDir.LeadingComments[0].Raw, "#")) != "before http" {
						t.Fatalf("save %d: http LeadingComments = %+v, want '# before http'", save, httpDir.LeadingComments)
					}
					if len(httpDir.Block.TrailingComments) != 4 {
						t.Fatalf("save %d: http TrailingComments = %+v, want 4 lines inside http", save, httpDir.Block.TrailingComments)
					}
					if len(cfg.Block.TrailingComments) != 1 || strings.TrimSpace(strings.TrimLeft(cfg.Block.TrailingComments[0].Raw, "#")) != "after http" {
						t.Fatalf("save %d: root TrailingComments = %+v, want '# after http' after http", save, cfg.Block.TrailingComments)
					}
				case "upstream":
					if len(cfg.Block.Directives) != 1 || cfg.Block.Directives[0].Name != Upstream {
						t.Fatalf("save %d: expected single upstream directive, got %d", save, len(cfg.Block.Directives))
					}
					if len(cfg.Block.Directives[0].Block.TrailingComments) != 1 {
						t.Fatalf("save %d: upstream TrailingComments = %+v, want 1 line inside upstream", save, cfg.Block.Directives[0].Block.TrailingComments)
					}
				case "custom":
					if len(cfg.Block.Directives) != 1 || cfg.Block.Directives[0].Name != "map" {
						t.Fatalf("save %d: expected single map directive, got %d", save, len(cfg.Block.Directives))
					}
					if len(cfg.Block.Directives[0].Block.TrailingComments) != 1 {
						t.Fatalf("save %d: map TrailingComments = %+v, want 1 line inside map", save, cfg.Block.Directives[0].Block.TrailingComments)
					}
				case "only comments":
					if len(cfg.Block.Directives) != 0 || len(cfg.Block.TrailingComments) != 4 {
						t.Fatalf("save %d: got %d directives and %d trailing comments, want 0 and 4", save, len(cfg.Block.Directives), len(cfg.Block.TrailingComments))
					}
				}
			}
		})
	}
}

// TestFmtCode_KeepsCommentsAtTheEnd guards trailing comments across repeated
// FmtCode calls for all block shapes and comment-only files.
func TestFmtCode_KeepsCommentsAtTheEnd(t *testing.T) {
	for _, tt := range trailingCommentCases() {
		t.Run(tt.name, func(t *testing.T) {
			want := commentTexts(tt.content)
			current := tt.content

			for pass := 1; pass <= 2; pass++ {
				var err error
				current, err = FmtCode(current)
				if err != nil {
					t.Fatalf("pass %d: FmtCode() error = %v", pass, err)
				}
				got := commentTexts(current)
				if !slices.Equal(got, want) {
					t.Fatalf("pass %d: commentTexts = %q, want %q\nconfig:\n%s", pass, got, want, current)
				}
			}
		})
	}
}

// TestFmtCode_RejectsUnexpectedBlockEnd ensures a stray closing brace is
// rejected as a syntax error rather than silently ignored.
func TestFmtCode_RejectsUnexpectedBlockEnd(t *testing.T) {
	if _, err := FmtCode("}"); err == nil {
		t.Fatal(`FmtCode("}") error = nil, want non-nil error`)
	}
}

// TestFmtCode_StillReportsUnfinishedDirective verifies that missing semicolons
// and unclosed blocks still return parse errors.
func TestFmtCode_StillReportsUnfinishedDirective(t *testing.T) {
	cases := []struct {
		name    string
		content string
	}{
		{name: "missing semicolon", content: "listen 80"},
		{name: "unclosed block", content: "server {\n    listen 80;\n"},
		{name: "missing semicolon before comment", content: "listen 80 # no semicolon"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := FmtCode(tc.content); err == nil {
				t.Fatalf("FmtCode(%q) error = nil, want non-nil error", tc.content)
			}
		})
	}
}

// saveRepeatedly saves content three times through the block editor, fails when
// a later save still changes the config, and returns the result.
func saveRepeatedly(t *testing.T, content string) string {
	t.Helper()

	first := rebuildConfig(t, content)
	second := rebuildConfig(t, first)
	if second != first {
		t.Fatalf("second save changed the config:\n%s\nwant\n%s", second, first)
	}
	if third := rebuildConfig(t, second); third != first {
		t.Fatalf("third save changed the config:\n%s\nwant\n%s", third, first)
	}
	return first
}

// TestBuildConfig_KeepsCommentsOnBraceLines guards the comments on the lines
// of the braces of a block, which belong to none of the directives in it.
func TestBuildConfig_KeepsCommentsOnBraceLines(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    string
	}{
		{
			name: "server and locations",
			content: `# above
server { # SRV
    listen 80; # LISTEN
    if ($a) { # IF
        return 403; # R
    } # IFEND
    location / { # LOC
        limit_except GET { # LIMIT
            deny all;
        } # LIMITEND
        # in location
    } # LOCEND
    location /b {
        return 204;
    } # BEND
    # in server
} # SRVEND
# after
`,
			want: `# above
# SRV
server {
    # LISTEN
    listen 80;
    if ($a) { # IF
        return 403; # R
    } # IFEND
    # LOC
    # LOCEND
    location / {
        limit_except GET { # LIMIT
            deny all;
        } # LIMITEND
        # in location
    }
    # BEND
    location /b {
        return 204;
    }
    # in server
    # SRVEND
}
# after`,
		},
		{
			name: "http root block with an upstream",
			content: `http { # HTTP
    upstream b { # UP
        server 127.0.0.1:80; # s1
    } # UPEND
    server { # SRV
        listen 80;
    }
} # HTTPEND
# after
`,
			want: `# HTTP
http {
    # UP
    upstream b {
        # s1
        server 127.0.0.1:80;
        # UPEND
    }
    # SRV
    server {
        listen 80;
    }
}
# HTTPEND
# after`,
		},
		{
			name: "stream root block",
			content: `stream { # STREAM
    upstream db { # UP
        least_conn;
        server 10.0.0.1:5432;
    } # UPEND
    server { # SRV
        listen 127.0.0.1:5432;
        proxy_pass db;
    } # SRVEND
} # STREAMEND
`,
			want: `# STREAM
stream {
    # UP
    upstream db {
        least_conn;
        server 10.0.0.1:5432;
        # UPEND
    }
    # SRV
    server {
        listen 127.0.0.1:5432;
        proxy_pass db;
        # SRVEND
    }
}
# STREAMEND`,
		},
		{
			name: "before the opening brace",
			content: `server
# SRV
{
    listen 80;
    location /
    # LOC
    {
        limit_except GET
        # LIMIT
        {
            deny all;
        }
    }
}
`,
			want: `# SRV
server {
    listen 80;
    # LOC
    location / {
        # LIMIT
        limit_except GET {
            deny all;
        }
    }
}`,
		},
		{
			name: "Lua blocks",
			content: `upstream app { # UP
    server 0.0.0.1;
    balancer_by_lua_block {
        -- pick }
        pick()
    } # BALANCEREND
} # UPEND
server { # SRV
    listen 80;
    access_by_lua_block {
        -- check }
        check("# not a comment")
    } # ACCESSEND
    location / { # LOC
        content_by_lua_block {
            ngx.say("}")
        } # CONTENTEND
    } # LOCEND
} # SRVEND
`,
			want: `# UP
upstream app {
    server 0.0.0.1;
    balancer_by_lua_block {
        -- pick }
        pick()
    } # BALANCEREND
    # UPEND
}
# SRV
server {
    listen 80;
    access_by_lua_block {
        -- check }
        check("# not a comment")
    } # ACCESSEND
    # LOC
    # LOCEND
    location / {
        content_by_lua_block {
            ngx.say("}")
        } # CONTENTEND
    }
    # SRVEND
}`,
		},
		{
			name:    "CRLF line endings",
			content: "server { # SRV\r\n    listen 80;\r\n    location / { # LOC\r\n        return 204;\r\n    } # LOCEND\r\n} # SRVEND\r\n",
			want: `# SRV
server {
    listen 80;
    # LOC
    # LOCEND
    location / {
        return 204;
    }
    # SRVEND
}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := saveRepeatedly(t, tt.content); got != tt.want {
				t.Fatalf("BuildConfig() =\n%s\nwant\n%s", got, tt.want)
			}
		})
	}
}

// TestBuildConfig_TypedStatements covers the text a user types into the block
// editor, which may end its statements itself or hold several of them.
func TestBuildConfig_TypedStatements(t *testing.T) {
	tests := []struct {
		name      string
		directive NgxDirective
		want      string
	}{
		{"several, terminated", NgxDirective{Params: "gzip on;\ngzip_types text/plain;"}, "gzip on;\n    gzip_types text/plain;"},
		{"several, last one open", NgxDirective{Params: "gzip on;\ngzip_types text/plain"}, "gzip on;\n    gzip_types text/plain;"},
		{"one, terminated", NgxDirective{Params: "gzip on;"}, "gzip on;"},
		{"one, open", NgxDirective{Params: "gzip on"}, "gzip on;"},
		{"terminated, then a comment", NgxDirective{Params: "gzip on; # why"}, "gzip on; # why"},
		{"a block", NgxDirective{Params: "if ($a) {\n return 1;\n}"}, "if ($a) {\n        return 1;\n    }"},
		{"several blocks", NgxDirective{Params: "if ($a) {\n return 1;\n}\nif ($b) {\n return 2;\n}"}, "if ($a) {\n        return 1;\n    }\n    if ($b) {\n        return 2;\n    }"},
		{"a block, then an open statement", NgxDirective{Params: "if ($a) {\n return 1;\n}\ngzip on"}, "if ($a) {\n        return 1;\n    }\n    gzip on;"},
		{"named, terminated", NgxDirective{Directive: "client_max_body_size", Params: "10m;"}, "client_max_body_size 10m;"},
		{"named, open", NgxDirective{Directive: "client_max_body_size", Params: "10m"}, "client_max_body_size 10m;"},
		{"quoted semicolon and braces", NgxDirective{Directive: "add_header", Params: `X "a; {b};"`}, `add_header X "a; {b};";`},
		{"open, then a comment", NgxDirective{Params: "gzip on # why"}, "gzip on; # why"},
		{"named, open, then a comment", NgxDirective{Directive: "index", Params: "a.html # why"}, "index a.html; # why"},
		{"escaped space at the end", NgxDirective{Directive: "index", Params: `foo\ `}, `index foo\ ;`},
		{"variable in braces", NgxDirective{Directive: "set", Params: "$target ${host}"}, "set $target ${host};"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			directives := []*NgxDirective{
				{Directive: "before", Params: "1"}, &tt.directive, {Directive: "after", Params: "2"},
			}
			want := " {\n    before 1;\n    " + tt.want + "\n    after 2;\n}"

			server, err := (&NgxConfig{Servers: []*NgxServer{{Directives: directives}}}).BuildConfig()
			if err != nil {
				t.Fatalf("server: BuildConfig() error = %v", err)
			}
			if server != "server"+want {
				t.Fatalf("server: BuildConfig() =\n%s\nwant\nserver%s", server, want)
			}

			upstream, err := (&NgxConfig{Upstreams: []*NgxUpstream{{Name: "b", Directives: directives}}}).BuildConfig()
			if err != nil {
				t.Fatalf("upstream: BuildConfig() error = %v", err)
			}
			if upstream != "upstream b"+want {
				t.Fatalf("upstream: BuildConfig() =\n%s\nwant\nupstream b%s", upstream, want)
			}
		})
	}

	for _, params := range []string{"gzip on;;", "if ($a) {\n return 1;", "}"} {
		ngxConfig := &NgxConfig{Servers: []*NgxServer{{Directives: []*NgxDirective{{Params: params}}}}}
		if built, err := ngxConfig.BuildConfig(); err == nil {
			t.Errorf("BuildConfig() with %q = %q, want an error", params, built)
		}
	}
}

// TestBuildConfig_KeepsDirectivesWithoutArguments guards directives such as
// stub_status, next to the fields Nginx UI leaves empty for the user.
func TestBuildConfig_KeepsDirectivesWithoutArguments(t *testing.T) {
	const content = `upstream b {
    ip_hash;
    server 127.0.0.1:80;
}
server {
    listen 80;
    # metrics
    stub_status;
    location /status {
        stub_status;
    }
}`
	if got := saveRepeatedly(t, content); got != content {
		t.Fatalf("BuildConfig() =\n%s\nwant\n%s", got, content)
	}

	empty := []*NgxDirective{{Directive: "listen", Params: "80"}}
	for _, name := range []string{"server_name", "root", "index", "ssl_certificate", "ssl_certificate_key"} {
		empty = append(empty, &NgxDirective{Directive: name})
	}
	built, err := (&NgxConfig{Servers: []*NgxServer{{Directives: empty}}}).BuildConfig()
	if err != nil {
		t.Fatalf("BuildConfig() error = %v", err)
	}
	if want := "server {\n    listen 80;\n}"; built != want {
		t.Fatalf("BuildConfig() =\n%s\nwant the empty fields left out:\n%s", built, want)
	}
}
