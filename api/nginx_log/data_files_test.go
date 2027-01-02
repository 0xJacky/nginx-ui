package nginx_log

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/config"
	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/internal/nodeauth"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGetNginxLogPageWithholdsDataFilesForServiceTokens(t *testing.T) {
	files := setupSecretLogDir(t)

	appIniPath := filepath.Join(files.root, "app.ini")
	emptyAppIniPath := filepath.Join(files.root, "app.ini.empty")
	crlfCopyPath := filepath.Join(files.root, "copy.conf")
	multiPageCopyPath := filepath.Join(files.root, "multipage.conf")
	sqliteCopyPath := filepath.Join(files.root, "snapshot.log")
	symlinkToAppIni := filepath.Join(files.root, "linked-app.log")
	emptyAccessLog := filepath.Join(files.root, "empty.log")

	require.NoError(t, os.WriteFile(appIniPath, []byte("[app]\nJwtSecret = short\n"), 0o600))
	require.NoError(t, os.WriteFile(emptyAppIniPath, nil, 0o600))
	require.NoError(t, os.WriteFile(crlfCopyPath, []byte("[node]\r\nSecret = child-secret\r\n"), 0o600))
	multiPageContent := "[app]\r\nJwtSecret = short\r\n" + strings.Repeat("a", PageSize+64) + "\n"
	require.NoError(t, os.WriteFile(multiPageCopyPath, []byte(multiPageContent), 0o600))
	sqliteContent := append([]byte("SQLite format 3\x00"), bytes.Repeat([]byte("x"), PageSize+32)...)
	require.NoError(t, os.WriteFile(sqliteCopyPath, sqliteContent, 0o600))
	require.NoError(t, os.Symlink(appIniPath, symlinkToAppIni))
	require.NoError(t, os.WriteFile(emptyAccessLog, nil, 0o600))

	gin.SetMode(gin.TestMode)
	newRouter := func(attachCaller func(*gin.Context)) *gin.Engine {
		r := gin.New()
		r.POST("/api/nginx_log", func(c *gin.Context) {
			if attachCaller != nil {
				attachCaller(c)
			}
			GetNginxLogPage(c)
		})
		r.POST("/api/nginx_log/page", func(c *gin.Context) {
			if attachCaller != nil {
				attachCaller(c)
			}
			GetNginxLogPage(c)
		})
		return r
	}

	callPage := func(r *gin.Engine, endpoint, logPath, rawQuery string) *httptest.ResponseRecorder {
		body, err := json.Marshal(controlStruct{Path: logPath})
		require.NoError(t, err)
		target := endpoint
		if rawQuery != "" {
			target += "?" + rawQuery
		}
		req := httptest.NewRequest(http.MethodPost, target, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec
	}

	tokenRouter := newRouter(func(c *gin.Context) {
		c.Set(internalmcp.ServiceTokenPrincipalKey, &internalmcp.ServiceTokenPrincipal{
			Scopes: []string{model.APITokenScopeWrite},
		})
	})
	relayedRouter := newRouter(func(c *gin.Context) {
		c.Set(nodeauth.GinPrincipalKey, &nodeauth.Principal{CredentialID: "node-1"})
	})
	adminRouter := newRouter(nil)

	for _, endpoint := range []string{"/api/nginx_log", "/api/nginx_log/page"} {
		t.Run(endpoint+" refuses data files for service token", func(t *testing.T) {
			cases := []struct {
				name  string
				path  string
				query string
			}{
				{name: "app.ini by path", path: appIniPath},
				{name: "empty app.ini by path", path: emptyAppIniPath},
				{name: "CRLF app.ini copy by content", path: crlfCopyPath},
				{name: "multi-page copy page 2 checked against head", path: multiPageCopyPath, query: "page=2"},
				{name: "multi-page copy default last page", path: multiPageCopyPath},
				{name: "sqlite copy page 2 checked against head", path: sqliteCopyPath, query: "page=2"},
				{name: "symlink to app.ini", path: symlinkToAppIni},
			}
			for _, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					rec := callPage(tokenRouter, endpoint, tc.path, tc.query)
					require.Equal(t, http.StatusForbidden, rec.Code, rec.Body.String())
					var payload map[string]any
					require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &payload))
					assert.EqualValues(t, 40040, payload["code"])
					assert.NotContains(t, rec.Body.String(), "child-secret")
					assert.NotContains(t, rec.Body.String(), "JwtSecret")

					relayedQuery := "__nginx_ui_proxy_service_token=1"
					if tc.query != "" {
						relayedQuery += "&" + tc.query
					}
					relayedRec := callPage(relayedRouter, endpoint, tc.path, relayedQuery)
					require.Equal(t, http.StatusForbidden, relayedRec.Code, relayedRec.Body.String())
					assert.Equal(t, "?1", relayedRec.Header().Get("Data-Files-Withheld"))
				})
			}
		})

		t.Run(endpoint+" allows normal logs for service token and relayed token", func(t *testing.T) {
			rec := callPage(tokenRouter, endpoint, files.accessLog, "")
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			assert.Contains(t, rec.Body.String(), "GET / HTTP/1.1")

			emptyRec := callPage(tokenRouter, endpoint, emptyAccessLog, "")
			require.Equal(t, http.StatusOK, emptyRec.Code, emptyRec.Body.String())

			relayedRec := callPage(relayedRouter, endpoint, files.accessLog, "__nginx_ui_proxy_service_token=1")
			require.Equal(t, http.StatusOK, relayedRec.Code, relayedRec.Body.String())
			assert.Equal(t, "?1", relayedRec.Header().Get("Data-Files-Withheld"))
			assert.Contains(t, relayedRec.Body.String(), "GET / HTTP/1.1")

			relayedEmpty := callPage(relayedRouter, endpoint, emptyAccessLog, "__nginx_ui_proxy_service_token=1")
			require.Equal(t, http.StatusOK, relayedEmpty.Code, relayedEmpty.Body.String())
			assert.Equal(t, "?1", relayedEmpty.Header().Get("Data-Files-Withheld"))
		})

		t.Run(endpoint+" keeps existing access for interactive administrator", func(t *testing.T) {
			rec := callPage(adminRouter, endpoint, files.accessLog, "")
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			assert.Empty(t, rec.Header().Get("Data-Files-Withheld"))
			assert.Contains(t, rec.Body.String(), "GET / HTTP/1.1")

			copyRec := callPage(adminRouter, endpoint, crlfCopyPath, "")
			require.Equal(t, http.StatusOK, copyRec.Code, copyRec.Body.String())
			assert.Contains(t, copyRec.Body.String(), "child-secret")
		})
	}
}

