package cert

import "time"

const shortLivedCertificateMaxValidity = 10 * 24 * time.Hour

func isShortLivedCertificate(info *Info) bool {
	if info == nil {
		return false
	}

	validity := info.NotAfter.Sub(info.NotBefore)
	return validity > 0 && validity <= shortLivedCertificateMaxValidity
}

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
// shorter-lived one follows the renewal rule of certificateRenewalTime with
// the given threshold: it counts as expiring soon once it is past the
// time Nginx UI renews it (half of its lifetime for a short-lived certificate)
// and the grace for the renewal job has passed. The window never exceeds 30
// days. A certificate still within its designed lifetime is thereby not
// flagged just because its expiry date is close in absolute terms.
func expiringWindow(info *Info, renewalThresholdDays int) time.Duration {
	window := time.Duration(ExpiringWithinDays) * 24 * time.Hour
	if info == nil || info.NotBefore.IsZero() {
		return window
	}

	validity := info.NotAfter.Sub(info.NotBefore)
	if validity <= 0 || validity > 2*window {
		return window
	}

	renewAt := certificateRenewalTime(info, renewalThresholdDays)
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
// is the scheduled automatic renewal, nil without one. The configured renewal
// threshold only matters with automatic renewal; a certificate Nginx UI does
// not renew is judged by the renewal rule at the default threshold of 30 days.
//
// A short-lived certificate whose ACME server suggested (ARI) a renewal later
// than half of its lifetime stays healthy until that time plus the grace for
// the renewal job, as the renewal job and the expiry notifications wait for
// it too. As a backstop against a stale or far-off schedule, the list flags
// it anyway once no more than a quarter of its lifetime is left, while the
// notifications keep waiting for the scheduled time.
func isExpiringSoon(info *Info, renewAt *time.Time, now time.Time, renewalThresholdDays int) bool {
	if info == nil || info.NotAfter.IsZero() || now.After(info.NotAfter) {
		return false
	}

	if renewAt == nil {
		renewalThresholdDays = ExpiringWithinDays
	}
	remaining := info.NotAfter.Sub(now)
	if remaining > expiringWindow(info, renewalThresholdDays) {
		return false
	}
	if isShortLivedCertificate(info) && renewAt != nil && now.Before(renewAt.Add(expiringRenewalGrace)) &&
		remaining > info.NotAfter.Sub(info.NotBefore)/4 {
		return false
	}
	return true
}

func shouldRenewCertificate(info *Info, now time.Time, renewalThresholdDays int) bool {
	renewAt := certificateRenewalTime(info, renewalThresholdDays)
	return !renewAt.IsZero() && !now.Before(renewAt)
}
