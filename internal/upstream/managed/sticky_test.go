package managed

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func setStickySupport(t *testing.T, supported bool) {
	t.Helper()
	original := supportsSticky
	supportsSticky = func() bool { return supported }
	t.Cleanup(func() { supportsSticky = original })
}

func stickyGroup() *Upstream {
	return &Upstream{
		Name:    "app",
		Servers: []Server{{Address: "10.0.0.1:80"}, {Address: "10.0.0.2:80"}},
		Sticky:  &Sticky{Cookie: "srv_id", Path: "/", HTTPOnly: true, SameSite: SameSiteLax},
	}
}

func TestStickyIsRenderedAfterEveryBalancingMethod(t *testing.T) {
	setStickySupport(t, true)

	u := stickyGroup()
	u.Method = MethodLeastConn
	u.Keepalive = 8
	content, err := Prepare(u)
	require.NoError(t, err)
	assert.Contains(t, content, "upstream app {\n"+
		"    least_conn;\n"+
		"    server 10.0.0.1:80;\n"+
		"    server 10.0.0.2:80;\n"+
		"    keepalive 8;\n"+
		"    sticky cookie srv_id httponly samesite=lax path=/;\n"+
		"}\n")

	// A method the form has no field for lives in the additional directives.
	u = stickyGroup()
	u.ExtraDirectives = "random two least_conn"
	content, err = Prepare(u)
	require.NoError(t, err)
	assert.Contains(t, content, "    random two least_conn;\n    sticky cookie srv_id")
}

func TestStickyRoundTrip(t *testing.T) {
	setStickySupport(t, true)

	u := stickyGroup()
	u.Sticky = &Sticky{Cookie: "srv", Expires: "1h30m", Domain: ".example.com", Path: "/app",
		HTTPOnly: true, Secure: true, SameSite: SameSiteNone}
	u.Servers[1].Drain = true
	content, err := Prepare(u)
	require.NoError(t, err)
	assert.Contains(t, content, "    server 10.0.0.2:80 drain;\n")

	parsed, err := Parse("app", content)
	require.NoError(t, err)
	assert.Equal(t, u.Sticky, parsed.Sticky)
	assert.True(t, parsed.Servers[1].Drain)
	assert.Empty(t, parsed.Servers[1].Params)
	assert.Empty(t, parsed.ExtraDirectives)

	again, err := Prepare(parsed)
	require.NoError(t, err)
	assert.Equal(t, content, again)
}

func TestStickyFormsWithoutFieldsAreKeptVerbatim(t *testing.T) {
	setStickySupport(t, true)

	for _, directive := range []string{
		"sticky route $route_cookie $route_uri;",
		"sticky learn create=$upstream_cookie_a lookup=$cookie_a zone=c:1m;",
		"sticky cookie srv samesite=$samesite;",
		"sticky cookie srv expires=;",
		"sticky cookie srv future_flag;",
	} {
		content := "upstream app {\n    server 10.0.0.1:80;\n    " + directive + "\n}\n"
		u, err := Parse("app", content)
		require.NoError(t, err, directive)
		assert.Nil(t, u.Sticky, directive)
		assert.Equal(t, directive, u.ExtraDirectives)

		rendered, err := Prepare(u)
		require.NoError(t, err, directive)
		assert.Contains(t, rendered, "    "+directive+"\n")
	}
}

func TestParseMovesAMisplacedStickyBehindTheMethod(t *testing.T) {
	setStickySupport(t, true)

	u, err := Parse("app", "upstream app {\n    sticky cookie srv;\n    least_conn;\n    server 10.0.0.1:80;\n}\n")
	require.NoError(t, err)
	content, err := Prepare(u)
	require.NoError(t, err)
	assert.Contains(t, content, "{\n    least_conn;\n    server 10.0.0.1:80;\n    sticky cookie srv;\n}\n")
}

func TestStickyValidation(t *testing.T) {
	setStickySupport(t, true)

	cases := []struct {
		name   string
		change func(u *Upstream)
		want   error
	}{
		{"empty cookie name", func(u *Upstream) { u.Sticky.Cookie = " " }, ErrInvalidStickyCookie},
		{"cookie name with a semicolon", func(u *Upstream) { u.Sticky.Cookie = "a;b" }, ErrInvalidStickyCookie},
		{"cookie name as a variable", func(u *Upstream) { u.Sticky.Cookie = "$a" }, ErrInvalidStickyCookie},
		{"lifetime", func(u *Upstream) { u.Sticky.Expires = "soon" }, ErrInvalidStickyExpires},
		{"domain", func(u *Upstream) { u.Sticky.Domain = "a b" }, ErrInvalidStickyDomain},
		{"relative path", func(u *Upstream) { u.Sticky.Path = "app" }, ErrInvalidStickyPath},
		{"path breaking out", func(u *Upstream) { u.Sticky.Path = "/;}" }, ErrInvalidStickyPath},
		{"samesite", func(u *Upstream) { u.Sticky.SameSite = "maybe" }, ErrInvalidStickySameSite},
		{"none without secure", func(u *Upstream) { u.Sticky.SameSite = "None" }, ErrStickySameSiteNone},
		{"second directive", func(u *Upstream) { u.ExtraDirectives = "keepalive_timeout 5s\n sticky route $a;" }, ErrStickyInExtraDirectives},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			u := stickyGroup()
			tc.change(u)
			_, err := Prepare(u)
			assertCosyError(t, err, tc.want)
		})
	}
}

func TestDrainKeepsAServerForNewClients(t *testing.T) {
	setStickySupport(t, true)

	u := stickyGroup()
	u.Servers[0].Drain = true
	u.Servers[1].Down = true
	_, err := Prepare(u)
	assertCosyError(t, err, ErrAllServersDraining)

	// A backup server takes new clients.
	u.Servers = append(u.Servers, Server{Address: "10.0.0.3:80", Backup: true})
	_, err = Prepare(u)
	require.NoError(t, err)

	// Switching every server off stays possible, as before.
	u = stickyGroup()
	u.Servers[0].Down, u.Servers[1].Down = true, true
	_, err = Prepare(u)
	require.NoError(t, err)
}

func TestDownWinsOverDrain(t *testing.T) {
	setStickySupport(t, true)

	u := stickyGroup()
	u.Servers[0].Down, u.Servers[0].Drain = true, true
	content, err := Prepare(u)
	require.NoError(t, err)
	assert.Contains(t, content, "    server 10.0.0.1:80 down;\n")
	assert.False(t, u.Servers[0].Drain)
}

func TestStickyAndDrainNeedARecentNginx(t *testing.T) {
	setStickySupport(t, false)

	_, err := Prepare(stickyGroup())
	assertCosyError(t, err, ErrStickyUnsupported)

	u := stickyGroup()
	u.Sticky = nil
	u.Servers[0].Drain = true
	_, err = Prepare(u)
	assertCosyError(t, err, ErrStickyUnsupported)

	// A group using neither is not affected.
	u.Servers[0].Drain = false
	_, err = Prepare(u)
	require.NoError(t, err)
}