func TestWebSocketLogWithholdsDataFilesForAllServiceTokens(t *testing.T) {
	files := setupSecretLogDir(t)

	appIniPath := filepath.Join(files.root, "app.ini")
	crlfCopyPath := filepath.Join(files.root, "copy.conf")
	symlinkToAppIni := filepath.Join(files.root, "linked-app.log")
	require.NoError(t, os.WriteFile(appIniPath, []byte("[app]\nJwtSecret = short\n"), 0o600))
	require.NoError(t, os.WriteFile(crlfCopyPath, []byte("[node]\r\nSecret = child-secret\r\n"), 0o600))
	require.NoError(t, os.Symlink(appIniPath, symlinkToAppIni))

	readFirstMessage := func(t *testing.T, wsURL string, headers http.Header, path string) (string, *http.Response) {
		t.Helper()
		conn, resp, err := websocket.DefaultDialer.Dial(wsURL, headers)
		require.NoError(t, err)
		defer conn.Close()
		require.NoError(t, conn.WriteJSON(controlStruct{Path: path}))
		require.NoError(t, conn.SetReadDeadline(time.Now().Add(3*time.Second)))
		_, msg, err := conn.ReadMessage()
		require.NoError(t, err)
		return string(msg), resp
	}

	t.Run("api:write service token refuses data files by path and content", func(t *testing.T) {
		wsURL, headers := startTokenLogServer(t, model.APITokenScopeWrite)
		for _, path := range []string{appIniPath, crlfCopyPath, symlinkToAppIni} {
			msg, _ := readFirstMessage(t, wsURL, headers, path)
			assert.Contains(t, msg, config.ErrDataFileHiddenFromServiceToken.Error())
		}
	})

	t.Run("api:read service token refuses renamed CRLF app.ini copy by content", func(t *testing.T) {
		wsURL, headers := startTokenLogServer(t, model.APITokenScopeRead)
		msg, _ := readFirstMessage(t, wsURL, headers, crlfCopyPath)
		assert.Contains(t, msg, config.ErrSecretFileHiddenFromReadOnly.Error())
	})

	t.Run("api:write and api:read service tokens keep following normal access log", func(t *testing.T) {
		for _, scope := range []string{model.APITokenScopeWrite, model.APITokenScopeRead} {
			t.Run(scope, func(t *testing.T) {
				wsURL, headers := startTokenLogServer(t, scope)
				conn, _, err := websocket.DefaultDialer.Dial(wsURL, headers)
				require.NoError(t, err)
				defer conn.Close()

				require.NoError(t, conn.WriteJSON(controlStruct{Path: files.accessLog}))
				time.Sleep(80 * time.Millisecond)

				f, err := os.OpenFile(files.accessLog, os.O_APPEND|os.O_WRONLY, 0o600)
				require.NoError(t, err)
				line := "203.0.113.8 - - \"GET /health HTTP/1.1\" 200"
				_, err = f.WriteString(line + "\n")
				require.NoError(t, f.Close())
				require.NoError(t, err)

				require.NoError(t, conn.SetReadDeadline(time.Now().Add(3*time.Second)))
				_, msg, err := conn.ReadMessage()
				require.NoError(t, err)
				assert.Equal(t, line, string(msg))
			})
		}
	})

	t.Run("relayed service token confirms Data-Files-Withheld on 101 and enforces rule", func(t *testing.T) {
		gin.SetMode(gin.TestMode)
		router := gin.New()
		router.GET("/nginx_log", func(c *gin.Context) {
			c.Set(nodeauth.GinPrincipalKey, &nodeauth.Principal{CredentialID: "node-1"})
			Log(c)
		})
		server := httptest.NewServer(router)
		t.Cleanup(server.Close)

		wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/nginx_log?__nginx_ui_proxy_service_token=1"
		headers := http.Header{"Origin": {server.URL}}

		msg, resp := readFirstMessage(t, wsURL, headers, crlfCopyPath)
		require.NotNil(t, resp)
		assert.Equal(t, "?1", resp.Header.Get("Data-Files-Withheld"))
		assert.Contains(t, msg, config.ErrDataFileHiddenFromServiceToken.Error())

		conn, resp2, err := websocket.DefaultDialer.Dial(wsURL, headers)
		require.NoError(t, err)
		defer conn.Close()
		assert.Equal(t, "?1", resp2.Header.Get("Data-Files-Withheld"))

		require.NoError(t, conn.WriteJSON(controlStruct{Path: files.accessLog}))
		time.Sleep(80 * time.Millisecond)

		f, err := os.OpenFile(files.accessLog, os.O_APPEND|os.O_WRONLY, 0o600)
		require.NoError(t, err)
		line := "203.0.113.10 - - \"GET /relayed HTTP/1.1\" 200"
		_, err = f.WriteString(line + "\n")
		require.NoError(t, f.Close())
		require.NoError(t, err)

		require.NoError(t, conn.SetReadDeadline(time.Now().Add(3*time.Second)))
		_, got, err := conn.ReadMessage()
		require.NoError(t, err)
		assert.Equal(t, line, string(got))
	})

	t.Run("followedHead catches multi-line app.ini appended incrementally", func(t *testing.T) {
		head := followedHead{dataFilesOnly: true}
		part1 := "[app]\r\n"
		part2 := "JwtSecret = short\r\n"

		require.NoError(t, head.checkRead(strings.NewReader(part1), 0, []byte(part1)))
		err := head.checkRead(strings.NewReader(part1+part2), int64(len(part1)), []byte(part2))
		require.ErrorIs(t, err, config.ErrDataFileHiddenFromServiceToken)
	})

	t.Run("checkRemoteLogPath enforces withholdDataFiles", func(t *testing.T) {
		for _, path := range []string{appIniPath, crlfCopyPath, symlinkToAppIni} {
			_, _, err := checkRemoteLogPath(path, false, true)
			require.ErrorIs(t, err, config.ErrDataFileHiddenFromServiceToken)
		}
		got, info, err := checkRemoteLogPath(files.accessLog, false, true)
		require.NoError(t, err)
		assert.NotEmpty(t, got)
		assert.True(t, info.Mode().IsRegular())
	})
}
