package sites

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/nodeauth"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

const replicatedSiteName = "mesh.example.com"

// postReplicatedSite saves the site the way another node forwards its own
// change: behind node authentication and carrying the replication marker.
func postReplicatedSite(t *testing.T, body gin.H) *httptest.ResponseRecorder {
	t.Helper()

	router := gin.New()
	router.POST("/api/sites/:name", func(c *gin.Context) {
		c.Request = nodeauth.WithPrincipal(c.Request, &nodeauth.Principal{AuthMethod: model.NodeAuthMethodLegacy})
	}, SaveSite)

	payload, err := json.Marshal(body)
	require.NoError(t, err)
	request := httptest.NewRequest(http.MethodPost, "/api/sites/"+replicatedSiteName, bytes.NewReader(payload))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set(nodeauth.ReplicatedFromHeader, `"22222222-2222-4222-8222-222222222222"`)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	return response
}

// setupSiteWithNodeSettings gives the receiving node a site with settings of
// its own. The namespace has id 1.
func setupSiteWithNodeSettings(t *testing.T) *gorm.DB {
	t.Helper()

	db := setupManagedSiteAPITest(t, replicatedSiteName, "", true)
	require.NoError(t, db.AutoMigrate(&model.DnsDomain{}, &model.DnsCredential{}))
	domainID := 7
	recordID, recordName, recordType, recordExists := "record-1", "mesh", "A", true
	require.NoError(t, db.Model(&model.Site{}).Where("path = ?", sitePath(t, replicatedSiteName)).
		Updates(&model.Site{
			NamespaceID:     1,
			SyncNodeIDs:     []uint64{3, 4},
			Description:     "local note",
			DNSDomainID:     &domainID,
			DNSRecordID:     &recordID,
			DNSRecordName:   &recordName,
			DNSRecordType:   &recordType,
			DNSRecordExists: &recordExists,
			DNSRecords:      []model.SiteDNSRecord{{ID: recordID, Name: recordName, Type: recordType, Exists: true}},
		}).Error)
	return db
}

func loadReplicatedSite(t *testing.T, db *gorm.DB) model.Site {
	t.Helper()

	var record model.Site
	require.NoError(t, db.Where("path = ?", sitePath(t, replicatedSiteName)).First(&record).Error)
	return record
}

// A replicated save carries the content only. The settings the receiving node
// made for itself, above all the nodes it syncs to, must survive it, or two
// nodes that sync to each other switch each other's sync off (issue #927).
func TestReplicatedSaveKeepsNodeSettings(t *testing.T) {
	payloads := map[string]gin.H{
		// internal/site always names the namespace, empty when there is none.
		"site save": {
			"content": "server {\n    listen 8080;\n}\n", "overwrite": true, "post_action": "", "namespace": "",
		},
		// internal/clustersync leaves an empty namespace out.
		"cluster sync": {
			"content": "server {\n    listen 8080;\n}\n", "overwrite": true, "post_action": model.PostSyncActionReloadNginx,
		},
	}
	for name, payload := range payloads {
		t.Run(name, func(t *testing.T) {
			db := setupSiteWithNodeSettings(t)

			response := postReplicatedSite(t, payload)
			require.Equal(t, http.StatusOK, response.Code, response.Body.String())

			record := loadReplicatedSite(t, db)
			assert.Equal(t, []uint64{3, 4}, record.SyncNodeIDs)
			assert.EqualValues(t, 1, record.NamespaceID)
			assert.Equal(t, "local note", record.Description)
			require.NotNil(t, record.DNSDomainID)
			assert.Equal(t, 7, *record.DNSDomainID)
			require.Len(t, record.DNSRecords, 1)
			assert.Equal(t, "record-1", record.DNSRecords[0].ID)
			require.NotNil(t, record.DNSRecordID)
			assert.Equal(t, "record-1", *record.DNSRecordID)
		})
	}
}

// What the sender does send still applies.
func TestReplicatedSaveAppliesSentSettings(t *testing.T) {
	db := setupSiteWithNodeSettings(t)

	response := postReplicatedSite(t, gin.H{
		"content":       "server {\n    listen 8080;\n}\n",
		"overwrite":     true,
		"namespace":     "staging",
		"sync_node_ids": []uint64{},
		"description":   "",
	})
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())

	var namespace model.Namespace
	require.NoError(t, db.Where("name = ?", "staging").First(&namespace).Error)
	record := loadReplicatedSite(t, db)
	assert.Equal(t, namespace.ID, record.NamespaceID)
	assert.Empty(t, record.SyncNodeIDs)
	assert.Empty(t, record.Description)
	assert.NotNil(t, record.DNSDomainID)
}

