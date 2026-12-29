package user

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/cache"
	"github.com/0xJacky/Nginx-UI/internal/passkey"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTakePasskeyPreAuthSessionIsOneTime(t *testing.T) {
	cache.InitInMemoryCache()
	t.Cleanup(cache.Shutdown)
	sessionID := uuid.NewString()
	session := &passkeyPreAuthSession{UserID: 7, SessionData: &webauthn.SessionData{}}
	cache.Set(buildPasskeyPreAuthKey(sessionID), session, time.Minute)

	actual, ok := takePasskeyPreAuthSession(sessionID)
	require.True(t, ok)
	assert.Equal(t, uint64(7), actual.UserID)
	_, ok = takePasskeyPreAuthSession(sessionID)
	assert.False(t, ok)
}

func TestTakePasskeyPreAuthSessionExpires(t *testing.T) {
	cache.InitInMemoryCache()
	t.Cleanup(cache.Shutdown)
	sessionID := uuid.NewString()
	cache.Set(buildPasskeyPreAuthKey(sessionID), &passkeyPreAuthSession{
		UserID:      9,
		SessionData: &webauthn.SessionData{},
	}, time.Millisecond)

	require.Eventually(t, func() bool {
		_, ok := takePasskeyPreAuthSession(sessionID)
		return !ok
	}, time.Second, 10*time.Millisecond)
}

func TestTakePasskeyPreAuthSessionAllowsOnlyOneConcurrentConsumer(t *testing.T) {
	cache.InitInMemoryCache()
	t.Cleanup(cache.Shutdown)
	sessionID := uuid.NewString()
	cache.Set(buildPasskeyPreAuthKey(sessionID), &passkeyPreAuthSession{
		UserID:      11,
		SessionData: &webauthn.SessionData{},
	}, time.Minute)

	var successful atomic.Int32
	var waitGroup sync.WaitGroup
	for range 16 {
		waitGroup.Add(1)
		go func() {
			defer waitGroup.Done()
			if _, ok := takePasskeyPreAuthSession(sessionID); ok {
				successful.Add(1)
			}
		}()
	}
	waitGroup.Wait()
	assert.Equal(t, int32(1), successful.Load())
}

func TestTakePasskeyPreAuthSessionRejectsMalformedAndWrongType(t *testing.T) {
	cache.InitInMemoryCache()
	t.Cleanup(cache.Shutdown)

	cache.Set(buildPasskeyPreAuthKey("crypto"), &passkeyPreAuthSession{
		UserID:      13,
		SessionData: &webauthn.SessionData{},
	}, time.Minute)
	_, ok := takePasskeyPreAuthSession("crypto")
	assert.False(t, ok)
	_, found := cache.Get(buildPasskeyPreAuthKey("crypto"))
	assert.True(t, found, "a malformed ID must be rejected before touching the cache")

	sessionID := uuid.NewString()
	cache.Set(buildPasskeyPreAuthKey(sessionID), "unexpected", time.Minute)
	assert.NotPanics(t, func() {
		_, ok = takePasskeyPreAuthSession(sessionID)
	})
	assert.False(t, ok)
}

// The login page offers a recovery code in place of the passkey, but only for
// accounts that have one, and only after the password was accepted.
func TestPasskeyLoginStepReportsRecoveryCodes(t *testing.T) {
	router, db := setupLoginBanFixture(t, nil)
	enablePasskeyForTest(t)
	passkey.Init(context.Background())
	// The password alone starts the passkey step when MFA is not enforced.
	require.NoError(t, db.Create(&model.Passkey{UserID: 1, RawID: "credential", Credential: &webauthn.Credential{ID: []byte("credential")}}).Error)

	login := func(body LoginUser) LoginResponse {
		t.Helper()
		body.Name = "admin"
		_, response := postLoginRequest(router, "192.0.2.7:1234", "", body)
		return response
	}

	response := login(LoginUser{Password: verifyPassword})
	require.Equal(t, PasskeyRequired, response.Code)
	assert.False(t, response.RecoveryCodesGenerated)

	var account model.User
	require.NoError(t, db.First(&account, 1).Error)
	account.RecoveryCodes = model.RecoveryCodes{Codes: []*model.RecoveryCode{{Code: "aaaaa-bbbbb"}}}
	require.NoError(t, db.Model(&account).Select("recovery_codes").Updates(&account).Error)

	response = login(LoginUser{Password: verifyPassword})
	require.Equal(t, PasskeyRequired, response.Code)
	assert.True(t, response.RecoveryCodesGenerated)

	response = login(LoginUser{Password: verifyPassword, RecoveryCode: "aaaaa-bbbbb"})
	assert.Equal(t, LoginSuccess, response.Code)
}
