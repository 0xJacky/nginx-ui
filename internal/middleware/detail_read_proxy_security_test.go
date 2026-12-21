package middleware_test

import (
	"compress/gzip"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	sitesapi "github.com/0xJacky/Nginx-UI/api/sites"
	streamsapi "github.com/0xJacky/Nginx-UI/api/streams"
	"github.com/0xJacky/Nginx-UI/internal/middleware"
	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/model"
	appsettings "github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// Text that occurs in exactly one file each, so a response holds it only when
// it returned that file's content.
const (
	siteUsersDetail      = "detail-marker-in-site-password-list"
	sitePasswordDetail   = "detail-marker-in-site-htpasswd"
	sitePassphraseDetail = "detail-marker-in-site-passphrase"
	ordinarySiteDetail   = "detail-marker-in-ordinary-site.example.com"
	streamPassphrase     = "detail-marker-in-stream-passphrase"
	ordinaryStreamDetail = "detail-marker-in-ordinary-stream"
	linkedSiteDetail     = "detail-marker-behind-site-symlink"
	linkedStreamDetail   = "detail-marker-behind-stream-symlink"
)

type detailReadState struct {
	storedSecretReadState
	// reads serves the site and stream reads of this node; readController
	// relays them to readNodeID, a child serving the same reads, or to
	// olderReadNodeID, a child that ignores the read-only marker.
	reads           http.Handler
	readController  http.Handler
	readNodeID      uint64
	olderReadNodeID uint64
	olderReads      http.Handler
}

// detailReadCase is a read that returns the content of one file. secret
// holds text only that file has. withheld files are refused to read-only
// service tokens.
type detailReadCase struct {
	name     string
	path     string
	secret   string
	withheld bool
}

// setupDetailReadEndpoints adds sites and streams to the stored secret
// fixture: ordinary files, password and passphrase files a secret
// directive names, a password file secret by its extension and files holding
// a private key. Files that are not configuration are kept in advanced mode,
// as an administrator who opened them in the editor leaves them, so the
// detail read returns them as they are.
func setupDetailReadEndpoints(t *testing.T) detailReadState {
	t.Helper()
	state := setupStoredSecretReadEndpoints(t)
	require.NoError(t, model.UseDB().AutoMigrate(&model.Site{}, &model.Stream{}, &model.Namespace{}))

	confDir := nginx.GetConfPath()
	for _, dir := range []string{"sites-available", "sites-enabled", "streams-available", "streams-enabled"} {
		require.NoError(t, os.MkdirAll(filepath.Join(confDir, dir), 0o700))
	}
	files := map[string]string{
		"nginx.conf": `events {}
http {
    auth_basic_user_file sites-available/shop.users;
    ssl_password_file sites-available/shop.pass;
}
stream {
    ssl_password_file streams-available/relay.pass;
}
`,
		"sites-available/shop.conf":     "server {\n    listen 80;\n    server_name " + ordinarySiteDetail + ";\n}\n",
		"sites-available/shop.users":    "shop:" + siteUsersDetail + "\n",
		"sites-available/shop.htpasswd": "shop:" + sitePasswordDetail + "\n",
		"sites-available/shop.pass":     sitePassphraseDetail + ";\n",
		"sites-available/shop-tls.pem":  state.keyPEM,
		"streams-available/relay.conf":  "server {\n    listen 9000;\n    proxy_pass " + ordinaryStreamDetail + ":9001;\n}\n",
		"streams-available/relay.pass":  streamPassphrase + ";\n",
		"streams-available/relay.key":   state.keyPEM,
		// Files that only their own name marks as secret, opened through a
		// symlink with an ordinary name.
		"sites-available/link.htpasswd": linkedSiteDetail + ";\n",
		"streams-available/link.key":    linkedStreamDetail + ";\n",
	}
	for name, content := range files {
		require.NoError(t, os.WriteFile(filepath.Join(confDir, name), []byte(content), 0o600))
	}
	for link, target := range map[string]string{
		"sites-available/linked-secret":    "link.htpasswd",
		"sites-available/linked-site":      "shop.conf",
		"streams-available/linked-secret":  "link.key",
		"streams-available/linked-stream":  "relay.conf",
		"streams-available/linked-by-name": "relay.pass",
	} {
		require.NoError(t, os.Symlink(target, filepath.Join(confDir, link)))
	}
	for _, name := range []string{"shop.users", "shop.htpasswd", "shop-tls.pem"} {
		require.NoError(t, model.UseDB().Create(&model.Site{
			Path: filepath.Join(confDir, "sites-available", name), Advanced: true,
		}).Error)
	}
	require.NoError(t, model.UseDB().Create(&model.Stream{
		Path: filepath.Join(confDir, "streams-available", "relay.key"), Advanced: true,
	}).Error)

	register := func(group *gin.RouterGroup) {
		sitesapi.InitRouter(group)
		streamsapi.InitRouter(group)
	}
	reads := gin.New()
	register(reads.Group("/api", middleware.AuthRequired()))
	readController := gin.New()
	register(readController.Group("/api", middleware.AuthRequired(), middleware.Proxy()))

	dropMarker := func(c *gin.Context) {
		values := c.Request.URL.Query()
		values.Del(middleware.ProxyReadOnlyServiceTokenQuery)
		c.Request.URL.RawQuery = values.Encode()
	}
	older := gin.New()
	register(older.Group("/api", dropMarker, middleware.AuthRequired()))

	return detailReadState{
		storedSecretReadState: state,
		reads:                 reads,
		readController:        readController,
		readNodeID:            startListSearchChild(t, "detail-child", reads),
		olderReadNodeID:       startListSearchChild(t, "older-detail-child", older),
		olderReads:            older,
	}
}

func (state detailReadState) cases() []detailReadCase {
	// A line inside the private key's base64 body.
	keyLines := strings.Split(strings.TrimSpace(state.keyPEM), "\n")
	keyFragment := keyLines[1][4:24]

	return []detailReadCase{
		{"site password list a directive names", "/api/sites/shop.users", siteUsersDetail, true},
		{"site password file", "/api/sites/shop.htpasswd", sitePasswordDetail, true},
		{"site passphrase file a directive names", "/api/sites/shop.pass", sitePassphraseDetail, true},
		{"site private key", "/api/sites/shop-tls.pem", keyFragment, true},
		{"ordinary site", "/api/sites/shop.conf", ordinarySiteDetail, false},
		{"stream passphrase file a directive names", "/api/streams/relay.pass", streamPassphrase, true},
		{"stream private key", "/api/streams/relay.key", keyFragment, true},
		{"ordinary stream", "/api/streams/relay.conf", ordinaryStreamDetail, false},
		{"symlink to a site password file", "/api/sites/linked-secret", linkedSiteDetail, true},
		{"symlink to an ordinary site", "/api/sites/linked-site", ordinarySiteDetail, false},
		{"symlink to a stream key file", "/api/streams/linked-secret", linkedStreamDetail, true},
		{"symlink to a stream passphrase file", "/api/streams/linked-by-name", streamPassphrase, true},
		{"symlink to an ordinary stream", "/api/streams/linked-stream", ordinaryStreamDetail, false},
	}
}

func requireWithheldFile(t *testing.T, recorder *httptest.ResponseRecorder, secret string) {
	t.Helper()
	require.Equal(t, http.StatusForbidden, recorder.Code, recorder.Body.String())
	require.NotContains(t, recorder.Body.String(), secret)
}

// Site and stream reads refuse the files a read-only service token
// may not read with the error GET /api/config returns, on this node and on a
// child the controller relays to. Ordinary files stay readable.
func TestReadOnlyDetailReadsWithholdSecretFiles(t *testing.T) {
	state := setupDetailReadEndpoints(t)

	for _, target := range []struct {
		name   string
		router http.Handler
		nodeID uint64
	}{
		{"local", state.reads, 0},
		{"relayed", state.readController, state.readNodeID},
	} {
		for _, tc := range state.cases() {
			t.Run(target.name+"/"+tc.name, func(t *testing.T) {
				recorder := storedSecretRequest(target.router, tc.path, state.readToken, target.nodeID)
				if !tc.withheld {
					require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
					require.Contains(t, recorder.Body.String(), tc.secret)
					return
				}
				requireWithheldFile(t, recorder, tc.secret)
				body := decodeJSONBody(t, recorder)
				require.Equal(t, "config", body["scope"])
				require.EqualValues(t, 40019, body["code"])
			})
		}
	}
}

// api:write tokens and administrators may read every file, here, relayed and
// through a child that predates the exchange.
func TestDetailReadsKeepSecretFilesForManagementCallers(t *testing.T) {
	state := setupDetailReadEndpoints(t)

	for _, caller := range []struct{ name, token string }{
		{"api:write token", state.writeToken},
		{"interactive administrator", state.adminToken},
	} {
		for _, target := range []struct {
			name   string
			router http.Handler
			nodeID uint64
		}{
			{"local", state.reads, 0},
			{"relayed", state.readController, state.readNodeID},
			{"relayed to an older child", state.readController, state.olderReadNodeID},
		} {
			for _, tc := range state.cases() {
				t.Run(caller.name+"/"+target.name+"/"+tc.name, func(t *testing.T) {
					recorder := storedSecretRequest(target.router, tc.path, caller.token, target.nodeID)
					require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
					require.Contains(t, recorder.Body.String(), tc.secret)
				})
			}
		}
	}
}

// A child that predates the exchange returns every file to the controller and
// does not confirm withholding its secret files, so the controller refuses
// its site and stream reads to a read-only token, as it does for GET
// /api/config.
func TestReadOnlyDetailReadsThroughOlderChild(t *testing.T) {
	state := setupDetailReadEndpoints(t)

	for _, tc := range state.cases() {
		t.Run(tc.name, func(t *testing.T) {
			recorder := storedSecretRequest(state.readController, tc.path, state.readToken, state.olderReadNodeID)
			requireWithheldFile(t, recorder, tc.secret)
			body := decodeJSONBody(t, recorder)
			require.Equal(t, "middleware", body["scope"])
			require.EqualValues(t, 40304, body["code"])
		})
	}
}

// A refused read is decided before anything is done for the file, so it
// creates no site or stream record. An allowed read still creates its record,
// as before.
func TestRefusedDetailReadsCreateNoRecord(t *testing.T) {
	state := setupDetailReadEndpoints(t)
	confDir := nginx.GetConfPath()

	countRecords := func(t *testing.T, record any, path string) int64 {
		t.Helper()
		var count int64
		require.NoError(t, model.UseDB().Model(record).Where("path = ?", path).Count(&count).Error)
		return count
	}
	for _, tt := range []struct {
		name   string
		read   string
		path   string
		record any
		status int
	}{
		{"site", "/api/sites/shop.pass", filepath.Join(confDir, "sites-available", "shop.pass"), &model.Site{}, http.StatusForbidden},
		{"stream", "/api/streams/relay.pass", filepath.Join(confDir, "streams-available", "relay.pass"), &model.Stream{}, http.StatusForbidden},
		{"ordinary site", "/api/sites/shop.conf", filepath.Join(confDir, "sites-available", "shop.conf"), &model.Site{}, http.StatusOK},
		{"ordinary stream", "/api/streams/relay.conf", filepath.Join(confDir, "streams-available", "relay.conf"), &model.Stream{}, http.StatusOK},
	} {
		t.Run(tt.name, func(t *testing.T) {
			recorder := storedSecretRequest(state.reads, tt.read, state.readToken, 0)
			require.Equal(t, tt.status, recorder.Code, recorder.Body.String())
			if tt.status == http.StatusOK {
				require.EqualValues(t, 1, countRecords(t, tt.record, tt.path))
			} else {
				require.Zero(t, countRecords(t, tt.record, tt.path))
			}
		})
	}
}

// A child may compress its answer although the controller asked it not to, or
// a proxy in front of it may. The controller cannot check such an answer, so
// it reaches a read-only caller neither compressed nor decoded.
func TestReadOnlyDetailReadsRefuseCompressedChildAnswers(t *testing.T) {
	state := setupDetailReadEndpoints(t)
	compress := func(handler http.Handler, dropConfirmation bool) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, r)
			for name, values := range recorder.Header() {
				w.Header()[name] = values
			}
			if dropConfirmation {
				w.Header().Del(middleware.SecretFilesWithheldHeader)
			}
			w.Header().Del("Content-Length")
			w.Header().Set("Content-Encoding", "gzip")
			w.WriteHeader(recorder.Code)
			writer := gzip.NewWriter(w)
			_, _ = writer.Write(recorder.Body.Bytes())
			_ = writer.Close()
		})
	}
	// Both serve every file, as a child that ignores the marker does. The
	// first one confirms withholding nonetheless.
	full := state.olderReads
	confirming := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(middleware.SecretFilesWithheldHeader, "?1")
		compress(full, false).ServeHTTP(w, r)
	})
	for _, child := range []struct {
		name   string
		nodeID uint64
	}{
		{"confirming child", startListSearchChild(t, "gzip-detail-child", confirming)},
		{"older child", startListSearchChild(t, "gzip-older-detail-child", compress(full, true))},
	} {
		for _, tc := range state.cases() {
			t.Run(child.name+"/"+tc.name, func(t *testing.T) {
				recorder := storedSecretRequest(state.readController, tc.path, state.readToken, child.nodeID)
				require.GreaterOrEqual(t, recorder.Code, http.StatusBadRequest)
				require.Empty(t, recorder.Header().Get("Content-Encoding"))
				require.NotContains(t, recorder.Body.String(), tc.secret)

				// The controller does not check a management caller's answer.
				recorder = storedSecretRequest(state.readController, tc.path, state.adminToken, child.nodeID)
				require.Equal(t, http.StatusOK, recorder.Code)
				require.Contains(t, recorder.Body.String(), tc.secret)
			})
		}
	}
}

