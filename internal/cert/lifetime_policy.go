package cert

import (
	"time"

	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
)

const shortLivedCertificateMaxValidity = 10 * 24 * time.Hour

func isShortLivedCertificate(info *Info) bool {
	if info == nil {
		return false
	}

	validity := info.NotAfter.Sub(info.NotBefore)
	return validity > 0 && validity <= shortLivedCertificateMaxValidity
}

// RenewalPolicy holds the settings that decide when Nginx UI renews a
// certificate on its own.
type RenewalPolicy struct {
	// ThresholdDays is the remaining validity in days at which renewal starts.
	ThresholdDays int
	// AfterIssuanceDays renews a certificate this many days after it was
	// issued when that comes before the threshold, 0 turns it off.
	AfterIssuanceDays int
}

// CurrentRenewalPolicy returns the configured policy. The renewal jobs, the
// certificate list, the notifications and the MCP tools all use it.
func CurrentRenewalPolicy() RenewalPolicy {
	return RenewalPolicy{
		ThresholdDays:     settings.CertSettings.GetCertRenewalInterval(),
		AfterIssuanceDays: settings.CertSettings.GetRenewAfterIssuanceDays(),
	}
}

// renewalTime returns when the renewal jobs renew c, whose file holds info:
// at the time certificateRenewalTime gives, or AfterIssuanceDays after the
// certificate was issued, whichever comes first.
//
// Short-lived certificates keep the schedule of their own: they follow ARI or
// half of their lifetime. A lifetime that is not longer than AfterIssuanceDays
// changes nothing, because the other time always comes first.
func (p RenewalPolicy) renewalTime(c *model.Cert, info *Info, now time.Time) time.Time {
	renewAt := certificateRenewalTime(info, p.ThresholdDays)
	if renewAt.IsZero() || p.AfterIssuanceDays <= 0 || isShortLivedCertificate(info) {
		return renewAt
	}

	afterIssuance := certificateIssuedAt(c, info, now).Add(time.Duration(p.AfterIssuanceDays) * 24 * time.Hour)
	if afterIssuance.Before(renewAt) {
		return afterIssuance
	}
	return renewAt
}

// certificateIssuedAt returns the start of the validity of a certificate, or
// when Nginx UI last obtained it if that is later. A CA may backdate the start
// of the validity, and the local clock may run ahead of it. Counting from the
// later time keeps a certificate that was just renewed from being due again.
func certificateIssuedAt(c *model.Cert, info *Info, now time.Time) time.Time {
	issuedAt := info.NotBefore
	if c == nil || c.Status == model.CertStatusPending {
		return issuedAt
	}

	obtainedAt, _, failed := lastRenewal(c)
	if obtainedAt == nil || obtainedAt.After(now) || (failed && !wasInterruptedAfterWrite(c)) {
		return issuedAt
	}
	if obtainedAt.After(issuedAt) {
		return *obtainedAt
	}
	return issuedAt
}

// certificateRenewalTime applies the remaining-validity threshold alone, see
// RenewalPolicy for the time the renewal jobs use.
func certificateRenewalTime(info *Info, renewalThresholdDays int) time.Time {
	if info == nil {
		return time.Time{}
	}

	validity := info.NotAfter.Sub(info.NotBefore)
	if validity <= 0 || renewalThresholdDays <= 0 {
		return time.Time{}
	}

	renewalThreshold := time.Duration(renewalThresholdDays) * 24 * time.Hour
	if isShortLivedCertificate(info) || validity <= renewalThreshold {
		// This matches lego's short-lived fallback and leaves half of the
		// certificate lifetime available for retries. It also prevents an
		// oversized threshold from making a new certificate immediately due.
		return info.NotBefore.Add(validity / 2)
	}

	return info.NotAfter.Add(-renewalThreshold)
}

// ExpiringWithinDays is the window of the "expiring soon" state and filter.
// Certificates valid for more than twice as long always use it.
const ExpiringWithinDays = 30

// expiringRenewalGrace lets the renewal job, which runs every 30 minutes,
// pick up a certificate that just became due before the certificate counts as
// expiring soon.
const expiringRenewalGrace = time.Hour

// expiringWindow is how much validity may be left before a certificate counts
// as expiring soon.
//
// A certificate valid for more than 60 days uses the fixed 30-day window. A
// shorter-lived one follows its renewal rule: it counts as expiring soon once
// it is past renewAt, the time Nginx UI renews it (half of its lifetime for a
// short-lived certificate), and the grace for the renewal job has passed. The
// window never exceeds 30 days. A certificate still within its designed
// lifetime is thereby not flagged just because its expiry date is close in
// absolute terms.
func expiringWindow(info *Info, renewAt time.Time) time.Duration {
	window := time.Duration(ExpiringWithinDays) * 24 * time.Hour
	if info == nil || info.NotBefore.IsZero() {
		return window
	}

	validity := info.NotAfter.Sub(info.NotBefore)
	if validity <= 0 || validity > 2*window {
		return window
	}

	if renewAt.IsZero() {
		return window
	}
	left := info.NotAfter.Sub(renewAt)
	// The grace would swallow most of the window of a certificate valid for
	// only a few hours, so the window keeps it only when at least as much is
	// left after it.
	if left > 2*expiringRenewalGrace {
		left -= expiringRenewalGrace
	}
	return min(window, left)
}

// isExpiringSoon reports whether a certificate that has not expired yet is
// close enough to its expiry to need attention, see expiringWindow. renewAt
// is the scheduled automatic renewal, nil without one, and ruleRenewAt the
// time the configured renewal policy gives. That policy only matters with
// automatic renewal; a certificate Nginx UI does not renew is judged by the
// renewal rule at the default threshold of 30 days.
//
// A short-lived certificate whose ACME server suggested (ARI) a renewal later
// than half of its lifetime stays healthy until that time plus the grace for
// the renewal job, as the renewal job and the expiry notifications wait for
// it too. As a backstop against a stale or far-off schedule, the list flags
// it anyway once no more than a quarter of its lifetime is left, while the
// notifications keep waiting for the scheduled time.
func isExpiringSoon(info *Info, renewAt *time.Time, now, ruleRenewAt time.Time) bool {
	if info == nil || info.NotAfter.IsZero() || now.After(info.NotAfter) {
		return false
	}

	if renewAt == nil {
		ruleRenewAt = certificateRenewalTime(info, ExpiringWithinDays)
	}
	remaining := info.NotAfter.Sub(now)
	if remaining > expiringWindow(info, ruleRenewAt) {
		return false
	}
	if isShortLivedCertificate(info) && renewAt != nil && now.Before(renewAt.Add(expiringRenewalGrace)) &&
		remaining > info.NotAfter.Sub(info.NotBefore)/4 {
		return false
	}
	return true
}

func shouldRenewCertificate(c *model.Cert, info *Info, now time.Time, policy RenewalPolicy) bool {
	renewAt := policy.renewalTime(c, info, now)
	return !renewAt.IsZero() && !now.Before(renewAt)
}
