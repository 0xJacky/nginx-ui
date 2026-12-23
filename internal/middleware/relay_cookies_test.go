package middleware_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"net/textproto"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/middleware"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"
)

const nodeBindingCookie = forwardedBindingCookie + "=set-by-the-node; Path=/; HttpOnly; SameSite=Lax"

// TestClusterProxyKeepsNodeCookiesFromTheBrowser relays every kind of answer
// that can carry a cookie of the node. The node uses the names of the
// controller's own cookies, so none may reach the browser.
func TestClusterProxyKeepsNodeCookiesFromTheBrowser(t *testing.T) {
	f := setupProxyCredentialFixture(t, func(*recordingChild) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			w.Header().Add("Set-Cookie", nodeBindingCookie)
			w.Header().Add("Set-Cookie", "other=1")
			w.Header().Set("Clear-Site-Data", `"cookies"`)
			w.Header().Set("X-Node-Answer", "yes")
			mode := req.URL.Query().Get("mode")
			if middleware.IsWebSocketUpgrade(req) {
				if mode == "refuse" {
					http.Error(w, "refused", http.StatusForbidden)
					return
				}
				conn, err := forwardedUpgrader.Upgrade(w, req, w.Header())
				if err == nil {
					_ = conn.Close()
				}
				return
			}
			switch mode {
			case "error":
				http.Error(w, "broken", http.StatusInternalServerError)
			case "forbidden":
				http.Error(w, "refused", http.StatusForbidden)
			case "redirect":
				w.Header().Set("Location", "/api/analytic/init")
				w.WriteHeader(http.StatusFound)
			case "interim":
				w.Header().Set("Link", "</a.css>; rel=preload")
				w.WriteHeader(http.StatusEarlyHints)
				_, _ = io.WriteString(w, "body")
			case "stream":
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = io.WriteString(w, "bo")
				w.(http.Flusher).Flush()
				_, _ = io.WriteString(w, "dy")
			case "trailers":
				w.Header().Set("Trailer", "Set-Cookie, X-Announced")
				_, _ = io.WriteString(w, "body")
				w.(http.Flusher).Flush()
				w.Header().Set("X-Announced", "1")
				w.Header().Set("Set-Cookie", nodeBindingCookie)
			case "late trailers":
				_, _ = io.WriteString(w, "body")
				w.(http.Flusher).Flush()
				w.Header().Set(http.TrailerPrefix+"X-Late", "1")
				w.Header().Set(http.TrailerPrefix+"Set-Cookie", nodeBindingCookie)
			default:
				_, _ = io.WriteString(w, "body")
			}
		})
	})

	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for _, nodeID := range []uint64{f.pairedNodeID, f.legacyNodeID} {
		for _, path := range []string{"/api/analytic/init", "/api/plugins/demo/http/feed"} {
			for mode, status := range map[string]int{
				"":              http.StatusOK,
				"error":         http.StatusInternalServerError,
				"forbidden":     http.StatusServiceUnavailable,
				"redirect":      http.StatusFound,
				"interim":       http.StatusOK,
				"stream":        http.StatusOK,
				"trailers":      http.StatusOK,
				"late trailers": http.StatusOK,
			} {
				t.Run(strconv.FormatUint(nodeID, 10)+path+" "+mode, func(t *testing.T) {
					ctx := httptrace.WithClientTrace(t.Context(), &httptrace.ClientTrace{
						Got1xxResponse: func(_ int, header textproto.MIMEHeader) error {
							require.Empty(t, header.Values("Set-Cookie"))
							return nil
						},
					})
					req, err := http.NewRequestWithContext(ctx, http.MethodGet,
						f.server.URL+path+"?"+url.Values{"mode": {mode}}.Encode(), nil)
					require.NoError(t, err)
					req.Header.Set("Authorization", f.jwt)
					req.Header.Set("X-Node-ID", strconv.FormatUint(nodeID, 10))
					res, err := client.Do(req)
					require.NoError(t, err)
					defer res.Body.Close()
					body, err := io.ReadAll(res.Body)
					require.NoError(t, err)

					require.Equal(t, status, res.StatusCode, string(body))
					require.Equal(t, "yes", res.Header.Get("X-Node-Answer"), "other headers stay")
					require.Empty(t, res.Header.Values("Set-Cookie"))
					require.Empty(t, res.Header.Values("Clear-Site-Data"))
					require.NotContains(t, res.Trailer, "Set-Cookie")
					switch mode {
					case "trailers":
						require.Equal(t, "1", res.Trailer.Get("X-Announced"), "other trailers stay")
					case "late trailers":
						require.Equal(t, "1", res.Trailer.Get("X-Late"), "other trailers stay")
					}
					if status == http.StatusOK {
						require.Equal(t, "body", string(body))
					}
				})
			}
		}

		for _, path := range []string{"/api/analytic", "/api/nginx_log", "/api/plugins/demo/http/feed"} {
			for mode, status := range map[string]int{
				"accept": http.StatusSwitchingProtocols,
				"refuse": http.StatusForbidden,
			} {
				t.Run(strconv.FormatUint(nodeID, 10)+path+" websocket "+mode, func(t *testing.T) {
					query := url.Values{
						"mode": {mode}, "token": {f.shortToken}, "x_node_id": {strconv.FormatUint(nodeID, 10)},
					}
					conn, res, err := websocket.DefaultDialer.Dial(
						"ws"+strings.TrimPrefix(f.server.URL, "http")+path+"?"+query.Encode(),
						http.Header{"Origin": {f.server.URL}, "Cookie": {f.cookie}})
					require.NotNil(t, res, err)
					if conn != nil {
						defer conn.Close()
					}
					require.Equal(t, status, res.StatusCode)
					require.Equal(t, "yes", res.Header.Get("X-Node-Answer"), "other headers stay")
					require.Empty(t, res.Header.Values("Set-Cookie"))
					require.Empty(t, res.Header.Values("Clear-Site-Data"))
				})
			}
		}
	}
}

