package notification

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const userInfoPluginType = "plugin:sms"

func withUserInfoPlugin(t *testing.T) {
	t.Helper()
	withNotifierSource(t, &fakeSource{channels: []ExternalNotifierChannel{{
		Type:   userInfoPluginType,
		Fields: []ExternalNotifierField{{Key: "service_url", Secret: true}, {Key: "endpoint"}},
	}}})
}

// A user name and a password in an address can hold unescaped characters that
// end the user information for a parser. An error can then repeat the password,
// or a piece of it, without the user name.
func TestUnescapedUserInfoStaysOutOfTheLog(t *testing.T) {
	withUserInfoPlugin(t)
	fields := []struct{ notifierType, key string }{
		{"gotify", "url"}, {"wecom", "webhook_url"}, {"ntfy", "server_url"}, {"telegram", "http_proxy"},
		{"opush", "push_url"}, {"lark_custom", "domain"}, {"email", "host"},
		{userInfoPluginType, "service_url"}, {userInfoPluginType, "endpoint"},
	}
	for name, test := range map[string]struct {
		address string
		secrets []string
	}{
		"slash":                      {"https://bob:Sup3r/S3cr3t@hooks.example.com/api", []string{"Sup3r/S3cr3t", "S3cr3t", "Sup3r"}},
		"slash between words":        {"https://bob:hunter/zebra@hooks.example.com/api", []string{"hunter/zebra", "hunter", "zebra"}},
		"slash behind digits":        {"https://bob:12345/zebra@hooks.example.com/api", []string{"12345/zebra", "12345", "zebra"}},
		"question mark":              {"https://bob:Sup3r?S3cr3t@hooks.example.com/api", []string{"Sup3r?S3cr3t", "S3cr3t", "Sup3r"}},
		"number sign":                {"https://bob:Sup3r#S3cr3t@hooks.example.com/api", []string{"Sup3r#S3cr3t", "S3cr3t", "Sup3r"}},
		"at sign":                    {"https://bob:Sup3r@S3cr3t@hooks.example.com/api", []string{"Sup3r@S3cr3t", "S3cr3t", "Sup3r"}},
		"at sign and slash":          {"https://bob:Sup3r@zebra/S3cr3t@hooks.example.com/api", []string{"Sup3r@zebra/S3cr3t", "zebra/S3cr3t", "S3cr3t", "zebra"}},
		"at sign and question mark":  {"https://bob:love@paris?2024@hooks.example.com/api", []string{"love@paris?2024", "paris", "love", "2024"}},
		"at sign and short domain":   {"https://bob:love@ab.fr?2024@hooks.example.com/api", []string{"love@ab.fr?2024", "ab.fr"}},
		"token and question mark":    {"https://hunter?1@hooks.example.com/api", []string{"hunter?1", "hunter"}},
		"colon":                      {"https://bob:Sup3r:S3cr3t@hooks.example.com/api", []string{"Sup3r:S3cr3t", "S3cr3t", "Sup3r"}},
		"space":                      {"https://bob:Sup3r S3cr3t@hooks.example.com/api", []string{"Sup3r S3cr3t", "S3cr3t", "Sup3r"}},
		"backslash":                  {`https://bob:Sup3r\S3cr3t@hooks.example.com/api`, []string{`Sup3r\S3cr3t`, "S3cr3t", "Sup3r"}},
		"slash in the user name":     {"https://bo/b:hunter@hooks.example.com/api", []string{"bo/b:hunter", "hunter"}},
		"token as user name":         {"https://T0ken/S3cr3t@hooks.example.com/api", []string{"T0ken/S3cr3t", "T0ken", "S3cr3t"}},
		"token of words":             {"https://hunter/zebra@hooks.example.com/api", []string{"hunter/zebra", "hunter", "zebra"}},
		"token and password":         {"https://T0kenUser:x/oauth@hooks.example.com/api", []string{"T0kenUser", "x/oauth"}},
		"no scheme":                  {"bob:Sup3r/S3cr3t@hooks.example.com:3128", []string{"Sup3r/S3cr3t", "S3cr3t", "Sup3r"}},
		"no scheme and words":        {"bob:hunter@hooks.example.com:3128", []string{"hunter"}},
		"percent-encoded":            {"https://bob:Sup3r%2FS3cr3t@hooks.example.com/api", []string{"Sup3r%2FS3cr3t", "Sup3r/S3cr3t", "S3cr3t"}},
		"percent-encoded colon":      {"https://bob%3Ahunter@hooks.example.com/api", []string{"hunter"}},
		"percent-encoded and not":    {"https://bob:Sup3r%2F/S3cr3t@hooks.example.com/api", []string{"Sup3r%2F/S3cr3t", "Sup3r//S3cr3t", "S3cr3t"}},
		"percent-encoded at sign":    {"https://bob:hunter%40hooks.example.com/api", []string{"hunter"}},
		"several addresses":          {"https://amy:0ther/Pa55@a.example.com/x https://bob:Sup3r/S3cr3t@b.example.com/y", []string{"0ther/Pa55", "Pa55", "Sup3r/S3cr3t", "S3cr3t"}},
		"several addresses of words": {"https://amy:monkey/tiger@a.example.com/x,https://bob:hunter/zebra@b.example.com/y", []string{"monkey/tiger", "monkey", "tiger", "hunter/zebra", "hunter", "zebra"}},
		"several without a scheme":   {"amy:0ther/Pa55@a.example.com:25,bob:hunter@b.example.com:25", []string{"0ther/Pa55", "Pa55", "hunter"}},
		"scheme in the password":     {"bob:Sup3r://S3cr3t@hooks.example.com/api", []string{"Sup3r://S3cr3t", "S3cr3t", "Sup3r"}},
		"token without a scheme":     {"Sup3r@S3cr3t@hooks.example.com/api", []string{"Sup3r@S3cr3t", "S3cr3t", "Sup3r"}},
		"list of addresses":          {`["https://amy:0ther\/Pa55@a.example.com/x","https://bob:hunter/zebra@b.example.com/y"]`, []string{"0ther/Pa55", "Pa55", "hunter/zebra", "hunter", "zebra"}},
	} {
		for _, field := range fields {
			t.Run(name+"/"+field.notifierType+"/"+field.key, func(t *testing.T) {
				record := testRecord(1, field.notifierType, "", map[string]string{field.key: test.address})
				for _, secret := range test.secrets {
					for _, text := range []string{
						"407 Proxy Authentication Required: bad password " + secret,
						"dial tcp: lookup " + secret + ": no such host",
						`Post "` + test.address + `": rejected ` + secret,
					} {
						requireNoSecret(t, failureReason(record, errors.New(text)), secret)
					}
				}
			})
		}
	}
}

