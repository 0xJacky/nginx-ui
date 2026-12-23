package certificate

import (
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/cert"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The panic is a real one inside the order, before the CA is contacted.
func TestIssueCertReportsAPanicOfTheOrder(t *testing.T) {
	db := setupCertTestDB(t)
	users := query.AcmeUser
	query.AcmeUser = nil
	t.Cleanup(func() { query.AcmeUser = users })

	resp := issueOverWebSocketMessages(t, cert.ConfigPayload{
		ServerName: []string{"example.com"}, ChallengeMethod: cert.DNS01, ACMEUserID: 1,
	}, issueCertificate)

	last := resp[len(resp)-1]
	assert.Equal(t, Error, last.Status)
	assert.Equal(t, cert.ErrIssueInterrupted.Error(), last.Message)
	require.NotNil(t, last.Error)
	assert.EqualValues(t, 50075, last.Error.Code)
	for _, message := range resp {
		assert.NotEqual(t, Success, message.Status)
	}
	var record model.Cert
	require.NoError(t, db.First(&record).Error)
	assert.Equal(t, model.CertStatusFailure, record.Status)
	assert.Equal(t, cert.ErrIssueInterrupted.Error(), record.LastError)
}
