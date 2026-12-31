package notification

import (
	"context"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	larkDefaultHost = "https://open.larksuite.com"
	larkTokenPath   = "/open-apis/auth/v3/tenant_access_token/internal"
	larkMessagePath = "/open-apis/im/v1/messages?receive_id_type="
)

// larkDelivery is what the fake server got from a Lark Custom notifier.
type larkDelivery struct {
	// urls holds the address of every request, receivers the type and the ID of
	// the receiver of every message.
	urls, receivers []string
}

// sendLarkCustom sends a test message through a local server that accepts
// everything.
func sendLarkCustom(t *testing.T, config map[string]string) (larkDelivery, error) {
	t.Helper()
	var delivery larkDelivery
	fake := startFakeLark(t)
	fake.answer = func(w http.ResponseWriter, r *http.Request, body string) {
		if !isTokenRequest(r) {
			var message struct {
				ReceiveID string `json:"receive_id"`
			}
			assert.NoError(t, json.Unmarshal([]byte(body), &message))
			delivery.receivers = append(delivery.receivers, r.URL.Query().Get("receive_id_type")+"="+message.ReceiveID)
		}
		_, _ = io.WriteString(w, `{"code":0,"tenant_access_token":"t-1","expire":7200}`)
	}
	full := map[string]string{"app_id": "cli_app", "app_secret": larkAppSecret}
	maps.Copy(full, config)
	err := SendTestMessageContext(context.Background(), "lark_custom", "en", full)
	for _, request := range fake.requests {
		address, _, _ := strings.Cut(request, " ")
		delivery.urls = append(delivery.urls, address)
	}
	return delivery, err
}

func TestLarkCustomSendsOnlyToTheReceiversThatAreSet(t *testing.T) {
	for name, test := range map[string]struct {
		config map[string]string
		want   []string
	}{
		"open ID":  {map[string]string{"open_id": "ou_1"}, []string{"open_id=ou_1"}},
		"user ID":  {map[string]string{"user_id": "u1"}, []string{"user_id=u1"}},
		"union ID": {map[string]string{"union_id": "on_1"}, []string{"union_id=on_1"}},
		"email":    {map[string]string{"email": "ops@example.com"}, []string{"email=ops@example.com"}},
		"chat ID":  {map[string]string{"chat_id": "oc_1"}, []string{"chat_id=oc_1"}},
		"empty fields of the form": {
			map[string]string{"domain": "", "open_id": "", "user_id": "", "union_id": "", "email": "", "chat_id": "oc_1"},
			[]string{"chat_id=oc_1"},
		},
		"several": {
			map[string]string{"chat_id": "oc_1", "email": "ops@example.com", "user_id": "u1"},
			[]string{"user_id=u1", "email=ops@example.com", "chat_id=oc_1"},
		},
		"all": {
			map[string]string{"open_id": "ou_1", "user_id": "u1", "union_id": "on_1", "email": "ops@example.com", "chat_id": "oc_1"},
			[]string{"open_id=ou_1", "user_id=u1", "union_id=on_1", "email=ops@example.com", "chat_id=oc_1"},
		},
		"spaces": {
			map[string]string{"open_id": "  ", "user_id": "\t", "union_id": " on_1\n", "chat_id": "\n"},
			[]string{"union_id=on_1"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			delivery, err := sendLarkCustom(t, test.config)
			require.NoError(t, err)
			assert.Equal(t, test.want, delivery.receivers)
			require.Len(t, delivery.urls, len(test.want)+1)
			assert.Equal(t, larkDefaultHost+larkTokenPath, delivery.urls[0])
			for _, address := range delivery.urls[1:] {
				assert.Contains(t, address, larkDefaultHost+larkMessagePath)
			}
		})
	}
}

func TestLarkCustomDomainSelectsTheServiceOfEveryRequest(t *testing.T) {
	for domain, want := range map[string]string{
		"":                               larkDefaultHost,
		" \t":                            larkDefaultHost,
		"https://open.larksuite.com":     larkDefaultHost,
		"https://open.feishu.cn":         "https://open.feishu.cn",
		"https://open.feishu.cn/":        "https://open.feishu.cn",
		" https://open.feishu.cn// ":     "https://open.feishu.cn",
		"open.feishu.cn":                 "https://open.feishu.cn",
		"open.feishu.cn/":                "https://open.feishu.cn",
		"HTTPS://open.feishu.cn":         "https://open.feishu.cn",
		"http://lark.internal:8080":      "http://lark.internal:8080",
		"lark.internal:8080":             "https://lark.internal:8080",
		"http://lark:8080":               "http://lark:8080",
		"http://192.168.1.5":             "http://192.168.1.5",
		"http://[fd00::5]:8080/":         "http://[fd00::5]:8080",
		"https://proxy.example.com/lark": "https://proxy.example.com/lark",
	} {
		t.Run(domain, func(t *testing.T) {
			delivery, err := sendLarkCustom(t, map[string]string{"domain": domain, "email": "ops@example.com", "chat_id": "oc_1"})
			require.NoError(t, err)
			assert.Equal(t, []string{want + larkTokenPath, want + larkMessagePath + "email", want + larkMessagePath + "chat_id"}, delivery.urls)
			// The domain is no receiver.
			assert.Equal(t, []string{"email=ops@example.com", "chat_id=oc_1"}, delivery.receivers)
		})
	}
}

