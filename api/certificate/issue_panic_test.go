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

	// The log lines are sent by another goroutine, so the outcome is not
	// necessarily the last message.
	var outcomes []IssueCertResponse
	for _, message := range resp {
		if message.Status != "" {
			outcomes = append(outcomes, message)
		}
	}
	require.Len(t, outcomes, 1)
	assert.Equal(t, Error, outcomes[0].Status)
	assert.Equal(t, cert.ErrIssueInterrupted.Error(), outcomes[0].Message)
	require.NotNil(t, outcomes[0].Error)
	assert.EqualValues(t, 50075, outcomes[0].Error.Code)
	var record model.Cert
	require.NoError(t, db.First(&record).Error)
	assert.Equal(t, model.CertStatusFailure, record.Status)
	assert.Equal(t, cert.ErrIssueInterrupted.Error(), record.LastError)
}
