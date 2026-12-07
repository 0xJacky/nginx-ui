package cert

import (
	"path/filepath"
	"testing"

	"github.com/0xJacky/Nginx-UI/model"
	"github.com/go-acme/lego/v5/certcrypto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The user's switch replaces whatever was recorded about an earlier switch
// by Nginx UI, in both directions.
func TestSetAutoRenewalMakesTheStateTheUsers(t *testing.T) {
	for _, disabledBy := range []string{
		model.AutoCertDisabledByUser, model.AutoCertDisabledByIngress, model.AutoCertDisabledByImport,
	} {
		for _, enabled := range []bool{true, false} {
			db := setupTestDB(t)
			record := &model.Cert{
				Name: "example.com", Domains: []string{"example.com"}, ChallengeMethod: HTTP01,
				AutoCert: model.AutoCertDisabled, AutoCertDisabledBy: disabledBy,
			}
			require.NoError(t, db.Create(record).Error)

			require.NoError(t, SetAutoRenewal(record, enabled))

			want := model.AutoCertDisabled
			if enabled {
				want = model.AutoCertEnabled
			}
			var stored model.Cert
			require.NoError(t, db.First(&stored, record.ID).Error)
			assert.Equal(t, want, stored.AutoCert)
			assert.Equal(t, model.AutoCertDisabledByUser, stored.AutoCertDisabledBy)
			assert.Equal(t, want, record.AutoCert)
			assert.Equal(t, model.AutoCertDisabledByUser, record.AutoCertDisabledBy)
			assert.False(t, stored.AutoRenewalDisabledBySystem())
		}
	}
}

// An import records itself only when it is what switches the renewal off.
func TestImportRecordsThatItSwitchedTheRenewalOff(t *testing.T) {
	tests := []struct {
		name       string
		autoCert   int
		disabledBy string
		want       string
	}{
		{"renewing record", model.AutoCertEnabled, "", model.AutoCertDisabledByImport},
		{"paused record", model.AutoCertPaused, "", model.AutoCertDisabledByImport},
		{"record that never renewed", 0, "", model.AutoCertDisabledByImport},
		{"switched off by the user", model.AutoCertDisabled, model.AutoCertDisabledByUser, model.AutoCertDisabledByUser},
		{"switched off by the ingress controller", model.AutoCertDisabled, model.AutoCertDisabledByIngress, model.AutoCertDisabledByIngress},
		{"imported before", model.AutoCertDisabled, model.AutoCertDisabledByImport, model.AutoCertDisabledByImport},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db := setupTestDB(t)
			confDir := withImportTestNginxConfigDir(t)
			name := "example.internal"
			existing := &model.Cert{
				Name: name, Domains: []string{name}, ChallengeMethod: HTTP01,
				AutoCert: tt.autoCert, AutoCertDisabledBy: tt.disabledBy,
			}
			require.NoError(t, db.Create(existing).Error)

			dir := filepath.Join(confDir, "ssl", name)
			writeImportTestPair(t, dir, []string{"fullchain.pem"}, []string{"privkey.pem"})
			imported, err := ImportExistingCertificate(ImportCertificateOptions{
				Name:     name,
				CertPath: filepath.Join(dir, "fullchain.pem"),
				KeyPath:  filepath.Join(dir, "privkey.pem"),
			})
			require.NoError(t, err)
			require.Equal(t, existing.ID, imported.ID)
			assert.Equal(t, model.AutoCertDisabled, imported.AutoCert)
			assert.Equal(t, tt.want, imported.AutoCertDisabledBy)

			var stored model.Cert
			require.NoError(t, db.First(&stored, existing.ID).Error)
			assert.Equal(t, model.AutoCertDisabled, stored.AutoCert)
			assert.Equal(t, tt.want, stored.AutoCertDisabledBy)
			assert.Equal(t, HTTP01, stored.ChallengeMethod, "the import keeps the challenge of the record")
		})
	}

	t.Run("new record", func(t *testing.T) {
		setupTestDB(t)
		confDir := withImportTestNginxConfigDir(t)
		dir := filepath.Join(confDir, "ssl", "new.internal")
		writeImportTestPair(t, dir, []string{"fullchain.pem"}, []string{"privkey.pem"})
		imported, err := ImportExistingCertificate(ImportCertificateOptions{
			Name:     "new.internal",
			CertPath: filepath.Join(dir, "fullchain.pem"),
			KeyPath:  filepath.Join(dir, "privkey.pem"),
		})
		require.NoError(t, err)
		assert.Equal(t, model.AutoCertDisabled, imported.AutoCert)
		// The record never renewed, so nothing was switched off.
		assert.Equal(t, model.AutoCertDisabledByUser, imported.AutoCertDisabledBy)
	})
}

