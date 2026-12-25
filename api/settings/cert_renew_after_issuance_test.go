package settings

import (
	"encoding/json"
	"net/http"
	"testing"

	appsettings "github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSaveSettingsStoresRenewAfterIssuanceDays(t *testing.T) {
	for body, want := range map[string]int{
		`{"renew_after_issuance_days":0}`:   0,
		`{"renew_after_issuance_days":1}`:   1,
		`{"renew_after_issuance_days":365}`: 365,
		// A client that does not know the setting keeps it.
		`{"renewal_interval":14}`: 20,
	} {
		t.Run(body, func(t *testing.T) {
			confPath := useCertSettings(t)
			appsettings.CertSettings.RenewAfterIssuanceDays = 20

			w := postSection(t, "cert", body)
			require.Equal(t, http.StatusOK, w.Code, w.Body.String())
			assert.Equal(t, want, appsettings.CertSettings.RenewAfterIssuanceDays)

			stored, err := loadWrittenSettings(t, confPath).Section("cert").Key("RenewAfterIssuanceDays").Int()
			require.NoError(t, err)
			assert.Equal(t, want, stored)
			var response map[string]any
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &response))
			assert.EqualValues(t, want, response["renew_after_issuance_days"])
		})
	}
}

func TestSaveSettingsRefusesRenewAfterIssuanceDaysOutOfRange(t *testing.T) {
	for _, value := range []string{"-1", "366"} {
		t.Run(value, func(t *testing.T) {
			useCertSettings(t)
			appsettings.CertSettings.RenewAfterIssuanceDays = 20

			w := postSection(t, "cert", `{"renew_after_issuance_days":`+value+`}`)
			require.Equal(t, http.StatusNotAcceptable, w.Code, w.Body.String())
			assert.Contains(t, w.Body.String(), "renew_after_issuance_days")

			w = postSettings(t, `{"cert":{"renew_after_issuance_days":`+value+`}}`)
			require.Equal(t, http.StatusNotAcceptable, w.Code, w.Body.String())
			assert.Equal(t, 20, appsettings.CertSettings.RenewAfterIssuanceDays)
		})
	}
}
