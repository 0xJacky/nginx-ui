package cert

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"errors"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/cert/dns"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/go-acme/lego/v5/acme"
	"github.com/go-acme/lego/v5/challenge"
	"github.com/go-acme/lego/v5/challenge/dns01"
	"github.com/stretchr/testify/require"
)

// ownerSource records the configuration an issuance hands to the source and
// then refuses it.
type ownerSource struct {
	code     string
	received []dns.Configuration
}

var errOwnerSource = errors.New("refused by the owner source")

func (s *ownerSource) Providers() []dns.ProviderInfo {
	return []dns.ProviderInfo{{Name: "Owner", Code: s.code, PluginID: "com.example.owner", DNS01: true}}
}

func (s *ownerSource) NewChallengeProvider(_ context.Context, _ string, cfg dns.Configuration, _ map[string]any) (challenge.Provider, []dns01.ChallengeOption, func(), error) {
	s.received = append(s.received, cfg)
	return nil, nil, func() {}, errOwnerSource
}

// An issuance by hand and a renewal in the background both tell the source
// which plugin the credential was saved for, and whether that was decided.
func TestIssuePassesTheCredentialOwner(t *testing.T) {
	db := newRevokeDB(t)
	require.NoError(t, db.AutoMigrate(&model.DnsCredential{}))
	server, _ := newRefusingACMEServer(t, acme.UnauthorizedErrorType)
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	user := &model.AcmeUser{
		Name: "test", Email: "test@example.com", CADir: server.URL + "/directory",
		Registration: model.AcmeRegistration{URI: server.URL + "/account/1"},
		Key:          model.PrivateKey{X: key.X, Y: key.Y, D: key.D},
	}
	require.NoError(t, db.Create(user).Error)
	source := &ownerSource{code: "issue-owner"}
	dns.RegisterSource(source)

	for name, owner := range map[string]dns.Config{
		"plugin":        {PluginID: "com.example.owner", OwnerRecorded: true},
		"no plugin":     {OwnerRecorded: true},
		"older version": {},
	} {
		t.Run(name, func(t *testing.T) {
			owner.Code = source.code
			owner.Configuration = &dns.Configuration{Credentials: map[string]string{"TOKEN": "secret"}}
			credential := &model.DnsCredential{Name: "account", ProviderCode: source.code, Config: &owner}
			require.NoError(t, db.Create(credential).Error)
			record := &model.Cert{
				Name: "example.com", Domains: []string{"example.com"}, ACMEUserID: user.ID,
				ChallengeMethod: DNS01, DnsCredentialID: credential.ID,
			}

			for label, payload := range map[string]*ConfigPayload{
				"by hand": {ServerName: record.Domains, ACMEUserID: user.ID, ChallengeMethod: DNS01, DNSCredentialID: credential.ID},
				"renewal": newAutoRenewPayload(record, &Info{NotBefore: time.Now()}, ""),
			} {
				source.received = nil
				certLogger := NewLogger()
				err := issue(payload, certLogger)
				certLogger.Close()
				require.ErrorContains(t, err, errOwnerSource.Error(), label)
				require.Len(t, source.received, 1, label)
				require.Equal(t, owner.PluginID, source.received[0].PluginID, label)
				require.Equal(t, owner.OwnerRecorded, source.received[0].OwnerRecorded, label)
				require.Equal(t, "secret", source.received[0].Credentials["TOKEN"], label)
			}
		})
	}
}
