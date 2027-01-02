package redact

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestIPv6AddressHosts(t *testing.T) {
	hosts := addressHosts("https://[2001:db8:85a3::1]:8443/hook")
	require.Contains(t, hosts, "[2001:db8:85a3::1]:8443")
	require.Contains(t, hosts, "[2001:db8:85a3::1]")
	require.Contains(t, hosts, "2001:db8:85a3::1")
	require.NotContains(t, hosts, "[2001")

	loopbackHosts := addressHosts("http://[::1]:8080/api")
	require.Contains(t, loopbackHosts, "[::1]:8080")
	require.Contains(t, loopbackHosts, "[::1]")
	require.NotContains(t, loopbackHosts, "[")
}

func TestIPv6AddressSecretsKeepHostReadable(t *testing.T) {
	fields := []Field{{Key: "endpoint"}}

	t.Run("email in path preserves IPv6 host and port in error message", func(t *testing.T) {
		secrets := OfConfig(fields, map[string]string{
			"endpoint": "https://[2001:db8:85a3::1]:8443/users/ops@example.com",
		})
		const errText = "dial tcp [2001:db8:85a3::1]:8443: connect: connection refused"
		require.Equal(t, errText, secrets.Text(errText, hidden, 1000))
	})

	t.Run("email in query preserves IPv6 host and port in error message", func(t *testing.T) {
		secrets := OfConfig(fields, map[string]string{
			"endpoint": "https://[2001:db8:85a3::1]:8443/notify?email=ops@example.com",
		})
		const errText = "dial tcp [2001:db8:85a3::1]:8443: connect: connection refused"
		require.Equal(t, errText, secrets.Text(errText, hidden, 1000))
	})

	t.Run("credentials in IPv6 URL are still redacted while keeping host", func(t *testing.T) {
		secrets := OfConfig(fields, map[string]string{
			"endpoint": "https://me:pa55word@[2001:db8:85a3::1]:8443/hook",
		})
		require.Equal(
			t,
			`Get "https://[2001:db8:85a3::1]:8443": 403`,
			secrets.Text(`Get "https://me:pa55word@[2001:db8:85a3::1]:8443/hook": 403`, hidden, 1000),
		)
	})

	t.Run("non-host scheme IPv6 address records full host instead of truncated bracket fragment", func(t *testing.T) {
		secrets := addressSecrets("custom://[2001:db8:85a3::1]:8443/tok3nSecret")
		require.Contains(t, secrets, "[2001:db8:85a3::1]:8443")
		require.Contains(t, secrets, "[2001:db8:85a3::1]")
		require.Contains(t, secrets, "2001:db8:85a3::1")
		require.NotContains(t, secrets, "[2001")
	})

	t.Run("multiple addresses list preserves IPv6 host while redacting credentials", func(t *testing.T) {
		var secrets Secrets
		secrets.Add(Value{
			Key:       "endpoints",
			Text:      "https://[2001:db8:85a3::1]:8443/users/ops@example.com, https://me:pa55word@[2001:db8::2]:8080/hook",
			IsAddress: true,
			ShowsHost: true,
		})
		const errText = "dial tcp [2001:db8:85a3::1]:8443: refused, bad pa55word"
		require.Equal(t, "dial tcp [2001:db8:85a3::1]:8443: refused, bad "+redacted, secrets.Text(errText, hidden, 1000))
	})

	t.Run("unbracketed host with multiple colons before @ still redacts password", func(t *testing.T) {
		secrets := OfConfig(fields, map[string]string{
			"endpoint": "https://mail.example.com:1234/ab:cdefgh@example.com/hook",
		})
		require.Equal(
			t,
			"refused "+redacted,
			secrets.Text("refused 1234/ab:cdefgh", hidden, 1000),
		)
	})
}
