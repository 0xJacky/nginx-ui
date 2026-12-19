package user

import (
	"crypto/sha256"
	"sync"
	"time"

	"github.com/pquerna/otp"
	"github.com/pquerna/otp/hotp"
)

const (
	// otpPeriod is the length of one TOTP time step in seconds.
	otpPeriod = 30
	// otpSkew is how many steps before and after the current one are accepted,
	// to allow for clock drift between the server and the authenticator.
	otpSkew = 1
)

// otpCredential identifies one TOTP secret of one account. The secret is
// stored as a digest, so the guard holds no usable copy of it.
type otpCredential struct {
	userID uint64
	secret [sha256.Size]byte
}

// otpReplayGuard remembers the newest time step each credential has used. A
// code is accepted only for a later step, so a code that was watched or
// intercepted cannot be used a second time, as RFC 6238 section 5.2 requires.
// It lives in memory, like the secure sessions: a restart forgets the steps of
// the last 90 seconds at most.
type otpReplayGuard struct {
	mu   sync.Mutex
	last map[otpCredential]uint64
	now  func() time.Time
}

var usedOTPSteps = &otpReplayGuard{last: map[otpCredential]uint64{}, now: time.Now}

// validate reports whether code belongs to a step of secret that is inside
// the accepted window and newer than every step userID has used with it.
func (g *otpReplayGuard) validate(userID uint64, code, secret string) bool {
	now := g.now().Unix()
	if now < otpPeriod*otpSkew {
		return false
	}
	current := uint64(now) / otpPeriod

	g.mu.Lock()
	defer g.mu.Unlock()

	// A step outside the window can never match again. One that is ahead of
	// the window means the clock was set back, and keeping it would lock the
	// account out until the clock caught up.
	for credential, step := range g.last {
		if step+otpSkew < current || step > current+otpSkew {
			delete(g.last, credential)
		}
	}

	credential := otpCredential{userID: userID, secret: sha256.Sum256([]byte(secret))}
	last, used := g.last[credential]
	for step := current - otpSkew; step <= current+otpSkew; step++ {
		if used && step <= last {
			continue
		}
		matches, err := hotp.ValidateCustom(code, step, secret, hotp.ValidateOpts{
			Digits:    otp.DigitsSix,
			Algorithm: otp.AlgorithmSHA1,
		})
		if err == nil && matches {
			g.last[credential] = step
			return true
		}
	}
	return false
}

// ValidateTOTP reports whether code is a current code of secret that userID
// has not used yet. An accepted code is spent: the same code, and any code of
// an earlier time step, is refused from then on.
func ValidateTOTP(userID uint64, code, secret string) bool {
	return usedOTPSteps.validate(userID, code, secret)
}
