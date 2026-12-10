package template

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func setListenAddresses(t *testing.T, ipv4, ipv6 string) {
	t.Helper()
	originalIPv4 := settings.NginxSettings.ListenIPv4
	originalIPv6 := settings.NginxSettings.ListenIPv6
	settings.NginxSettings.ListenIPv4 = ipv4
	settings.NginxSettings.ListenIPv6 = ipv6
	t.Cleanup(func() {
		settings.NginxSettings.ListenIPv4 = originalIPv4
		settings.NginxSettings.ListenIPv6 = originalIPv6
	})
}

func listenParams(server *nginx.NgxServer) []string {
	var params []string
	for _, directive := range findServerDirectives(server, "listen") {
		params = append(params, directive.Params)
	}
	return params
}

func TestDefaultSiteConfigListen(t *testing.T) {
	tests := []struct {
		name string
		ipv4 string
		ipv6 string
		want []string
	}{
		{name: "all interfaces", want: []string{"80", "[::]:80"}},
		{name: "ipv4 address", ipv4: "203.0.113.10", want: []string{"203.0.113.10:80", "[::]:80"}},
		{name: "both addresses", ipv4: "203.0.113.10", ipv6: "2001:db8::1", want: []string{"203.0.113.10:80", "[2001:db8::1]:80"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setListenAddresses(t, tt.ipv4, tt.ipv6)
			cfg := defaultSiteConfig()
			require.Len(t, cfg.Servers, 1)
			assert.Equal(t, tt.want, listenParams(cfg.Servers[0]))

			content, err := cfg.BuildConfig()
			require.NoError(t, err)
			for _, params := range tt.want {
				assert.Contains(t, content, "listen "+params+";")
			}
		})
	}
}

func TestBuildQuickConfigListen(t *testing.T) {
	tests := []struct {
		name      string
		ipv4      string
		ipv6      string
		wantHTTP  []string
		wantHTTPS []string
	}{
		{
			name:      "all interfaces",
			wantHTTP:  []string{"80", "[::]:80"},
			wantHTTPS: []string{"443 ssl", "[::]:443 ssl"},
		},
		{
			name:      "ipv4 address",
			ipv4:      "203.0.113.10",
			wantHTTP:  []string{"203.0.113.10:80", "[::]:80"},
			wantHTTPS: []string{"203.0.113.10:443 ssl", "[::]:443 ssl"},
		},
		{
			name:      "both addresses",
			ipv4:      "203.0.113.10",
			ipv6:      "2001:db8::1",
			wantHTTP:  []string{"203.0.113.10:80", "[2001:db8::1]:80"},
			wantHTTPS: []string{"203.0.113.10:443 ssl", "[2001:db8::1]:443 ssl"},
		},
	}

	for _, tt := range tests {
		for _, redirect := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s redirect=%v", tt.name, redirect), func(t *testing.T) {
				setListenAddresses(t, tt.ipv4, tt.ipv6)
				req := QuickConfigRequest{
					Type:                QuickConfigTypeStatic,
					Domains:             []string{"example.com"},
					WebRoot:             "/var/www/html",
					EnableTLS:           true,
					RedirectHTTPToHTTPS: redirect,
				}
				req.fillDefaults()
				require.NoError(t, req.validate())

				cfg, err := buildQuickConfig(&req)
				require.NoError(t, err)
				require.Len(t, cfg.Servers, 2)
				assert.Equal(t, tt.wantHTTP, listenParams(cfg.Servers[0]))
				assert.Equal(t, tt.wantHTTPS, listenParams(cfg.Servers[1]))

				content, err := cfg.BuildConfig()
				require.NoError(t, err)
				parsed, err := nginx.ParseNgxConfigByContent(content)
				require.NoError(t, err)
				require.Len(t, parsed.Servers, 2)
				assert.Equal(t, tt.wantHTTPS, listenParams(parsed.Servers[1]))

				// The quick setup form still recognizes the TLS server.
				analyzed := analyzeNgxConfig(parsed)
				assert.True(t, analyzed.EnableTLS)
				assert.Equal(t, redirect, analyzed.RedirectHTTPToHTTPS)
			})
		}
	}
}

func TestGetListenDefaults(t *testing.T) {
	gin.SetMode(gin.TestMode)
	setListenAddresses(t, "203.0.113.10", "")

	router := gin.New()
	InitRouter(router.Group("/"))
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/templates/listen", nil))
	require.Equal(t, http.StatusOK, recorder.Code)

	var body struct {
		HTTP  []string `json:"http"`
		HTTPS []string `json:"https"`
	}
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &body))
	assert.Equal(t, []string{"203.0.113.10:80", "[::]:80"}, body.HTTP)
	assert.Equal(t, []string{"203.0.113.10:443 ssl", "[::]:443 ssl"}, body.HTTPS)
}
