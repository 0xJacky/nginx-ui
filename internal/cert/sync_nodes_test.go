package cert

import (
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/testpoll"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupSyncNodesTest(t *testing.T) (*gorm.DB, *model.Cert) {
	t.Helper()
	db := withDelegationDB(t)
	// The connections of an in-memory database lock whole tables against each
	// other, and the syncs write their notifications while the test reads.
	pool, err := db.DB()
	require.NoError(t, err)
	pool.SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(&model.ExternalNotify{}))
	confDir := withSyncConfDir(t, map[string]string{
		"ssl/example.com/fullchain.cer": "cert",
		"ssl/example.com/private.key":   "key",
	})
	return db, &model.Cert{
		Name:                  "example.com",
		SSLCertificatePath:    filepath.Join(confDir, "ssl/example.com/fullchain.cer"),
		SSLCertificateKeyPath: filepath.Join(confDir, "ssl/example.com/private.key"),
	}
}

func notifications(t *testing.T, db *gorm.DB, kind model.NotificationType) (found []model.Notification) {
	t.Helper()
	require.NoError(t, db.Where("type = ?", kind).Find(&found).Error)
	return found
}

func redirectToLogin(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "/login", http.StatusTemporaryRedirect)
}

func TestSyncToRemoteServerReportsAFailureOnce(t *testing.T) {
	for name, tc := range map[string]struct {
		answer http.HandlerFunc
		want   string
	}{
		"redirect": {redirectToLogin, "check the URL of the node"},
		"refusal":  {func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNotAcceptable) }, "%{node_name} failed"},
	} {
		t.Run(name, func(t *testing.T) {
			db, certModel := setupSyncNodesTest(t)
			_, node := newFakeNode(t, db, tc.answer)
			certModel.SyncNodeIds = []uint64{node.ID}

			require.NoError(t, SyncToRemoteServer(certModel))

			require.Eventually(t, func() bool {
				return len(notifications(t, db, model.NotificationError)) == 1
			}, 5*time.Second, 10*time.Millisecond)
			testpoll.Never(t, func() bool {
				return len(notifications(t, db, model.NotificationError)) > 1
			}, 200*time.Millisecond, 20*time.Millisecond)
			found := notifications(t, db, model.NotificationError)[0]
			require.Equal(t, "Sync Certificate Error", found.Title)
			require.Contains(t, found.Content, tc.want)
		})
	}
}

// The caller reports the error of a certificate issued for a node, so the sync
// raises no notification of its own.
func TestSyncToRemoteServerReturnsTheRedirectOfADelegatedCertificate(t *testing.T) {
	db, certModel := setupSyncNodesTest(t)
	_, node := newFakeNode(t, db, redirectToLogin)
	certModel.DelegatedNodeID = node.ID

	require.ErrorContains(t, SyncToRemoteServer(certModel), "check the URL of the node")
	testpoll.Never(t, func() bool {
		return len(notifications(t, db, model.NotificationError)) > 0
	}, 200*time.Millisecond, 20*time.Millisecond)
}

func (f *fakeNode) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.requests)
}

func TestSyncToRemoteServerSkipsDisabledNodes(t *testing.T) {
	db, certModel := setupSyncNodesTest(t)
	enabled, enabledNode := newFakeNode(t, db, nil)
	disabled, disabledNode := newFakeNode(t, db, nil)
	require.NoError(t, db.Model(disabledNode).Update("enabled", false).Error)
	certModel.SyncNodeIds = []uint64{enabledNode.ID, disabledNode.ID}
	require.NoError(t, db.Create(certModel).Error)

	require.NoError(t, SyncToRemoteServer(certModel))

	require.Eventually(t, func() bool {
		return len(notifications(t, db, model.NotificationSuccess)) == 1
	}, 5*time.Second, 10*time.Millisecond)
	require.Equal(t, 1, enabled.count())
	require.Zero(t, disabled.count())
	require.Empty(t, notifications(t, db, model.NotificationError))

	// The disabled node stays a sync target, so a later sync reaches it.
	var stored model.Cert
	require.NoError(t, db.First(&stored, certModel.ID).Error)
	require.Equal(t, []uint64{enabledNode.ID, disabledNode.ID}, stored.SyncNodeIds)
	require.NoError(t, db.Model(disabledNode).Update("enabled", true).Error)
	require.NoError(t, SyncToRemoteServer(&stored))
	require.Eventually(t, func() bool {
		return len(notifications(t, db, model.NotificationSuccess)) == 3
	}, 5*time.Second, 10*time.Millisecond)
	require.Equal(t, 1, disabled.count())
}

func TestSyncToRemoteServerSkipsTheDisabledNodeOfADelegatedCertificate(t *testing.T) {
	db, certModel := setupSyncNodesTest(t)
	fake, node := newFakeNode(t, db, nil)
	require.NoError(t, db.Model(node).Update("enabled", false).Error)
	certModel.DelegatedNodeID = node.ID

	require.NoError(t, SyncToRemoteServer(certModel))
	require.Zero(t, fake.count())
	require.Empty(t, notifications(t, db, model.NotificationError))

	require.NoError(t, db.Model(node).Update("enabled", true).Error)
	require.NoError(t, SyncToRemoteServer(certModel))
	require.Equal(t, 1, fake.count())
}
