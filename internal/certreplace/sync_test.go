package certreplace

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/0xJacky/Nginx-UI/internal/nodeauth"
	"github.com/0xJacky/Nginx-UI/internal/site"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/go-acme/lego/v5/certcrypto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// addNode starts a node that records the files it is sent.
func (e *env) addNode() (node *model.Node, saved func() map[string]string) {
	e.t.Helper()
	originalSecret, originalID := settings.CryptoSettings.Secret, settings.NodeSettings.InstanceID
	settings.CryptoSettings.Secret = "certificate-replace-test-root"
	settings.NodeSettings.InstanceID = "11111111-1111-4111-8111-111111111111"

	var mu sync.Mutex
	files := map[string]string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload struct {
			Content            string `json:"content"`
			SSLCertificatePath string `json:"ssl_certificate_path"`
		}
		_ = json.NewDecoder(r.Body).Decode(&payload)
		mu.Lock()
		files[r.URL.Path] = payload.Content + payload.SSLCertificatePath
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"message":"ok"}`))
	}))
	e.t.Cleanup(func() {
		WaitForSync()
		server.Close()
		settings.CryptoSettings.Secret, settings.NodeSettings.InstanceID = originalSecret, originalID
	})

	node = &model.Node{Name: "node", URL: server.URL, AuthMethod: model.NodeAuthMethodLegacy,
		CredentialStatus: model.NodeCredentialStatusActive, Enabled: true}
	require.NoError(e.t, e.db.Create(node).Error)
	secret, err := nodeauth.EncryptPrivateCredential(nodeauth.LegacyCredentialPurpose(node.ID), []byte("node-secret"))
	require.NoError(e.t, err)
	require.NoError(e.t, e.db.Model(node).Update("encrypted_legacy_secret", secret).Error)
	return node, func() map[string]string {
		mu.Lock()
		defer mu.Unlock()
		result := make(map[string]string, len(files))
		for path, content := range files {
			result[path] = content
		}
		return result
	}
}

// A batch reaches the sync nodes like saving each file does, and only once it
// has been applied here.
func TestReplaceReplicatesToSyncNodes(t *testing.T) {
	e := newEnv(t)
	node, saved := e.addNode()
	old := e.addCert("old", certcrypto.EC256, "example.com")
	next := e.addCert("next", certcrypto.EC384, "example.com")
	e.write("sites", "synced", server("example.com", old), true)
	e.write("streams", "tls", "server {\n"+directives(old)+"}\n", true)
	e.write("sites", "local", server("example.com", old), true)
	require.NoError(t, e.db.Create(&model.Site{Path: e.path("sites-available", "synced"), SyncNodeIDs: []uint64{node.ID}}).Error)
	require.NoError(t, e.db.Create(&model.Stream{Path: e.path("streams-available", "tls"), SyncNodeIDs: []uint64{node.ID}}).Error)

	targets := e.preview(next.ID)
	assert.Equal(t, 1, targets["synced"].SyncNodes)
	request := Request{Targets: []Selection{
		choose(targets["synced"], 0), choose(targets["tls"], 0), choose(targets["local"], 0),
	}}

	settings.NginxSettings.TestConfigCmd = "false"
	_, err := Replace(context.Background(), next.ID, request)
	requireCode(t, ErrTestFailed, err)
	WaitForSync()
	assert.Empty(t, saved())

	settings.NginxSettings.TestConfigCmd = "true"
	ctx, cancel := context.WithCancel(context.Background())
	_, err = Replace(ctx, next.ID, request)
	require.NoError(t, err)
	// The request ends before the replication does.
	cancel()
	WaitForSync()
	files := saved()
	assert.Equal(t, server("example.com", next), files["/api/sites/synced"])
	assert.Equal(t, "server {\n"+directives(next)+"}\n", files["/api/streams/tls"])
	assert.Equal(t, next.SSLCertificatePath, files["/api/cert_sync"])
	assert.NotContains(t, files, "/api/sites/local")
}

// The replication of a batch waits for a running save, whose content may still
// be taken back.
func TestReplicationNeverSendsUnacceptedContent(t *testing.T) {
	e := newEnv(t)
	node, saved := e.addNode()
	accepted := "server { listen 80; }\n"
	e.write("sites", "a", accepted, true)
	require.NoError(t, e.db.Create(&model.Site{Path: e.path("sites-available", "a"), SyncNodeIDs: []uint64{node.ID}}).Error)

	release := config.LockApply()
	require.NoError(t, os.WriteFile(e.path("sites-available", "a"), []byte("server { listen 81; } # rejected\n"), 0o640))
	done := make(chan error, 1)
	go func() { done <- site.SyncSaved(context.Background(), "a") }()
	select {
	case <-done:
		t.Error("the replication must wait for the apply lock")
	case <-time.After(100 * time.Millisecond):
	}
	require.NoError(t, os.WriteFile(e.path("sites-available", "a"), []byte(accepted), 0o640))
	release()
	require.NoError(t, <-done)
	assert.Equal(t, accepted, saved()["/api/sites/a"])
}