// An issuance that turns the renewal on forgets who switched it off. The
// reissue of an advisory fix keeps the renewal state and, with it, who
// switched it off.
func TestPersistCertDraftMaintainsWhoSwitchedTheRenewalOff(t *testing.T) {
	tests := []struct {
		name           string
		autoCert       int
		disabledBy     string
		keep           bool
		wantAutoCert   int
		wantDisabledBy string
	}{
		{"ordinary issuance over a user switch", model.AutoCertDisabled, model.AutoCertDisabledByUser, false,
			model.AutoCertEnabled, model.AutoCertDisabledByUser},
		{"ordinary issuance over an ingress switch", model.AutoCertDisabled, model.AutoCertDisabledByIngress, false,
			model.AutoCertEnabled, model.AutoCertDisabledByUser},
		{"ordinary issuance over an import", model.AutoCertDisabled, model.AutoCertDisabledByImport, false,
			model.AutoCertEnabled, model.AutoCertDisabledByUser},
		{"kept state of a user switch", model.AutoCertDisabled, model.AutoCertDisabledByUser, true,
			model.AutoCertDisabled, model.AutoCertDisabledByUser},
		{"kept state of an ingress switch", model.AutoCertDisabled, model.AutoCertDisabledByIngress, true,
			model.AutoCertDisabled, model.AutoCertDisabledByIngress},
		{"kept state of an import", model.AutoCertDisabled, model.AutoCertDisabledByImport, true,
			model.AutoCertDisabled, model.AutoCertDisabledByImport},
		// The value means nothing outside AutoCertDisabled and is not carried
		// into another state.
		{"kept paused state", model.AutoCertPaused, model.AutoCertDisabledByIngress, true,
			model.AutoCertPaused, model.AutoCertDisabledByUser},
		{"kept state of a renewing record", model.AutoCertEnabled, model.AutoCertDisabledByIngress, true,
			model.AutoCertEnabled, model.AutoCertDisabledByUser},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db := setupTestDB(t)
			existing := &model.Cert{
				Name: "example.com", Filename: "example.com", KeyType: certcrypto.EC256,
				Domains: []string{"example.com"}, ChallengeMethod: HTTP01,
				AutoCert: tt.autoCert, AutoCertDisabledBy: tt.disabledBy,
			}
			require.NoError(t, db.Create(existing).Error)

			draft, err := PersistCertDraft("example.com", &ConfigPayload{
				ServerName:       []string{"example.com"},
				ChallengeMethod:  HTTP01,
				KeyType:          certcrypto.EC256,
				KeepRenewalState: tt.keep,
			})
			require.NoError(t, err)
			require.Equal(t, existing.ID, draft.ID)
			assert.Equal(t, tt.wantAutoCert, draft.AutoCert)
			assert.Equal(t, tt.wantDisabledBy, draft.AutoCertDisabledBy)

			var stored model.Cert
			require.NoError(t, db.First(&stored, existing.ID).Error)
			assert.Equal(t, tt.wantAutoCert, stored.AutoCert)
			assert.Equal(t, tt.wantDisabledBy, stored.AutoCertDisabledBy)
		})
	}

	t.Run("new record", func(t *testing.T) {
		db := setupTestDB(t)
		draft, err := PersistCertDraft("example.com", &ConfigPayload{
			ServerName: []string{"example.com"}, ChallengeMethod: HTTP01, KeyType: certcrypto.EC256,
		})
		require.NoError(t, err)
		var stored model.Cert
		require.NoError(t, db.First(&stored, draft.ID).Error)
		assert.Equal(t, model.AutoCertEnabled, stored.AutoCert)
		assert.Equal(t, model.AutoCertDisabledByUser, stored.AutoCertDisabledBy)
	})
}
