package access_list

import (
	"strings"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestApplyListFollowsBlocklistInclude checks that a server level access list
// include goes after a blocklist include. Nginx stops at the first matching
// allow or deny rule, so an access list in front would end with "allow all"
// or "deny all" before any blocklist rule is reached.
func TestApplyListFollowsBlocklistInclude(t *testing.T) {
	cases := map[string]struct{ src, want string }{
		"after server_name": {
			src:  "server {\n    listen 80;\n    server_name a.test;\n    include blocklists/5.conf;\n}\n",
			want: "server {\n    listen 80;\n    server_name a.test;\n    include blocklists/5.conf;\n    include nginx-ui/access/office.conf;\n}\n",
		},
		"several blocklists": {
			src:  "server {\n    include blocklists/3.conf;\n    server_name a.test;\n    include snippets/x.conf;\n    include /etc/nginx/blocklists/5.conf;\n}\n",
			want: "server {\n    include blocklists/3.conf;\n    server_name a.test;\n    include snippets/x.conf;\n    include /etc/nginx/blocklists/5.conf;\n    include nginx-ui/access/office.conf;\n}\n",
		},
		"blocklist before server_name": {
			src:  "server {\n    include blocklists/5.conf;\n    server_name a.test;\n    include snippets/x.conf;\n}\n",
			want: "server {\n    include blocklists/5.conf;\n    server_name a.test;\n    include nginx-ui/access/office.conf;\n    include snippets/x.conf;\n}\n",
		},
		"crlf": {
			src:  "server {\r\n    server_name a.test;\r\n    include blocklists/5.conf;\r\n}\r\n",
			want: "server {\r\n    server_name a.test;\r\n    include blocklists/5.conf;\r\n    include nginx-ui/access/office.conf;\r\n}\r\n",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			out, err := Apply(tc.src, []Change{{Server: 0, Mode: ModeList, Slug: "office"}})
			require.NoError(t, err)
			assert.Equal(t, tc.want, out)

			back, err := Apply(out, []Change{{Server: 0, Mode: ModePublic}})
			require.NoError(t, err)
			assert.Equal(t, tc.src, back)
		})
	}
}

func TestApplyListWithoutBlocklistStaysAfterServerName(t *testing.T) {
	src := "server {\n    listen 80;\n    server_name a.test;\n    include snippets/x.conf;\n}\n"
	out, err := Apply(src, []Change{{Server: 0, Mode: ModeList, Slug: "office"}})
	require.NoError(t, err)
	assert.Equal(t, "server {\n    listen 80;\n    server_name a.test;\n    include nginx-ui/access/office.conf;\n    include snippets/x.conf;\n}\n", out)
}

func TestApplyLocationFollowsBlocklistInclude(t *testing.T) {
	src := "server {\n    server_name a.test;\n    location /admin {\n        include blocklists/5.conf;\n        proxy_pass http://127.0.0.1:8080;\n    }\n}\n"
	loc := 0
	out, err := Apply(src, []Change{{Server: 0, Location: &loc, Mode: ModeList, Slug: "office"}})
	require.NoError(t, err)
	assert.Equal(t, "server {\n    server_name a.test;\n    location /admin {\n        include blocklists/5.conf;\n        include nginx-ui/access/office.conf;\n        proxy_pass http://127.0.0.1:8080;\n    }\n}\n", out)
}

func TestApplyToListFollowsBlocklistInclude(t *testing.T) {
	cfg, err := nginx.ParseNgxConfigByContent("server {\n    listen 80;\n    server_name a.test;\n    include blocklists/5.conf;\n    location /admin {\n        include blocklists/5.conf;\n        proxy_pass http://127.0.0.1:8080;\n    }\n}\n")
	require.NoError(t, err)
	loc := 0
	require.NoError(t, ApplyTo(cfg, []Change{
		{Server: 0, Mode: ModeList, Slug: "office"},
		{Server: 0, Location: &loc, Mode: ModeList, Slug: "office"},
	}))

	var includes []string
	for _, d := range cfg.Servers[0].Directives {
		if d.Directive == "include" {
			includes = append(includes, d.Params)
		}
	}
	assert.Equal(t, []string{"blocklists/5.conf", "nginx-ui/access/office.conf"}, includes)

	location := cfg.Servers[0].Locations[0].Content
	assert.Less(t, indexOf(t, location, "blocklists/5.conf"), indexOf(t, location, "nginx-ui/access/office.conf"), location)
}

func TestIsBlocklistInclude(t *testing.T) {
	assert.True(t, isBlocklistInclude("blocklists/5.conf"))
	assert.True(t, isBlocklistInclude("/etc/nginx/blocklists/12.conf"))
	assert.True(t, isBlocklistInclude(`C:\nginx\conf\blocklists\7.conf`))
	assert.False(t, isBlocklistInclude("blocklists/x.conf"))
	assert.False(t, isBlocklistInclude("snippets/blocklists.conf"))
	assert.False(t, isBlocklistInclude("nginx-ui/access/office.conf"))
}

func indexOf(t *testing.T, s, sub string) int {
	t.Helper()
	i := strings.Index(s, sub)
	require.GreaterOrEqual(t, i, 0, "%q not found in %q", sub, s)
	return i
}