// With an SFTP target the site and stream files, the directives that name
// them and the symlinks between them are read on the SSH host.
func TestReadOnlyDetailReadsWithholdSecretFilesOnSFTPTarget(t *testing.T) {
	if _, err := os.Lstat(filepath.Dir(filepath.Dir(sftpTargetConfDir))); err == nil {
		t.Skip("the local disk holds the remote test path")
	}
	state := setupDetailReadEndpoints(t)
	t.Cleanup(nginx.UseRootedTargetFilesystemForTesting(t.TempDir()))
	appsettings.NginxSettings.ConfigDir = sftpTargetConfDir
	appsettings.NginxSettings.ConfigPath = filepath.Join(sftpTargetConfDir, "nginx.conf")
	for _, dir := range []string{"sites-available", "sites-enabled", "streams-available", "streams-enabled"} {
		require.NoError(t, nginx.MkdirAll(filepath.Join(sftpTargetConfDir, dir), 0o755))
	}
	for name, content := range map[string]string{
		"nginx.conf": "events {}\nhttp {\n    ssl_password_file sites-available/shop.pass;\n}\n" +
			"stream {\n    ssl_password_file streams-available/relay.pass;\n}\n",
		"sites-available/shop.conf":     "server {\n    server_name " + ordinarySiteDetail + ";\n}\n",
		"sites-available/shop.pass":     sitePassphraseDetail + ";\n",
		"sites-available/link.htpasswd": linkedSiteDetail + ";\n",
		"streams-available/relay.conf":  "server {\n    proxy_pass " + ordinaryStreamDetail + ":9001;\n}\n",
		"streams-available/relay.pass":  streamPassphrase + ";\n",
		"streams-available/link.key":    linkedStreamDetail + ";\n",
	} {
		require.NoError(t, nginx.WriteFile(filepath.Join(sftpTargetConfDir, name), []byte(content), 0o600))
	}
	for link, target := range map[string]string{
		"sites-available/linked-secret":   "link.htpasswd",
		"streams-available/linked-secret": "link.key",
	} {
		require.NoError(t, nginx.Symlink(filepath.Join(sftpTargetConfDir, filepath.Dir(link), target), filepath.Join(sftpTargetConfDir, link)))
	}

	for _, target := range []struct {
		name   string
		router http.Handler
		nodeID uint64
	}{
		{"local", state.reads, 0},
		{"relayed", state.readController, state.readNodeID},
	} {
		for _, tc := range []detailReadCase{
			{"site passphrase file", "/api/sites/shop.pass", sitePassphraseDetail, true},
			{"symlink to a site password file", "/api/sites/linked-secret", linkedSiteDetail, true},
			{"ordinary site", "/api/sites/shop.conf", ordinarySiteDetail, false},
			{"stream passphrase file", "/api/streams/relay.pass", streamPassphrase, true},
			{"symlink to a stream key file", "/api/streams/linked-secret", linkedStreamDetail, true},
			{"ordinary stream", "/api/streams/relay.conf", ordinaryStreamDetail, false},
		} {
			t.Run(target.name+"/"+tc.name, func(t *testing.T) {
				recorder := storedSecretRequest(target.router, tc.path, state.readToken, target.nodeID)
				if tc.withheld {
					requireWithheldFile(t, recorder, tc.secret)
				} else {
					require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
					require.Contains(t, recorder.Body.String(), tc.secret)
				}

				recorder = storedSecretRequest(target.router, tc.path, state.writeToken, target.nodeID)
				require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
				require.Contains(t, recorder.Body.String(), tc.secret)
			})
		}
	}
}
