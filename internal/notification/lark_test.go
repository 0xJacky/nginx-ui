package notification

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/go-lark/lark/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	larkPathKey   = "T0PSECRETPATHKEY"
	larkAppSecret = "s3cr3t+app/key"
	larkRefusal   = ", please see https://open.larksuite.com/document/ukTMukTMukTM/ugjM14COyUjL4ITN for details"
)

// fakeLark is a local server that gets every request of the Lark notifiers,
// whatever host they are for.
type fakeLark struct {
	// requests holds the URL and the token of every request.
	requests []string
	// answer handles a request. The body was read before.
	answer func(w http.ResponseWriter, r *http.Request, body string)
	// fail makes a request end without an answer when it returns an error.
	fail func(request *http.Request) error
}

func startFakeLark(t *testing.T) *fakeLark {
	t.Helper()
	fake := &fakeLark{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		fake.answer(w, r, string(body))
	}))
	t.Cleanup(server.Close)
	address, err := url.Parse(server.URL)
	require.NoError(t, err)

	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	http.DefaultTransport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		// A real transport sends nothing for a request that was cancelled.
		if err := request.Context().Err(); err != nil {
			return nil, err
		}
		fake.requests = append(fake.requests, strings.TrimSpace(request.URL.String()+" "+request.Header.Get("Authorization")))
		if fake.fail != nil {
			if err := fake.fail(request); err != nil {
				return nil, err
			}
		}
		local := request.Clone(request.Context())
		local.URL.Scheme, local.URL.Host, local.Host = address.Scheme, address.Host, address.Host
		return original.RoundTrip(local)
	})
	return fake
}

func isTokenRequest(r *http.Request) bool {
	return strings.HasPrefix(r.URL.Path, "/open-apis/auth/")
}

// captureStderr returns what is written to the standard error output.
func captureStderr(t *testing.T, run func()) string {
	t.Helper()
	read, write, err := os.Pipe()
	require.NoError(t, err)
	original := os.Stderr
	os.Stderr = write
	func() {
		defer func() { os.Stderr = original }()
		run()
	}()
	require.NoError(t, write.Close())
	output, err := io.ReadAll(read)
	require.NoError(t, err)
	return string(output)
}

func larkChannels() map[string]map[string]string {
	return map[string]map[string]string{
		"lark": {"webhook_url": "https://open.larksuite.com/open-apis/bot/v2/hook/" + larkPathKey},
		"lark_custom": {
			"app_id": "cli_app", "app_secret": larkAppSecret, "open_id": "ou_1", "user_id": "u1", "union_id": "on_1",
			"email": "ops@example.com", "chat_id": "oc_1",
		},
	}
}

