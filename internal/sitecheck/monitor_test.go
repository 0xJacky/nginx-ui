package sitecheck

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/testdb"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func setupMonitorTest(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(testdb.DSN(t)), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.Site{}, &model.SiteConfig{}, &model.SiteHealthAlertState{},
		&model.Notification{}, &model.ExternalNotify{}))

	originalDB, originalSite, originalSiteConfig := model.UseDB(), query.Site, query.SiteConfig
	originalNotification, originalExternalNotify := query.Notification, query.ExternalNotify
	originalEnabled, originalConfigDir := settings.SiteCheckSettings.Enabled, settings.NginxSettings.ConfigDir
	model.Use(db)
	q := query.Use(db)
	query.Site, query.SiteConfig = &q.Site, &q.SiteConfig
	query.Notification, query.ExternalNotify = &q.Notification, &q.ExternalNotify
	settings.SiteCheckSettings.Enabled = true
	settings.NginxSettings.ConfigDir = t.TempDir()
	t.Cleanup(func() {
		model.Use(originalDB)
		query.Site, query.SiteConfig = originalSite, originalSiteConfig
		query.Notification, query.ExternalNotify = originalNotification, originalExternalNotify
		settings.SiteCheckSettings.Enabled, settings.NginxSettings.ConfigDir = originalEnabled, originalConfigDir
	})
	return db
}

func TestCreateMonitorValidatesTheTarget(t *testing.T) {
	setupMonitorTest(t)

	monitor, err := CreateMonitor("  ", " https://status.example.com/health?full=1 ")
	require.NoError(t, err)
	assert.Equal(t, "status.example.com", monitor.SiteName)
	assert.Equal(t, "https://status.example.com/health?full=1", monitor.GetURL())
	assert.Equal(t, "status.example.com:443", monitor.Host)
	assert.True(t, monitor.External)
	assert.True(t, monitor.HealthCheckEnabled)
	assert.Equal(t, "https", monitor.HealthCheckConfig.Protocol)

	for _, rawURL := range []string{"", "example.com", "ftp://example.com", "https://user:pw@example.com", "https://example.com/#top", "http://example.com:99999"} {
		_, err = CreateMonitor("name", rawURL)
		assert.ErrorContains(t, err, "invalid monitor URL", rawURL)
	}
	for _, name := range []string{"two\nlines", strings.Repeat("a", 101)} {
		_, err = CreateMonitor(name, "https://example.com")
		assert.ErrorIs(t, err, ErrInvalidMonitorName)
	}
}

// The upkeep of the entries of indexed sites deletes, merges and renames rows.
// None of it may reach a monitor or its alert state.
func TestSiteUpkeepKeepsMonitors(t *testing.T) {
	db := setupMonitorTest(t)

	monitor, err := CreateMonitor("Status page", "https://shared.example.com/health")
	require.NoError(t, err)
	twin, err := CreateMonitor("Status page", "https://shared.example.com/health")
	require.NoError(t, err)
	require.NotEqual(t, monitor.SiteKey, twin.SiteKey)

	require.NoError(t, db.Create(&model.SiteHealthAlertState{SiteKey: monitor.SiteKey, ConsecutiveFailures: 3}).Error)
	require.NoError(t, db.Create(&model.SiteHealthAlertState{SiteKey: "#7|https://shared.example.com:443"}).Error)
	// Two rows of one index are what triggers the full reset.
	for _, host := range []string{"shared.example.com:443", "other.example.com:443"} {
		require.NoError(t, db.Create(&model.SiteConfig{SiteIndex: 7, SiteKey: "#7|https://" + host, Host: host, Scheme: "https"}).Error)
	}

	assert.Zero(t, countSiteConfigsWithEmptyIndex())
	reconcileSiteConfigSiteIDsIfDirty()
	require.NoError(t, resetAllSiteCheckTables("test"))
	_, _, _, err = upgradeSiteConfigAssociations()
	require.NoError(t, err)

	var remaining []model.SiteConfig
	require.NoError(t, db.Order("id").Find(&remaining).Error)
	require.Len(t, remaining, 2)
	assert.Equal(t, monitor.SiteKey, remaining[0].SiteKey)
	assert.Equal(t, twin.SiteKey, remaining[1].SiteKey)
	assert.Equal(t, "Status page", remaining[0].SiteName)
	assert.Zero(t, remaining[0].SiteIndex)

	var states []model.SiteHealthAlertState
	require.NoError(t, db.Find(&states).Error)
	require.Len(t, states, 1)
	assert.Equal(t, monitor.SiteKey, states[0].SiteKey)

	// A site that now serves the host gets an entry of its own.
	site := getOrCreateSiteConfigForURL("shared.conf", "https://shared.example.com")
	assert.NotEqual(t, monitor.ID, site.ID)
	assert.False(t, site.External)
}

