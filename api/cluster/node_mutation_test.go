package cluster

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/nodeauth"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

const nodeTestSecret = "a-shared-node-secret"

func setupNodeMutation(t *testing.T) (*gorm.DB, *gin.Engine) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db := setupNodeLifecycleTest(t)
	secret, instanceID := settings.CryptoSettings.Secret, settings.NodeSettings.InstanceID
	settings.CryptoSettings.Secret = "node-mutation-test-root"
	settings.NodeSettings.InstanceID = "55555555-5555-4555-8555-555555555555"
	t.Cleanup(func() { settings.CryptoSettings.Secret, settings.NodeSettings.InstanceID = secret, instanceID })

	router := gin.New()
	router.GET("/nodes", GetNodeList)
	router.POST("/nodes", AddNode)
	router.GET("/nodes/:id", GetNode)
	router.POST("/nodes/:id", EditNode)
	return db, router
}

func requestNode(t *testing.T, router http.Handler, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var payload bytes.Buffer
	if body != nil {
		require.NoError(t, json.NewEncoder(&payload).Encode(body))
	}
	request := httptest.NewRequest(method, path, &payload)
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	return response
}

func onlyNode(t *testing.T, db *gorm.DB) *model.Node {
	t.Helper()
	var nodes []*model.Node
	require.NoError(t, db.Find(&nodes).Error)
	require.Len(t, nodes, 1)
	return nodes[0]
}

func storedNodeSecret(t *testing.T, node *model.Node) string {
	t.Helper()
	secret, err := nodeauth.DecryptPrivateCredential(nodeauth.LegacyCredentialPurpose(node.ID), node.EncryptedLegacySecret)
	require.NoError(t, err)
	return string(secret)
}

func TestAddNodeStoresTheSecretEncryptedAndNeverReturnsIt(t *testing.T) {
	db, router := setupNodeMutation(t)

	response := requestNode(t, router, http.MethodPost, "/nodes", gin.H{
		"name": "edge", "url": " https://edge.example.test:9000/ ", "enabled": false,
		"legacy_secret": nodeTestSecret, "accept_plugin_sync": false,
	})

	require.Equal(t, http.StatusCreated, response.Code, response.Body.String())
	node := onlyNode(t, db)
	assert.Equal(t, "https://edge.example.test:9000", node.URL)
	assert.Equal(t, model.NodeAuthMethodLegacy, node.AuthMethod)
	assert.False(t, node.AcceptPluginSync, "opting out must survive the true default of the column")
	assert.Contains(t, response.Body.String(), `"accept_plugin_sync":false`)
	assert.NotContains(t, string(node.EncryptedLegacySecret), nodeTestSecret)
	assert.Equal(t, nodeTestSecret, storedNodeSecret(t, node))

	for _, path := range []string{"/nodes", fmt.Sprintf("/nodes/%d", node.ID)} {
		read := requestNode(t, router, http.MethodGet, path, nil)
		require.Equal(t, http.StatusOK, read.Code, read.Body.String())
		assert.NotContains(t, read.Body.String(), nodeTestSecret, path)
		assert.Contains(t, read.Body.String(), settings.RedactedSensitiveValue, path)
	}
	assert.NotContains(t, response.Body.String(), nodeTestSecret)
}

func TestEditNodeKeepsTheSecretTheFormEchoesRedacted(t *testing.T) {
	db, router := setupNodeMutation(t)
	response := requestNode(t, router, http.MethodPost, "/nodes", gin.H{
		"name": "edge", "url": "https://edge.example.test", "legacy_secret": nodeTestSecret,
	})
	require.Equal(t, http.StatusCreated, response.Code, response.Body.String())
	path := fmt.Sprintf("/nodes/%d", onlyNode(t, db).ID)

	for _, body := range []gin.H{
		{"name": "renamed", "url": "https://new.example.test", "legacy_secret": settings.RedactedSensitiveValue},
		{"name": "renamed", "url": "https://new.example.test"},
	} {
		response = requestNode(t, router, http.MethodPost, path, body)
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		node := onlyNode(t, db)
		assert.Equal(t, "renamed", node.Name)
		assert.Equal(t, "https://new.example.test", node.URL)
		assert.Equal(t, nodeTestSecret, storedNodeSecret(t, node))
	}
}

func TestEditNodeReplacesThePairedCredentialWithANewSecret(t *testing.T) {
	db, router := setupNodeMutation(t)
	node := &model.Node{
		Name: "paired", URL: "https://edge.example.test",
		AuthMethod: model.NodeAuthMethodPaired, CredentialStatus: model.NodeCredentialStatusActive,
	}
	require.NoError(t, db.Create(node).Error)
	require.NoError(t, db.Create(&model.NodeCredential{
		NodeID: node.ID, CredentialID: "credential", TargetInstanceID: "target",
		PublicKey: []byte("public"), EncryptedPrivateKey: []byte("private"), Status: model.NodeCredentialStatusActive,
	}).Error)

	response := requestNode(t, router, http.MethodPost, fmt.Sprintf("/nodes/%d", node.ID), gin.H{
		"name": "paired", "url": "https://edge.example.test", "legacy_secret": nodeTestSecret,
	})

	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	stored := onlyNode(t, db)
	assert.Equal(t, model.NodeAuthMethodLegacy, stored.AuthMethod)
	assert.Equal(t, nodeTestSecret, storedNodeSecret(t, stored))
	var credentials int64
	require.NoError(t, db.Unscoped().Model(&model.NodeCredential{}).Count(&credentials).Error)
	assert.Zero(t, credentials)
}

func TestNodeURLIsValidatedBeforeAnythingIsStored(t *testing.T) {
	db, router := setupNodeMutation(t)
	existing := &model.Node{Name: "edge", URL: "https://edge.example.test"}
	require.NoError(t, db.Create(existing).Error)

	for _, url := range []string{
		"edge.example.test", "ftp://edge.example.test", "https://user:pass@edge.example.test",
		"https://edge.example.test?token=1", "https://edge.example.test/#/login", "https://",
	} {
		body := gin.H{"name": "bad", "url": url}
		for _, path := range []string{"/nodes", fmt.Sprintf("/nodes/%d", existing.ID)} {
			response := requestNode(t, router, http.MethodPost, path, body)
			assert.Equal(t, http.StatusBadRequest, response.Code, "%s %s", path, url)
		}
	}
	assert.Equal(t, "https://edge.example.test", onlyNode(t, db).URL)

	response := requestNode(t, router, http.MethodPost, "/nodes/999", gin.H{"name": "x", "url": "https://x.example.test"})
	assert.Equal(t, http.StatusNotFound, response.Code)
}