// A replicated save creates the site on a node that does not know it yet.
func TestReplicatedSaveCreatesSiteInNamespace(t *testing.T) {
	db := setupManagedSiteAPITest(t, "other.example.com", "", false)

	response := postReplicatedSite(t, gin.H{
		"content": "server {\n    listen 8080;\n}\n", "overwrite": true, "namespace": "production",
	})
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())

	record := loadReplicatedSite(t, db)
	assert.EqualValues(t, 1, record.NamespaceID)
	assert.Empty(t, record.SyncNodeIDs)
}

// An ordinary save states the complete settings, so leaving a field out or
// empty clears it.
func TestOrdinarySaveClearsSettings(t *testing.T) {
	bodies := map[string]gin.H{
		"fields left out": {"content": "server {\n    listen 8080;\n}\n", "overwrite": true},
		"fields empty": {
			"content": "server {\n    listen 8080;\n}\n", "overwrite": true,
			"namespace_id": 0, "sync_node_ids": []uint64{}, "description": "", "dns_records": []model.SiteDNSRecord{},
		},
	}
	for name, body := range bodies {
		t.Run(name, func(t *testing.T) {
			db := setupSiteWithNodeSettings(t)

			response := serveManagedSiteRequest(t, http.MethodPost, "/api/sites/"+replicatedSiteName, body)
			require.Equal(t, http.StatusOK, response.Code, response.Body.String())

			record := loadReplicatedSite(t, db)
			assert.Zero(t, record.NamespaceID)
			assert.Empty(t, record.SyncNodeIDs)
			assert.Empty(t, record.Description)
			assert.Nil(t, record.DNSDomainID)
			assert.Empty(t, record.DNSRecords)
		})
	}
}

func TestSaveSiteRejectsLongDescription(t *testing.T) {
	setupSiteWithNodeSettings(t)

	response := serveManagedSiteRequest(t, http.MethodPost, "/api/sites/"+replicatedSiteName, gin.H{
		"content":     "server {\n    listen 8080;\n}\n",
		"overwrite":   true,
		"description": string(bytes.Repeat([]byte("a"), 501)),
	})
	assert.Equal(t, http.StatusNotAcceptable, response.Code)
}

// The node that receives a replicated save says whether the change is live.
func TestSaveSiteReportsApplyState(t *testing.T) {
	remote := func(t *testing.T, db *gorm.DB) {
		require.NoError(t, db.Model(&model.Namespace{}).Where("id = 1").
			Update("deploy_mode", model.DeployModeRemote).Error)
	}
	cases := []struct {
		name    string
		enabled bool
		action  string
		prepare func(t *testing.T, db *gorm.DB)
		want    string
	}{
		{name: "reloaded", enabled: true, action: model.PostSyncActionReloadNginx, want: "applied"},
		{name: "only staged", enabled: true, want: "reload_pending"},
		{name: "not enabled", action: model.PostSyncActionReloadNginx, want: "not_enabled"},
		{
			name: "namespace that deploys to other nodes only", enabled: true,
			action: model.PostSyncActionReloadNginx, prepare: remote, want: "not_enabled",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db := setupManagedSiteAPITest(t, replicatedSiteName, "", tc.enabled)
			if tc.prepare != nil {
				tc.prepare(t, db)
			}
			response := postReplicatedSite(t, gin.H{
				"content": "server {\n    listen 8080;\n}\n", "overwrite": true,
				"post_action": tc.action, "namespace": "production",
			})
			require.Equal(t, http.StatusOK, response.Code, response.Body.String())

			var body map[string]any
			require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
			assert.Equal(t, tc.want, body["apply_state"])
		})
	}

	// Reading a site says nothing about it.
	setupManagedSiteAPITest(t, replicatedSiteName, "", true)
	response := serveManagedSiteRequest(t, http.MethodGet, "/api/sites/"+replicatedSiteName, nil)
	require.Equal(t, http.StatusOK, response.Code)
	assert.NotContains(t, response.Body.String(), "apply_state")
}
