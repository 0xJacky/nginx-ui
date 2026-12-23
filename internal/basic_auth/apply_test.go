package basic_auth

import (
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const siteConfig = `server {
    listen 443 ssl;
    server_name nas.example.com; # primary

    location / {
        proxy_pass http://127.0.0.1:5000;
    }

    location ~ /.well-known/acme-challenge {
        proxy_pass http://127.0.0.1:9180;
    }
}
`

func TestApplyServerKeepsACMEChallengeOpen(t *testing.T) {
	out, err := Apply(siteConfig, []Change{{Mode: ModeFile, Slug: "staff"}})
	require.NoError(t, err)
	assert.Equal(t, `server {
    listen 443 ssl;
    server_name nas.example.com; # primary
    auth_basic "Restricted";
    auth_basic_user_file nginx-ui/auth/staff.htpasswd;

    location / {
        proxy_pass http://127.0.0.1:5000;
    }

    location ~ /.well-known/acme-challenge {
        # nginx-ui: no password for the ACME challenge
        auth_basic off;
        proxy_pass http://127.0.0.1:9180;
    }
}
`, out)

	states, err := State(out)
	require.NoError(t, err)
	assert.Equal(t, ModeFile, states[0].Mode)
	assert.Equal(t, "staff", states[0].Slug)
	assert.Equal(t, ModeInherit, states[0].Locations[0].Mode)
	assert.Equal(t, ModeACME, states[0].Locations[1].Mode)

	restored, err := Apply(out, []Change{{Mode: ModeOff}})
	require.NoError(t, err)
	assert.Equal(t, siteConfig, restored, "turning it off removes everything that was added")
}

func TestApplyLocation(t *testing.T) {
	out, err := Apply(siteConfig, []Change{{Location: ptr(0), Mode: ModeFile, Slug: "staff"}})
	require.NoError(t, err)
	assert.Contains(t, out, "    location / {\n        auth_basic \"Restricted\";\n        auth_basic_user_file nginx-ui/auth/staff.htpasswd;\n        proxy_pass")
	assert.NotContains(t, out, ACMEMarker, "the server itself is not protected")

	out, err = Apply(out, []Change{{Location: ptr(0), Mode: ModeOff}})
	require.NoError(t, err)
	assert.Contains(t, out, "    location / {\n        auth_basic off;\n        proxy_pass")

	out, err = Apply(out, []Change{{Location: ptr(0), Mode: ModeInherit}})
	require.NoError(t, err)
	assert.Equal(t, siteConfig, out)
}

func TestApplyKeepsTheRealm(t *testing.T) {
	useConfDir(t)
	content := "server {\n    auth_basic 'Staff \"only\"; $host';\n    auth_basic_user_file " + FilePath("old") + ";\n}\n"
	out, err := Apply(content, []Change{{Mode: ModeFile, Slug: "new"}})
	require.NoError(t, err)
	assert.Contains(t, out, "auth_basic 'Staff \"only\"; $host';\n")
	assert.Contains(t, out, "auth_basic_user_file nginx-ui/auth/new.htpasswd;\n")
	assert.NotContains(t, out, "old.htpasswd")
}

func TestForeignPasswordFilesStayUntouched(t *testing.T) {
	useConfDir(t)
	for name, directives := range map[string]string{
		"own file":       "auth_basic \"x\"; auth_basic_user_file /etc/nginx/.htpasswd;",
		"file only":      "auth_basic_user_file nginx-ui/auth/staff.htpasswd;",
		"realm only":     "auth_basic \"x\";",
		"variable":       "auth_basic \"x\"; auth_basic_user_file nginx-ui/auth/$host.htpasswd;",
		"off with file":  "auth_basic off; auth_basic_user_file nginx-ui/auth/staff.htpasswd;",
		"other dir":      "auth_basic \"x\"; auth_basic_user_file /srv/other/nginx-ui/auth/staff.htpasswd;",
		"nested in path": "auth_basic \"x\"; auth_basic_user_file nginx-ui/auth/staff.htpasswd.bak;",
	} {
		content := "server { listen 80; " + directives + " }\n"
		states, err := State(content)
		require.NoError(t, err, name)
		assert.Equal(t, ModeManual, states[0].Mode, name)

		_, err = Apply(content, []Change{{Mode: ModeFile, Slug: "staff"}})
		assertErrCode(t, err, ErrManualRules)
	}
}

func TestApplyRejectsInvalidChanges(t *testing.T) {
	for _, c := range []struct {
		change Change
		want   error
	}{
		{Change{Mode: ModeInherit}, ErrInvalidMode},
		{Change{Mode: "digest"}, ErrInvalidMode},
		{Change{Mode: ModeFile, Slug: "../../etc/passwd"}, ErrInvalidSlug},
		{Change{Server: 4, Mode: ModeOff}, ErrServerNotFound},
		{Change{Location: ptr(9), Mode: ModeOff}, ErrLocationNotFound},
	} {
		_, err := Apply(siteConfig, []Change{c.change})
		assertErrCode(t, err, c.want)
	}
}

func TestBasicModeMatchesTextMode(t *testing.T) {
	cfg := &nginx.NgxConfig{Servers: []*nginx.NgxServer{{
		Directives: []*nginx.NgxDirective{
			{Directive: "listen", Params: "80"},
			{Directive: "server_name", Params: "a.example.com"},
			{Directive: "root", Params: "/srv"},
		},
		Locations: []*nginx.NgxLocation{
			{Path: "/", Content: "try_files $uri =404;\n"},
			{Path: "/.well-known/acme-challenge", Content: "proxy_pass http://127.0.0.1:9180;\n"},
		},
	}}}
	server := cfg.Servers[0]

	require.NoError(t, ApplyTo(cfg, []Change{
		{Mode: ModeFile, Slug: "staff"},
		{Location: ptr(0), Mode: ModeFile, Slug: "admins"},
	}))
	names := []string{}
	for _, d := range server.Directives {
		names = append(names, d.Directive+" "+d.Params)
	}
	assert.Equal(t, []string{
		"listen 80", "server_name a.example.com", `auth_basic "Restricted"`,
		"auth_basic_user_file nginx-ui/auth/staff.htpasswd", "root /srv",
	}, names)
	assert.Equal(t, "auth_basic \"Restricted\";\nauth_basic_user_file nginx-ui/auth/admins.htpasswd;\ntry_files $uri =404;\n", server.Locations[0].Content)
	assert.Equal(t, ACMEMarker+"\nauth_basic off;\nproxy_pass http://127.0.0.1:9180;\n", server.Locations[1].Content)

	states, err := StateOf(cfg)
	require.NoError(t, err)
	assert.Equal(t, "staff", states[0].Slug)
	assert.Equal(t, "admins", states[0].Locations[0].Slug)

	require.NoError(t, ApplyTo(cfg, []Change{{Mode: ModeOff}, {Location: ptr(0), Mode: ModeInherit}}))
	assert.Len(t, server.Directives, 3)
	assert.Equal(t, "try_files $uri =404;\n", server.Locations[0].Content)
	assert.Equal(t, "proxy_pass http://127.0.0.1:9180;\n", server.Locations[1].Content)
}

// The editor sends the configuration as nginx.ParseNgxConfigByContent parsed it.
func TestBasicModeReadsParsedConfig(t *testing.T) {
	content, err := Apply(siteConfig, []Change{{Mode: ModeFile, Slug: "staff"}})
	require.NoError(t, err)
	cfg, err := nginx.ParseNgxConfigByContent(content)
	require.NoError(t, err)

	states, err := StateOf(cfg)
	require.NoError(t, err)
	assert.Equal(t, ModeFile, states[0].Mode)
	assert.Equal(t, "staff", states[0].Slug)
	assert.Equal(t, ModeACME, states[0].Locations[1].Mode)

	require.NoError(t, ApplyTo(cfg, []Change{{Mode: ModeFile, Slug: "other"}}))
	built, err := cfg.BuildConfig()
	require.NoError(t, err)
	assert.Contains(t, built, `auth_basic "Restricted";`)
	assert.Contains(t, built, "auth_basic_user_file nginx-ui/auth/other.htpasswd;")
	assert.NotContains(t, built, "staff.htpasswd")
}