// The app secret is sent to the domain, so nothing may be sent when it is not
// clear which service that is.
func TestLarkCustomRejectsAnInvalidDomainBeforeAnyRequest(t *testing.T) {
	for _, domain := range []string{
		"feishu", "lark", "https://bob/S3cretDomain@open.feishu.cn", "https://open.feishu.cn:0", "http://[fe80::1%25en0]:8080", "feishu app", "ftp://open.feishu.cn", "https://", "https:///x", "://open.feishu.cn", "https:open.feishu.cn", "/open.feishu.cn",
		"https://open.feishu.cn?key=S3cretDomain", "https://open.feishu.cn#S3cretDomain", "https://open.feishu.cn?",
		"https://bob:S3cretDomain@open.feishu.cn", "https://bob:Sup3r/S3cretDomain@open.feishu.cn", "bob:S3cretDomain@open.feishu.cn",
		"https://open.feishu.cn,https://open.larksuite.com", "https://open feishu.cn", "https://open.feishu.cn:port",
		"https://open.feishu.cn:99999", "https://open.feishu.cn:", "https://-", "https://..", "feishu\x00.cn", `https://open.feishu.cn\x`,
		"https://open.feishu.cn/%zz", "https://open.feishu.cn/a b",
	} {
		t.Run(domain, func(t *testing.T) {
			delivery, err := sendLarkCustom(t, map[string]string{"domain": domain, "open_id": "ou_1"})
			require.ErrorContains(t, err, "notifier config field domain is invalid: ")
			assert.Empty(t, delivery.urls)
			requireNoSecret(t, err.Error(), "S3cretDomain", larkAppSecret)
		})
	}
}

func TestLarkCustomWithoutAReceiverSendsNothing(t *testing.T) {
	for name, config := range map[string]map[string]string{
		"nothing":     {},
		"only spaces": {"open_id": " ", "user_id": "\t", "union_id": "\n", "email": "  ", "chat_id": " "},
		"only domain": {"domain": "https://open.feishu.cn"},
	} {
		t.Run(name, func(t *testing.T) {
			delivery, err := sendLarkCustom(t, config)
			require.ErrorContains(t, err, "Open ID, User ID, Union ID, Email or Chat ID")
			assert.Empty(t, delivery.urls)
		})
	}
}

// A proxy in front of a service answers without the code of Lark.
func TestLarkCustomReportsTheStatusOfAProxy(t *testing.T) {
	for _, body := range []string{`{"message":"forbidden"}`, "<html>forbidden</html>", ""} {
		for _, isTokenRefused := range []bool{true, false} {
			fake := startFakeLark(t)
			fake.answer = func(w http.ResponseWriter, r *http.Request, _ string) {
				if isTokenRequest(r) && !isTokenRefused {
					_, _ = io.WriteString(w, `{"code":0,"tenant_access_token":"t-1","expire":7200}`)
					return
				}
				w.WriteHeader(http.StatusForbidden)
				_, _ = io.WriteString(w, body)
			}
			err := SendTestMessageContext(context.Background(), "lark_custom", "en", map[string]string{
				"app_id": "cli_app", "app_secret": larkAppSecret, "open_id": "ou_1",
			})
			require.EqualError(t, err, "send message: the service answered with status code 403")
		}
	}
}

func TestLarkCustomFailureNamesTheHostOfTheDomain(t *testing.T) {
	fake := startFakeLark(t)
	fake.fail = func(request *http.Request) error { return &url.Error{Op: "dial", URL: request.URL.Host, Err: io.EOF} }
	err := SendTestMessageContext(context.Background(), "lark_custom", "en", map[string]string{
		"app_id": "cli_app", "app_secret": larkAppSecret, "open_id": "ou_1", "domain": "https://lark.example.com/base/T0PSECRETPATHKEY",
	})
	require.ErrorContains(t, err, "https://lark.example.com")
	requireNoSecret(t, err.Error(), larkAppSecret, larkPathKey)
}