// An "@" behind the host is no user information, and the reasons of such an
// address must keep saying what failed.
func TestAddressWithAtSignKeepsItsReasonsReadable(t *testing.T) {
	withUserInfoPlugin(t)
	for address, reasons := range map[string][]string{
		"https://hooks.example.com/notify?to=ops@example.com": {
			"dial tcp: lookup hooks.example.com on 10.0.0.1:53: no such host", "notify failed: connection refused",
		},
		"https://hooks.example.com:8443/notify?to=ops@example.com": {
			"dial tcp: lookup hooks.example.com: i/o timeout", "dial tcp 10.0.0.1:8443: connect: connection refused",
		},
		"http://192.168.1.5:8080/send?at=10:3&to=a@b.example": {
			"dial tcp 192.168.1.5:8080: connect: connection refused",
		},
		"http://gotify:8080/message?to=ops@example.com": {"message rejected: lookup gotify: no such host"},
		"https://bob:Sup3r/S3cr3t@hooks.example.com/api": {
			"dial tcp: lookup hooks.example.com: no such host", "context deadline exceeded",
		},
		"https://hooks.example.com/x https://chat.example.org/y?to=ops@example.com": {
			"dial tcp: lookup hooks.example.com: no such host", "dial tcp: lookup chat.example.org: no such host",
		},
		"https://bob:Sup3rS3cr3t@hooks.example.com/api": {"dial tcp: lookup hooks.example.com: no such host"},
	} {
		for _, field := range []struct{ notifierType, key string }{
			{"wecom", "webhook_url"}, {userInfoPluginType, "endpoint"},
		} {
			for _, reason := range reasons {
				record := testRecord(1, field.notifierType, "", map[string]string{field.key: address})
				assert.Equal(t, reason, failureReason(record, errors.New(reason)), "%s with %s", field.notifierType, address)
			}
		}
	}
	// The text of a plugin can hold an email address.
	for _, value := range []string{"mailto:ops@example.com", "Contact: ops@example.com", "Re:you have mail at ops@example.com"} {
		record := testRecord(1, userInfoPluginType, "", map[string]string{"endpoint": value})
		const reason = "550 mail dropped by the server, contact support"
		assert.Equal(t, reason, failureReason(record, errors.New(reason)), value)
	}
}

