package user

import (
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/crypto"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/pquerna/otp/totp"
	"github.com/stretchr/testify/require"
)

const replayTestSecret = "JBSWY3DPEHPK3PXP"

func newReplayGuard(at time.Time) (*otpReplayGuard, *time.Time) {
	now := at
	return &otpReplayGuard{last: map[otpCredential]uint64{}, now: func() time.Time { return now }}, &now
}

func codeAt(t *testing.T, secret string, at time.Time) string {
	t.Helper()
	code, err := totp.GenerateCode(secret, at)
	require.NoError(t, err)
	return code
}

func TestOTPCodeIsAcceptedOnlyOnce(t *testing.T) {
	start := time.Unix(1_700_000_010, 0)
	guard, _ := newReplayGuard(start)
	code := codeAt(t, replayTestSecret, start)

	require.True(t, guard.validate(1, code, replayTestSecret))
	require.False(t, guard.validate(1, code, replayTestSecret), "a used code was accepted again")
	require.False(t, guard.validate(1, " "+code+"\n", replayTestSecret), "padding made a used code look new")
}

func TestOTPCodeOfAnEarlierStepIsRefusedAfterALaterOne(t *testing.T) {
	start := time.Unix(1_700_000_010, 0)
	guard, _ := newReplayGuard(start)
	previous := codeAt(t, replayTestSecret, start.Add(-otpPeriod*time.Second))
	current := codeAt(t, replayTestSecret, start)
	next := codeAt(t, replayTestSecret, start.Add(otpPeriod*time.Second))

	require.True(t, guard.validate(1, current, replayTestSecret))
	require.False(t, guard.validate(1, previous, replayTestSecret), "an older code was accepted after a newer one")
	require.True(t, guard.validate(1, next, replayTestSecret), "the next code must still work")
	require.False(t, guard.validate(1, next, replayTestSecret))
}

func TestOTPReplayGuardKeepsAccountsAndSecretsApart(t *testing.T) {
	start := time.Unix(1_700_000_010, 0)
	guard, _ := newReplayGuard(start)
	code := codeAt(t, replayTestSecret, start)
	const otherSecret = "KRSXG5CTMVRXEZLU"

	require.True(t, guard.validate(1, code, replayTestSecret))
	require.True(t, guard.validate(2, code, replayTestSecret), "another account lost its code")
	require.True(t, guard.validate(1, codeAt(t, otherSecret, start), otherSecret), "a new secret of the same account lost its code")
}

func TestOTPReplayGuardStillChecksTheCode(t *testing.T) {
	start := time.Unix(1_700_000_010, 0)
	guard, _ := newReplayGuard(start)

	require.False(t, guard.validate(1, codeAt(t, replayTestSecret, start.Add(-2*otpPeriod*time.Second)), replayTestSecret),
		"a code outside the window was accepted")
	require.False(t, guard.validate(1, "12345", replayTestSecret))
	require.False(t, guard.validate(1, "", replayTestSecret))
	require.Empty(t, guard.last, "a refused code must not be recorded")
}

func TestOTPReplayGuardForgetsStepsOutsideTheWindow(t *testing.T) {
	start := time.Unix(1_700_000_010, 0)
	guard, now := newReplayGuard(start)
	require.True(t, guard.validate(1, codeAt(t, replayTestSecret, start), replayTestSecret))
	require.Len(t, guard.last, 1)

	// Later, the recorded step can no longer match and is dropped.
	*now = start.Add(5 * time.Minute)
	require.True(t, guard.validate(2, codeAt(t, replayTestSecret, *now), replayTestSecret))
	require.Len(t, guard.last, 1)

	// After the clock is set back, the account is not locked out.
	*now = start.Add(-10 * time.Minute)
	require.True(t, guard.validate(2, codeAt(t, replayTestSecret, *now), replayTestSecret))
}

func TestVerifyOTPRefusesAUsedCode(t *testing.T) {
	encrypted, err := crypto.AesEncrypt([]byte(replayTestSecret))
	require.NoError(t, err)
	// VerifyOTP decrypts the secret in place, so each call gets its own copy.
	account := func() *model.User {
		return &model.User{Model: model.Model{ID: 9_000_001}, OTPSecret: append([]byte(nil), encrypted...)}
	}
	// The next step's code stays valid if a step boundary passes mid-test.
	code := codeAt(t, replayTestSecret, time.Now().Add(otpPeriod*time.Second))

	_, err = VerifyOTP(account(), code, "")
	require.NoError(t, err)
	_, err = VerifyOTP(account(), code, "")
	require.ErrorIs(t, err, ErrOTPCode)
}
