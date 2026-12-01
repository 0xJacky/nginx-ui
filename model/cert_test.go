package model

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/testdb"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func setupCertTestDB(t *testing.T) *gorm.DB {
	t.Helper()

	db, err := gorm.Open(
		sqlite.Open(testdb.DSN(t)),
		&gorm.Config{Logger: logger.Default.LogMode(logger.Silent)},
	)
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&Cert{}))

	previousDB := UseDB()
	Use(db)
	t.Cleanup(func() {
		Use(previousDB)
	})

	return db
}

func setupCertNginxConfDir(t *testing.T) string {
	t.Helper()

	confDir := t.TempDir()
	previous := settings.NginxSettings.ConfigDir
	settings.NginxSettings.ConfigDir = confDir
	t.Cleanup(func() {
		settings.NginxSettings.ConfigDir = previous
	})
	return confDir
}

func TestGetAutoCertListIncludesStandaloneIPAndExcludesDisabledSites(t *testing.T) {
	db := setupCertTestDB(t)
	confDir := setupCertNginxConfDir(t)

	availableDir := filepath.Join(confDir, "sites-available")
	enabledDir := filepath.Join(confDir, "sites-enabled")
	require.NoError(t, os.MkdirAll(availableDir, 0o755))
	require.NoError(t, os.MkdirAll(enabledDir, 0o755))

	require.NoError(t, os.WriteFile(filepath.Join(availableDir, "enabled.conf"), nil, 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(enabledDir, "enabled.conf"), nil, 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(availableDir, "disabled.conf"), nil, 0o644))

	require.NoError(t, db.Create([]*Cert{
		{
			Name:            "203.0.113.8",
			Filename:        "203.0.113.8",
			Domains:         []string{"203.0.113.8"},
			AutoCert:        AutoCertEnabled,
			ChallengeMethod: CertChallengeMethodHTTP01,
			Profile:         "shortlived",
		},
		{
			Name:            "enabled.conf",
			Filename:        "enabled.conf",
			Domains:         []string{"enabled.example.com"},
			AutoCert:        AutoCertEnabled,
			ChallengeMethod: CertChallengeMethodHTTP01,
		},
		{
			Name:            "disabled.conf",
			Filename:        "disabled.conf",
			Domains:         []string{"disabled.example.com"},
			AutoCert:        AutoCertEnabled,
			ChallengeMethod: CertChallengeMethodHTTP01,
		},
		{
			Name:            "dns-disabled.conf",
			Filename:        "disabled.conf",
			Domains:         []string{"*.example.com"},
			AutoCert:        AutoCertEnabled,
			ChallengeMethod: CertChallengeMethodDNS01,
		},
		{
			Name:            "paused.conf",
			Filename:        "enabled.conf",
			Domains:         []string{"paused.example.com"},
			AutoCert:        AutoCertPaused,
			ChallengeMethod: CertChallengeMethodHTTP01,
		},
	}).Error)

	got := GetAutoCertList()
	names := make([]string, 0, len(got))
	for _, c := range got {
		names = append(names, c.Name)
	}
	require.ElementsMatch(t, []string{"203.0.113.8", "enabled.conf", "dns-disabled.conf"}, names)
}

func TestGetAutoCertListWithoutSitesDirectories(t *testing.T) {
	db := setupCertTestDB(t)
	_ = setupCertNginxConfDir(t)

	require.NoError(t, db.Create(&Cert{
		Name:            "198.51.100.10",
		Filename:        "198.51.100.10",
		Domains:         []string{"198.51.100.10"},
		AutoCert:        AutoCertEnabled,
		ChallengeMethod: CertChallengeMethodHTTP01,
		Profile:         "shortlived",
	}).Error)

	got := GetAutoCertList()
	require.Len(t, got, 1)
	require.Equal(t, "198.51.100.10", got[0].Name)
}