func TestLarkCustomNotifier(t *testing.T) {
	const domain = "https://bob:Sup3r/S3cr3t@lark.example.com"
	config := map[string]string{
		"app_id": "cli_app", "app_secret": "s3cr3t-app", "open_id": "ou_1", "user_id": "u1", "union_id": "on_1",
		"email": "ops@example.com", "chat_id": "oc_1",
	}
	var requests []string
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	http.DefaultTransport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		body, _ := io.ReadAll(request.Body)
		requests = append(requests, request.Method+" "+request.URL.String()+" "+request.Header.Get("Authorization")+" "+strings.TrimSpace(string(body)))
		return &http.Response{
			StatusCode: http.StatusOK, Header: make(http.Header), Request: request,
			Body: io.NopCloser(strings.NewReader(`{"code":0,"tenant_access_token":"t-1","expire":7200}`)),
		}, nil
	})
	send := func() (string, error) {
		requests = nil
		read, write, err := os.Pipe()
		require.NoError(t, err)
		stderr := os.Stderr
		os.Stderr = write
		sendErr := testMessage().SendWithConfigContext(context.Background(), "lark_custom", "en", config)
		os.Stderr = stderr
		require.NoError(t, write.Close())
		output, err := io.ReadAll(read)
		require.NoError(t, err)
		return string(output), sendErr
	}

	output, err := send()
	require.NoError(t, err)
	assert.Empty(t, output)
	require.Len(t, requests, 6)
	assert.Equal(t, `POST https://open.larksuite.com/open-apis/auth/v3/tenant_access_token/internal  {"app_id":"cli_app","app_secret":"s3cr3t-app"}`, requests[0])
	for i, receiver := range [][2]string{{"open_id", "ou_1"}, {"user_id", "u1"}, {"union_id", "on_1"}, {"email", "ops@example.com"}, {"chat_id", "oc_1"}} {
		assert.Contains(t, requests[i+1], "POST https://open.larksuite.com/open-apis/im/v1/messages?receive_id_type="+receiver[0]+" Bearer t-1 ")
		assert.Contains(t, requests[i+1], `"receive_id":"`+receiver[1]+`"`)
		assert.Contains(t, requests[i+1], `Title`)
		assert.Contains(t, requests[i+1], `Content`)
	}

	// The secret of the app must not go to an address with a doubtful host.
	config["domain"] = domain
	output, err = send()
	require.ErrorContains(t, err, "notifier config field domain is invalid: ")
	assert.Empty(t, requests)
	assert.Empty(t, output)
	requireNoSecret(t, failureReason(testRecord(1, "lark_custom", "", config), err), "Sup3r", "S3cr3t")

	// The client library must not write an error that repeats the request to the
	// console on its own.
	delete(config, "domain")
	http.DefaultTransport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		return nil, errors.New("rejected: " + describeRequest(request))
	})
	output, err = send()
	require.ErrorContains(t, err, "send message: ")
	requireNoSecret(t, err.Error(), "s3cr3t-app", "Sup3r", "S3cr3t")
	assert.Empty(t, output)
}