func TestPluginCookieAllowed(t *testing.T) {
	for setCookie, allowed := range map[string]bool{
		"theme=dark; Path=/":                               true,
		"theme=":                                           true,
		"theme=_nginx_ui_secure_session_http=x":            true,
		"my_nginx_ui_secure_session=x":                     true,
		"_nginx_ui_secure_session=x; Secure":               false,
		"_nginx_ui_secure_session_http=x":                  false,
		" \t_nginx_ui_secure_session_http \t=x; Path=/api": false,
		"\r\n_nginx_ui_secure_session_http=x":              false,
		"_nginx_ui_secure_session_http=; Max-Age=0":        false,
		"oidc_state=x":                                     false,
		"casdoor_state=x":                                  false,
		"secure_session_id=x":                              false,
		// Stored without a name and sent back as "name=value".
		"=_nginx_ui_secure_session_http=x":    false,
		"_nginx_ui_secure_session_http":       false,
		"_nginx_ui_secure_session_http\x00=x": false,
		"":                                    false,
	} {
		require.Equal(t, allowed, middleware.PluginCookieAllowed(setCookie), "%q", setCookie)
	}
}

func TestFilterCookieHeadersIgnoresTheCasingOfTheKey(t *testing.T) {
	header := http.Header{
		"set-cookie":                      {"oidc_state=x", "theme=dark"},
		http.TrailerPrefix + "SET-COOKIE": {"oidc_state=x"},
		"clear-site-data":                 {`"cookies"`},
		"X-Other":                         {"oidc_state=x"},
	}
	middleware.FilterCookieHeaders(header, middleware.PluginCookieAllowed)
	require.Equal(t, http.Header{"set-cookie": {"theme=dark"}, "X-Other": {"oidc_state=x"}}, header)
	middleware.FilterCookieHeaders(nil, middleware.NoCookieAllowed)
}

// TestClusterProxyKeepsControllerCookies checks that a cookie the controller
// itself set for a relayed request still reaches the browser.
func TestClusterProxyKeepsControllerCookies(t *testing.T) {
	f := setupProxyCredentialFixture(t, func(*recordingChild) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Set-Cookie", nodeBindingCookie)
		})
	})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Set-Cookie", forwardedBindingCookie+"=set-by-the-controller")
		f.controller.ServeHTTP(w, req)
	}))
	t.Cleanup(server.Close)

	req, err := http.NewRequest(http.MethodGet, server.URL+"/api/analytic/init", nil)
	require.NoError(t, err)
	req.Header.Set("Authorization", f.jwt)
	req.Header.Set("X-Node-ID", strconv.FormatUint(f.pairedNodeID, 10))
	res, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer res.Body.Close()
	require.Equal(t, http.StatusOK, res.StatusCode)
	require.Equal(t, []string{forwardedBindingCookie + "=set-by-the-controller"}, res.Header.Values("Set-Cookie"))
}