// The error of a test message is logged and shown as it is, so it must hold no
// credential when the notifier returns it.
func TestLarkFailuresHoldNoCredentials(t *testing.T) {
	action := map[string]string{"lark": "post webhook message: ", "lark_custom": "send message: "}
	for name, test := range map[string]struct {
		answer func(w http.ResponseWriter, r *http.Request, body string)
		fail   func(request *http.Request) error
		// want is the whole error, or its end when it starts with the action.
		want       string
		wantAction bool
	}{
		"refusal that repeats the request": {
			answer: func(w http.ResponseWriter, r *http.Request, body string) {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = io.WriteString(w, `{"code":19001,"msg":"rejected `+r.URL.String()+" "+url.QueryEscape(body)+`","error":{"log_id":"`+larkPathKey+`"}}`)
			},
			want: "send failed with error code 19001" + larkRefusal,
		},
		"answer that is no JSON": {
			answer: func(w http.ResponseWriter, r *http.Request, body string) {
				w.WriteHeader(http.StatusBadGateway)
				_, _ = io.WriteString(w, "<html>"+r.URL.String()+" "+body+"</html>")
			},
			want: "invalid character '<' looking for beginning of value", wantAction: true,
		},
		"answer with a field of another type": {
			answer: func(w http.ResponseWriter, r *http.Request, body string) {
				_, _ = io.WriteString(w, `{"code":"`+larkPathKey+url.QueryEscape(larkAppSecret)+`"}`)
			},
			want: "json: cannot unmarshal string into Go struct field ", wantAction: true,
		},
		"transport error": {
			fail: func(*http.Request) error { return errors.New("connection refused") },
			want: `Post "https://open.larksuite.com": connection refused`, wantAction: true,
		},
		"transport error that repeats the request": {
			fail: func(request *http.Request) error { return errors.New("rejected: " + describeRequest(request)) },
			want: `Post "https://open.larksuite.com": rejected: `, wantAction: true,
		},
		"timeout": {
			answer: func(_ http.ResponseWriter, r *http.Request, _ string) { <-r.Context().Done() },
			want:   `Post "https://open.larksuite.com": context deadline exceeded`, wantAction: true,
		},
	} {
		for notifierType, config := range larkChannels() {
			t.Run(name+"/"+notifierType, func(t *testing.T) {
				fake := startFakeLark(t)
				fake.answer, fake.fail = test.answer, test.fail
				newContext := func() context.Context {
					timeout := time.Minute
					if name == "timeout" {
						timeout = 100 * time.Millisecond
					}
					ctx, cancel := context.WithTimeout(context.Background(), timeout)
					t.Cleanup(cancel)
					return ctx
				}
				want := test.want
				if test.wantAction {
					want = action[notifierType] + want
				}
				recorder := recordLog(t)

				var err error
				output := captureStderr(t, func() {
					err = testMessage().SendWithConfigContext(newContext(), notifierType, "en", config)
				})
				require.Error(t, err)
				assert.True(t, strings.HasPrefix(err.Error(), want), "got %q", err)
				assert.Empty(t, output)
				// Nothing below the error can be printed by a caller either.
				assert.NoError(t, errors.Unwrap(err))
				requireNoSecret(t, err.Error(), larkPathKey, larkAppSecret)
				require.Len(t, fake.requests, 1)

				output = captureStderr(t, func() {
					testMessage().sendToChannel(newContext(), testRecord(3, notifierType, "Ops", config))
				})
				entry := waitForEntries(t, recorder, 1)[0]
				// The log keeps only the host of the link.
				want, _, _ = strings.Cut(want, "/document/")
				assert.Contains(t, entry, `"Ops" (ID 3) failed: `+want)
				requireNoSecret(t, output+entry, larkPathKey, larkAppSecret)
			})
		}
	}
}

// The client turns a refusal into an error that quotes the address of the
// request and the message of the service. The notifiers do not use it, and it
// must hold no credential if one ever does.
func TestLarkClientErrorHoldsNoCredentials(t *testing.T) {
	for notifierType, config := range larkChannels() {
		record := testRecord(1, notifierType, "", config)
		answer := lark.BaseResponse{Code: 19001, Msg: "bad secret " + larkAppSecret}
		if notifierType == "lark" {
			answer.Msg = "bad token " + larkPathKey
		}
		err := lark.APIError("https://open.larksuite.com/open-apis/bot/v2/hook/"+larkPathKey, answer)
		require.ErrorContains(t, err, larkPathKey)

		for _, reason := range []string{larkError(record, "send", 0, err).Error(), failureReason(record, err)} {
			assert.Contains(t, reason, "Code [19001]")
			requireNoSecret(t, reason, larkPathKey, larkAppSecret)
		}
	}
}

func TestLarkSendsNothingWithACancelledContext(t *testing.T) {
	want := map[string]string{
		"lark":        `post webhook message: Post "https://open.larksuite.com": context canceled`,
		"lark_custom": "context canceled",
	}
	for notifierType, config := range larkChannels() {
		t.Run(notifierType, func(t *testing.T) {
			fake := startFakeLark(t)
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			output := captureStderr(t, func() {
				require.EqualError(t, testMessage().SendWithConfigContext(ctx, notifierType, "en", config), want[notifierType])
			})
			assert.Empty(t, output)
			assert.Empty(t, fake.requests)
		})
	}
}

