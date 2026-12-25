package convert

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/nodeauth"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/require"
)

// A disabled node gets no request, but stays a sync target of the group, so it
// receives the group once it is enabled and the group is saved.
func TestConvertKeepsADisabledNodeAsSyncTarget(t *testing.T) {
	confDir := setupConvertTest(t)
	sitePath := enabledSite(t, confDir, "legacy.test", legacySite)

	originalSecret, originalInstanceID := settings.CryptoSettings.Secret, settings.NodeSettings.InstanceID
	t.Cleanup(func() {
		settings.CryptoSettings.Secret, settings.NodeSettings.InstanceID = originalSecret, originalInstanceID
	})
	settings.CryptoSettings.Secret = "upstream-convert-disabled-test-root"
	settings.NodeSettings.InstanceID = "44444444-4444-4444-8444-444444444444"

	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { requests.Add(1) }))
	t.Cleanup(server.Close)

	picked := &model.Node{Name: "picked", URL: server.URL, AuthMethod: model.NodeAuthMethodLegacy}
	inherited := &model.Node{Name: "inherited", URL: server.URL, AuthMethod: model.NodeAuthMethodLegacy}
	require.NoError(t, model.UseDB().Create(picked).Error)
	require.NoError(t, model.UseDB().Create(inherited).Error)
	for _, node := range []*model.Node{picked, inherited} {
		secret, err := nodeauth.EncryptPrivateCredential(nodeauth.LegacyCredentialPurpose(node.ID), []byte("node-secret"))
		require.NoError(t, err)
		require.NoError(t, model.UseDB().Model(node).Update("encrypted_legacy_secret", secret).Error)
	}
	namespace := &model.Namespace{Name: "edge", SyncNodeIds: []uint64{inherited.ID}}
	require.NoError(t, model.UseDB().Create(namespace).Error)
	require.NoError(t, query.Site.Create(&model.Site{
		Path: sitePath, SyncNodeIDs: []uint64{picked.ID}, NamespaceID: namespace.ID,
	}))

	_, err := Convert(context.Background(), Request{Site: "legacy.test", Upstream: "legacy_pool"}, "admin")
	require.NoError(t, err)
	WaitForSync()

	require.Zero(t, requests.Load())
	var groups []*model.Config
	require.NoError(t, model.UseDB().Find(&groups).Error)
	require.Len(t, groups, 1)
	require.ElementsMatch(t, []uint64{picked.ID, inherited.ID}, groups[0].SyncNodeIds)
	require.True(t, groups[0].SyncOverwrite)
}
