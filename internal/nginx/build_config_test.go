package nginx

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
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

// endCommentConfigs end with comments that no directive follows, like the
// nginx.conf and the default.conf that nginx ships.
var endCommentConfigs = map[string]string{
	"server": `server {
    listen 80;
    location / {
        root /usr/share/nginx/html;
        # in location
    }
    #location ~ /\.ht {
    #    deny all;
    #}
}
# after server
`,
	"http block": `http {
    server {
        listen 80;
    }
    # HTTPS server
    #server {
    #    listen 443 ssl;
    #}
}
`,
	"upstream":      "upstream app {\n    server 10.0.0.1:8080;\n    #server 10.0.0.2:8080;\n}\n",
	"custom":        "map $uri $new {\n    /a /b;\n    #/c /d;\n}\n",
	"only comments": "# first\n#server {\n#    listen 80;\n#}\n",
}

// commentTexts returns the comments of a config without markers and indentation.
func commentTexts(content string) []string {
	texts := make([]string, 0)
	for _, line := range strings.Split(content, "\n") {
		if text, ok := strings.CutPrefix(strings.TrimSpace(line), "#"); ok {
			texts = append(texts, strings.TrimSpace(text))
		}
	}
	return texts
}

// TestBuildConfig_KeepsCommentsAtTheEnd guards the comments that follow the
// last directive, which the parser hands to no directive.
func TestBuildConfig_KeepsCommentsAtTheEnd(t *testing.T) {
	for name, content := range endCommentConfigs {
		t.Run(name, func(t *testing.T) {
			want := commentTexts(content)
			for save := 1; save <= 2; save++ {
				content = rebuildConfig(t, content)
				if got := commentTexts(content); !slices.Equal(got, want) {
					t.Fatalf("save %d: BuildConfig() =\n%s\ncomments = %q, want %q", save, content, got, want)
				}
			}
		})
	}
}

// TestFmtCode_KeepsCommentsAtTheEnd does the same for the code formatter.
func TestFmtCode_KeepsCommentsAtTheEnd(t *testing.T) {
	for name, content := range endCommentConfigs {
		t.Run(name, func(t *testing.T) {
			want := commentTexts(content)
			for run := 1; run <= 2; run++ {
				formatted, err := FmtCode(content)
				if err != nil {
					t.Fatalf("FmtCode() error = %v", err)
				}
				if got := commentTexts(formatted); !slices.Equal(got, want) {
					t.Fatalf("run %d: FmtCode() =\n%s\ncomments = %q, want %q", run, formatted, got, want)
				}
				content = formatted
			}
		})
	}
}

// TestFmtCode_UnexpectedBlockEnd covers a config that ends before its content.
func TestFmtCode_UnexpectedBlockEnd(t *testing.T) {
	if formatted, err := FmtCode("}"); err != nil || formatted != "" {
		t.Fatalf("FmtCode() = %q, %v, want an empty result", formatted, err)
	}
}

// TestFmtCode_StillReportsUnfinishedDirective makes sure a directive without
// its semicolon at the end of the file stays an error.
func TestFmtCode_StillReportsUnfinishedDirective(t *testing.T) {
	for _, content := range []string{"listen 80", "server {\n    listen 80;\n", "listen 80 # no semicolon"} {
		if formatted, err := FmtCode(content); err == nil {
			t.Fatalf("FmtCode(%q) = %q, want an error", content, formatted)
		}
	}
}