func TestLarkCustomStopsAtTheFirstRefusal(t *testing.T) {
	const messages = "https://open.larksuite.com/open-apis/im/v1/messages?receive_id_type="
	fake := startFakeLark(t)
	fake.answer = func(w http.ResponseWriter, r *http.Request, _ string) {
		answer := `{"code":0,"msg":"success"}`
		switch {
		case isTokenRequest(r):
			answer = `{"code":0,"tenant_access_token":"t-1","expire":7200}`
		case r.URL.Query().Get("receive_id_type") == "user_id":
			answer = `{"code":230001,"msg":"invalid receive_id"}`
		}
		_, _ = io.WriteString(w, answer)
	}
	output := captureStderr(t, func() {
		err := testMessage().SendWithConfigContext(context.Background(), "lark_custom", "en", larkChannels()["lark_custom"])
		require.EqualError(t, err, "send failed with error code 230001"+larkRefusal)
	})
	assert.Empty(t, output)
	require.Len(t, fake.requests, 3)
	assert.Equal(t, []string{messages + "open_id Bearer t-1", messages + "user_id Bearer t-1"}, fake.requests[1:])
}

// The client renews a token that is about to expire, for every message if need
// be. That would send the app secret again.
func TestLarkCustomAsksForOneToken(t *testing.T) {
	fake := startFakeLark(t)
	fake.answer = func(w http.ResponseWriter, _ *http.Request, _ string) {
		_, _ = io.WriteString(w, `{"code":0,"tenant_access_token":"t-1","expire":1}`)
	}
	require.NoError(t, testMessage().SendWithConfigContext(context.Background(), "lark_custom", "en", larkChannels()["lark_custom"]))
	require.Len(t, fake.requests, 6)
	for _, request := range fake.requests[1:] {
		assert.Contains(t, request, "/open-apis/im/v1/messages?")
		assert.Contains(t, request, " Bearer t-1")
	}
}

func TestLarkCustomDoesNotRenewAnEmptyToken(t *testing.T) {
	fake := startFakeLark(t)
	fake.answer = func(w http.ResponseWriter, _ *http.Request, _ string) { _, _ = io.WriteString(w, `{"code":0}`) }
	err := testMessage().SendWithConfigContext(context.Background(), "lark_custom", "en", larkChannels()["lark_custom"])
	require.ErrorContains(t, err, "send message: Tenant access token is empty")
	require.Len(t, fake.requests, 1)
}

// The token request succeeds in these cases, and the message fails.
func TestLarkCustomMessageFailuresHoldNoCredentials(t *testing.T) {
	const token = "t-g1044ghJRUKJJ5ELPKZAAAC"
	answerMessage := func(answer func(w http.ResponseWriter, r *http.Request)) func(http.ResponseWriter, *http.Request, string) {
		return func(w http.ResponseWriter, r *http.Request, _ string) {
			if isTokenRequest(r) {
				_, _ = io.WriteString(w, `{"code":0,"tenant_access_token":"`+token+`","expire":7200}`)
				return
			}
			answer(w, r)
		}
	}
	for name, test := range map[string]struct {
		answer func(w http.ResponseWriter, r *http.Request)
		fail   func(request *http.Request) error
		want   string
	}{
		"refusal": {
			answer: func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, `{"code":99991663,"msg":"`+r.Header.Get("Authorization")+`"}`)
			},
			want: "send failed with error code 99991663" + larkRefusal,
		},
		"answer that is no JSON": {
			answer: func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, "<html>"+r.Header.Get("Authorization"))
			},
			want: "send message: invalid character '<'",
		},
		"transport error that repeats the request": {
			fail: func(request *http.Request) error { return errors.New("rejected: " + describeRequest(request)) },
			want: `send message: Post "https://open.larksuite.com": rejected: `,
		},
		"timeout": {
			answer: func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() },
			want:   `send message: Post "https://open.larksuite.com": context deadline exceeded`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			fake := startFakeLark(t)
			fake.answer = answerMessage(test.answer)
			if test.fail != nil {
				fake.fail = func(request *http.Request) error {
					if strings.HasPrefix(request.URL.Path, "/open-apis/auth/") {
						return nil
					}
					return test.fail(request)
				}
			}
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			var err error
			output := captureStderr(t, func() {
				err = testMessage().SendWithConfigContext(ctx, "lark_custom", "en", larkChannels()["lark_custom"])
			})
			require.Error(t, err)
			assert.True(t, strings.HasPrefix(err.Error(), test.want), "got %q", err)
			requireNoSecret(t, output+err.Error(), larkAppSecret, token)
			assert.Empty(t, output)
			require.Len(t, fake.requests, 2)
		})
	}
}
