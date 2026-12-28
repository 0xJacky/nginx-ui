package config

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/nodeauth"
	"github.com/0xJacky/Nginx-UI/model"
	appsettings "github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The push to the nodes gets the context of the HTTP request, not the gin
// context, which is reused while a connection may still be dialing. A client
// trace is only visible through the former.
func TestSyncConfigDirectoryPushesWithTheRequestContext(t *testing.T) {
	// Set before the users are stored, whose columns the key encrypts.
	previousSecret, previousInstance := appsettings.CryptoSettings.Secret, appsettings.NodeSettings.InstanceID
	appsettings.CryptoSettings.Secret = "test-crypto-secret"
	appsettings.NodeSettings.InstanceID = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	t.Cleanup(func() {
		appsettings.CryptoSettings.Secret, appsettings.NodeSettings.InstanceID = previousSecret, previousInstance
	})
	confDir, auth := setupConfigSecurityTest(t)
	require.NoError(t, model.UseDB().AutoMigrate(&model.Node{}))
	require.NoError(t, os.MkdirAll(filepath.Join(confDir, "conf.d"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(confDir, "conf.d", "cache.conf"), []byte("expires 1d;"), 0o644))
	node := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(node.Close)
	enabled := &model.Node{Name: "edge", URL: node.URL, Enabled: true}
	require.NoError(t, model.UseDB().Create(enabled).Error)
	secret, err := nodeauth.EncryptPrivateCredential(nodeauth.LegacyCredentialPurpose(enabled.ID), []byte("node-secret"))
	require.NoError(t, err)
	require.NoError(t, model.UseDB().Model(enabled).Update("encrypted_legacy_secret", secret).Error)

	payload, err := json.Marshal(gin.H{"dir": "conf.d", "sync_node_ids": []uint64{enabled.ID}, "sync_overwrite": true})
	require.NoError(t, err)
	var connections atomic.Int32
	request := httptest.NewRequest(http.MethodPost, "/config_sync_directory", bytes.NewReader(payload))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", auth.plainToken)
	response := httptest.NewRecorder()
	newConfigMutationRouter().ServeHTTP(response, request.WithContext(httptrace.WithClientTrace(request.Context(), &httptrace.ClientTrace{
		GetConn: func(string) { connections.Add(1) },
	})))
	assert.Positive(t, connections.Load(), response.Body.String())
}
