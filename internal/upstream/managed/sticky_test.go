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
		// Browsers refuse it, but it must not lock a group that has it.
		"sticky cookie srv samesite=none;",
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
		{"lifetime of zero", func(u *Upstream) { u.Sticky.Expires = "0" }, ErrInvalidStickyExpires},
		{"lifetime of zero seconds", func(u *Upstream) { u.Sticky.Expires = "0s" }, ErrInvalidStickyExpires},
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
	require.NoError(t, u.CheckSubmitted())
	u.Servers[1].Down = true
	assertCosyError(t, u.CheckSubmitted(), ErrAllServersDraining)

	// A backup server takes new clients.
	u.Servers = append(u.Servers, Server{Address: "10.0.0.3:80", Backup: true})
	require.NoError(t, u.CheckSubmitted())

	// Switching every server off stays possible, as before.
	u = stickyGroup()
	u.Servers[0].Down, u.Servers[1].Down = true, true
	require.NoError(t, u.CheckSubmitted())
}

func TestDrainSurvivesSwitchingTheServerOff(t *testing.T) {
	u := stickyGroup()
	u.Servers[0].Drain, u.Servers[0].Down = true, true
	content, err := Prepare(u)
	require.NoError(t, err)
	// nginx applies the last of the two parameters.
	assert.Contains(t, content, "    server 10.0.0.1:80 drain down;\n")

	parsed, err := Parse("app", content)
	require.NoError(t, err)
	parsed.Servers[0].Down = false
	content, err = Prepare(parsed)
	require.NoError(t, err)
	assert.Contains(t, content, "    server 10.0.0.1:80 drain;\n")
}

func TestAnOldNginxRefusesEditsButNotSwitchingAServer(t *testing.T) {
	setStickySupport(t, false)

	u := stickyGroup()
	assertCosyError(t, u.CheckSubmitted(), ErrStickyUnsupported)
	// Saving on behalf of the switch in the list skips CheckSubmitted.
	_, err := Prepare(u)
	require.NoError(t, err)

	u.Sticky = nil
	u.Servers[0].Drain = true
	assertCosyError(t, u.CheckSubmitted(), ErrStickyUnsupported)

	// A group using neither is not affected.
	u.Servers[0].Drain = false
	require.NoError(t, u.CheckSubmitted())
}
