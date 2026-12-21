package model

import (
	"context"
	"encoding/base64"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/acmetest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func acmeUserPublicKey(u *AcmeUser) string {
	return acmetest.PublicKey(u.Key.X, u.Key.Y)
}

// registeredAcmeUser returns a user with an account the stand-in CA has
// registered.
func registeredAcmeUser(t *testing.T, ca *acmetest.CA) *AcmeUser {
	t.Helper()
	user := &AcmeUser{Name: "user", Email: "user@example.com", CADir: ca.DirectoryURL()}
	require.NoError(t, user.Register())
	require.NotEmpty(t, user.Registration.URI)
	require.Equal(t, ca.AccountKey(user.Registration.URI), acmeUserPublicKey(user), "the key belongs to the account")
	return user
}

// A failed registration must keep the account of the user. Storing the new key
// with the old account URL breaks every later request of the account, while
// the user still shows it as valid (issue #2255).
func TestAcmeUserRegisterKeepsTheAccountWhenItFails(t *testing.T) {
	failures := []struct {
		name   string
		answer acmetest.Answer
		caDir  func(t testing.TB) string
	}{
		{name: "rate limited for hours", answer: acmetest.RateLimited("120960")},
		{name: "rate limited without Retry-After", answer: acmetest.RateLimited("")},
		{name: "refused by the CA", answer: acmetest.Unauthorized()},
		{name: "CA unreachable", caDir: acmetest.UnreachableDirectoryURL},
	}
	for _, failure := range failures {
		t.Run(failure.name, func(t *testing.T) {
			ca := acmetest.New(t)
			user := registeredAcmeUser(t, ca)
			before := *user
			ca.Refuse(failure.answer)
			if failure.caDir != nil {
				user.CADir = failure.caDir(t)
				before.CADir = user.CADir
			}

			require.Error(t, user.Register())

			assert.Equal(t, before.Registration, user.Registration)
			assert.Equal(t, acmeUserPublicKey(&before), acmeUserPublicKey(user), "the key of the account")
			assert.Zero(t, before.Key.D.Cmp(user.Key.D), "the private key of the account")
		})
	}
}

func TestAcmeUserRegisterStoresTheNewAccount(t *testing.T) {
	ca := acmetest.New(t)
	user := registeredAcmeUser(t, ca)
	previous := *user

	require.NoError(t, user.Register())

	assert.NotEqual(t, previous.Registration.URI, user.Registration.URI)
	assert.NotEqual(t, acmeUserPublicKey(&previous), acmeUserPublicKey(user))
	assert.Equal(t, ca.AccountKey(user.Registration.URI), acmeUserPublicKey(user), "the new key belongs to the new account")
	assert.Equal(t, "valid", user.Registration.Body.Status)
}

func TestAcmeUserRegisterWithExternalAccountBinding(t *testing.T) {
	ca := acmetest.New(t)
	user := &AcmeUser{
		Name: "eab", Email: "eab@example.com", CADir: ca.DirectoryURL(),
		EABKeyID: "kid-1", EABHMACKey: base64.RawURLEncoding.EncodeToString([]byte("made-up-hmac-key-of-32-bytes-len")),
	}

	require.NoError(t, user.Register())

	assert.Equal(t, ca.AccountKey(user.Registration.URI), acmeUserPublicKey(user))
	assert.True(t, ca.BoundToExternalAccount(user.Registration.URI))
}

// The context ends the wait for a CA that does not answer, and the account of
// the user stays as it was.
func TestAcmeUserRegisterContextStopsWaitingWhenTheContextEnds(t *testing.T) {
	ca := acmetest.New(t)
	user := registeredAcmeUser(t, ca)
	before := *user
	release := ca.Hold()
	defer release()

	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan error, 1)
	go func() { result <- user.RegisterContext(ctx) }()
	select {
	case <-ca.Arrived():
	case <-time.After(10 * time.Second):
		t.Fatal("no request for a new account")
	}
	cancel()

	select {
	case err := <-result:
		require.ErrorIs(t, err, context.Canceled)
	case <-time.After(10 * time.Second):
		t.Fatal("the registration still waits for the CA")
	}
	assert.Equal(t, before.Registration, user.Registration)
	assert.Equal(t, acmeUserPublicKey(&before), acmeUserPublicKey(user))
}
