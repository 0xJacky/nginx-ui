package settings

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// An empty AllowedBackends means the default backends, as it did before an
// empty list could be stored: whether app.ini holds the key without a value,
// leaves it out, or the list was saved empty.
func TestAllowedBackendsEmptyMeansDefault(t *testing.T) {
	defaults := []string{"127.0.0.1/32", "::1/128"}

	// At startup the field holds its Go default before app.ini is read.
	for _, stored := range []struct{ name, content string }{
		{"written empty", "[ingress]\nAllowedBackends =\n"},
		{"missing key", "[ingress]\nReconcileIntervalMinutes = 5\n"},
		{"no section", "[app]\n"},
	} {
		t.Run(stored.name, func(t *testing.T) {
			confPath := useIsolatedSettings(t)
			require.NoError(t, os.WriteFile(confPath, []byte(stored.content), 0o600))
			IngressSettings.AllowedBackends = append([]string(nil), defaults...)

			Init(confPath)
			assert.Equal(t, defaults, IngressSettings.GetAllowedBackends())
		})
	}

	for name, empty := range map[string][]string{"saved empty": {}, "saved nil": nil} {
		t.Run(name, func(t *testing.T) {
			confPath := useIsolatedSettings(t)
			require.NoError(t, Update(func() { IngressSettings.AllowedBackends = []string{"10.0.0.0/8"} }))
			assert.Equal(t, []string{"10.0.0.0/8"}, IngressSettings.GetAllowedBackends())

			require.NoError(t, Update(func() { IngressSettings.AllowedBackends = empty }))
			assert.Equal(t, defaults, IngressSettings.GetAllowedBackends(), "after the save")

			Init(confPath)
			assert.Equal(t, defaults, IngressSettings.GetAllowedBackends(), "after a restart")
		})
	}
}

// A list with elements is used as it is, and neither it nor the default
// handed out for an empty one can be changed through the returned slice.
func TestGetAllowedBackends(t *testing.T) {
	ingress := Ingress{AllowedBackends: []string{"10.0.0.0/8"}}
	assert.Equal(t, []string{"10.0.0.0/8"}, ingress.GetAllowedBackends())
	ingress.GetAllowedBackends()[0] = "0.0.0.0/0"
	assert.Equal(t, []string{"10.0.0.0/8"}, ingress.AllowedBackends)

	ingress.AllowedBackends = nil
	got := ingress.GetAllowedBackends()
	got[0] = "0.0.0.0/0"
	assert.Equal(t, []string{"127.0.0.1/32", "::1/128"}, ingress.GetAllowedBackends())
}