// Rows from before monitors existed belong to indexed sites.
func TestExistingRowsAreNotMonitorsAfterTheUpgrade(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(testdb.DSN(t)), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.SiteConfig{}))
	require.NoError(t, db.Migrator().DropIndex(&model.SiteConfig{}, "External"))
	require.NoError(t, db.Migrator().DropColumn(&model.SiteConfig{}, "External"))
	require.NoError(t, db.Exec("INSERT INTO site_configs (site_key, host) VALUES ('old', 'old.example.com:80')").Error)

	require.NoError(t, db.AutoMigrate(&model.SiteConfig{}))
	var indexed int64
	require.NoError(t, db.Model(&model.SiteConfig{}).Scopes(indexedSitesOnly).Count(&indexed).Error)
	assert.Equal(t, int64(1), indexed)
}

func TestMonitorsAreCheckedByTheirOwnURL(t *testing.T) {
	db := setupMonitorTest(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/broken" {
			w.WriteHeader(http.StatusBadGateway)
		}
	}))
	defer server.Close()

	healthy, err := CreateMonitor("healthy", server.URL+"/ok")
	require.NoError(t, err)
	broken, err := CreateMonitor("broken", server.URL+"/broken")
	require.NoError(t, err)
	require.NoError(t, db.Model(broken).Select("HealthCheckAlert").Updates(&model.SiteConfig{
		HealthCheckAlert: &model.SiteHealthAlertConfig{Enabled: true, StatusCodes: []int{502}, FailureThreshold: 1},
	}).Error)

	checker := NewSiteChecker(DefaultCheckOptions())
	checker.CollectSites()
	require.Equal(t, 2, checker.GetSiteCount())
	checker.CheckAllSites(context.Background())

	sites := checker.GetSites()
	assert.Equal(t, StatusOnline, sites[healthy.SiteKey].Status, sites[healthy.SiteKey].Error)
	assert.Equal(t, server.URL+"/ok", sites[healthy.SiteKey].GetURL())
	assert.Equal(t, http.StatusBadGateway, sites[broken.SiteKey].StatusCode)
	assertNotificationCount(t, db, 1)

	// Deleting one removes its row, its alert state and its card.
	staleResult := sites[broken.SiteKey]
	require.NoError(t, DeleteMonitor(broken.ID))
	checker.CollectSites()
	assert.Equal(t, 1, checker.GetSiteCount())
	var rows int64
	require.NoError(t, db.Unscoped().Model(&model.SiteConfig{}).Where("id = ?", broken.ID).Count(&rows).Error)
	assert.Zero(t, rows)

	// A check that was still running reports nothing.
	evaluateSiteHealthAlert(&staleResult.SiteConfig, staleResult)
	assertNotificationCount(t, db, 1)
	require.NoError(t, db.Unscoped().Model(&model.SiteHealthAlertState{}).Count(&rows).Error)
	assert.Zero(t, rows)

	assert.ErrorIs(t, DeleteMonitor(broken.ID), ErrMonitorNotFound)
}

func TestDeleteMonitorRefusesIndexedSites(t *testing.T) {
	db := setupMonitorTest(t)
	site := &model.SiteConfig{SiteIndex: 1, SiteKey: "#1|http://example.com:80", Host: "example.com:80"}
	require.NoError(t, db.Create(site).Error)
	assert.ErrorIs(t, DeleteMonitor(site.ID), ErrMonitorNotFound)
}

func TestNewMonitorsFollowACustomOrder(t *testing.T) {
	db := setupMonitorTest(t)
	require.NoError(t, db.Create(&model.SiteConfig{SiteIndex: 1, SiteKey: "a", Host: "a.example.com:80", CustomOrder: 4}).Error)
	first, err := CreateMonitor("twin b", "https://twin.example.com")
	require.NoError(t, err)
	second, err := CreateMonitor("twin a", "https://twin.example.com")
	require.NoError(t, err)
	assert.Equal(t, 5, first.CustomOrder)
	assert.Equal(t, 6, second.CustomOrder)

	// Two monitors of one URL keep their own place.
	ordered := applyCustomOrdering([]*SiteInfo{{SiteConfig: *second, Name: "b"}, {SiteConfig: *first, Name: "a"}})
	assert.Equal(t, first.ID, ordered[0].ID)
}
