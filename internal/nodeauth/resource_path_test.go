package nodeauth

import (
	"crypto/ed25519"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/helper"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestResourcePath(t *testing.T) {
	for _, tc := range []struct{ name, want string }{
		{"example.com", "/api/sites/example.com/enable"},
		{"victim.conf?y", "/api/sites/victim.conf%3Fy/enable"},
		{"a#b", "/api/sites/a%23b/enable"},
		{"50%off", "/api/sites/50%25off/enable"},
		{"a b+c,d;(1) 例", "/api/sites/a b+c,d;(1) 例/enable"},
	} {
		got, err := ResourcePath("sites", tc.name, "enable")
		require.NoError(t, err)
		require.Equal(t, tc.want, got)
	}

	got, err := ResourcePath("streams", "tcp", "")
	require.NoError(t, err)
	require.Equal(t, "/api/streams/tcp", got)

	for _, name := range []string{"", "a/b", "a%2Fb", "a%20b", "100%25", "a%3Fb", "a%2520b"} {
		_, err := ResourcePath("sites", name, "")
		require.ErrorContains(t, err, "cannot be sent to a node", "name %q", name)
	}
}

// The name arrives as it is and the signature stays valid, also behind a proxy
// that removes a path prefix.
func TestSendResourceRequestKeepsTheName(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, prefix := range []string{"", "/nui"} {
		database, privateKey, _ := setupSignatureTest(t)
		require.NoError(t, database.AutoMigrate(&model.Node{}, &model.NodeCredential{}))
		const credentialID = "22222222-2222-4222-8222-222222222222"
		encrypted, err := EncryptPrivateCredential(SigningCredentialPurpose(credentialID), privateKey)
		require.NoError(t, err)

		var mu sync.Mutex
		var seen []string
		replay := NewReplayCache(100)
		engine := gin.New()
		handle := func(c *gin.Context) {
			defer CloseStagedBody(c.Request)
			if _, err := verifyRequest(c.Request, database, time.Now(), replay); err != nil {
				c.String(http.StatusForbidden, err.Error())
				return
			}
			mu.Lock()
			defer mu.Unlock()
			seen = append(seen, c.Request.Method+" "+helper.UnescapeURL(c.Param("name"))+" "+c.Request.URL.RawQuery)
		}
		engine.POST("/api/sites/:name/rename", handle)
		engine.DELETE("/api/sites/:name", handle)
		server := httptest.NewServer(http.StripPrefix(prefix, engine))
		t.Cleanup(server.Close)

		node := &model.Node{URL: server.URL + prefix, AuthMethod: model.NodeAuthMethodPaired, Enabled: true}
		require.NoError(t, database.Create(node).Error)
		require.NoError(t, database.Create(&model.NodeCredential{
			PublicKey: privateKey.Public().(ed25519.PublicKey), NodeID: node.ID, CredentialID: credentialID,
			TargetInstanceID: settings.NodeSettings.InstanceID, EncryptedPrivateKey: encrypted, Status: model.NodeCredentialStatusActive,
		}).Error)

		for _, name := range []string{
			"example.com", "victim.conf?y", "a#b", "50% off", "100%", "?%zz#", "a b", "a+b", "例え", "a,b;c", "a (1)", "{name}",
		} {
			seen = nil
			for _, request := range []struct {
				method, action string
				body           any
			}{
				{http.MethodPost, "rename", map[string]string{"new_name": "x" + strings.Repeat("y", len(name))}},
				{http.MethodDelete, "", nil},
			} {
				response, err := SendResourceRequest(node, request.method, "sites", name, request.action, request.body)
				require.NoError(t, err)
				require.Equal(t, http.StatusOK, response.StatusCode(), "%q: %s", name, response.String())
			}
			require.Equal(t, []string{"POST " + name + " ", "DELETE " + name + " "}, seen)
		}
	}
}
