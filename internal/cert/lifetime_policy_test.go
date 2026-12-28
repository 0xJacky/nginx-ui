package cert

import (
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/model"
)

const day = 24 * time.Hour

// infoWithLifetime returns a certificate valid for lifetime that has left
// of its validity at now.
func infoWithLifetime(now time.Time, lifetime, left time.Duration) *Info {
	notAfter := now.Add(left)
	return &Info{NotBefore: notAfter.Add(-lifetime), NotAfter: notAfter}
}

func TestIsExpiringSoon(t *testing.T) {
	now := time.Date(2026, time.December, 10, 12, 0, 0, 0, time.UTC)
	shortLived := 160 * time.Hour

	tests := []struct {
		name     string
		lifetime time.Duration
		left     time.Duration
		renewAt  func(info *Info) *time.Time
		// threshold is the configured renewal threshold in days, 30 if 0.
		// A certificate with a threshold set is renewed automatically at
		// the time certificateRenewalTime gives unless renewAt says otherwise.
		threshold int
		// manual marks a certificate without automatic renewal.
		manual bool
		want   bool
	}{
		{name: "6-day certificate with 4 days left is healthy", lifetime: 6 * day, left: 4 * day},
		{name: "160-hour certificate with 4 days left is healthy", lifetime: shortLived, left: 4 * day},
		{name: "6-day certificate just before half-life is healthy", lifetime: 6 * day, left: 3*day + time.Minute},
		{name: "6-day certificate within the renewal grace is healthy", lifetime: 6 * day, left: 3*day - 30*time.Minute},
		{name: "6-day certificate past half-life and the grace is overdue", lifetime: 6 * day, left: 3*day - 2*time.Hour, want: true},
		{name: "short-lived certificate ignores the configured threshold", lifetime: 6 * day, left: 4 * day, threshold: 90},
		{name: "6-day certificate with 1 day left is overdue", lifetime: 6 * day, left: day, want: true},
		{
			name: "short-lived certificate waits for a later ARI renewal time", lifetime: shortLived, left: 60 * time.Hour,
			renewAt: func(*Info) *time.Time { t := now.Add(time.Hour); return &t },
		},
		{
			name: "short-lived certificate past its ARI renewal time is overdue", lifetime: shortLived, left: 60 * time.Hour,
			renewAt: func(*Info) *time.Time { t := now.Add(-2 * time.Hour); return &t }, want: true,
		},
		{
			name: "ARI renewal time does not hide the last quarter of the lifetime", lifetime: shortLived, left: 39 * time.Hour,
			renewAt: func(*Info) *time.Time { t := now.Add(time.Hour); return &t }, want: true,
		},
		{name: "14-day certificate past half-life is overdue", lifetime: 14 * day, left: 6 * day, want: true},
		{name: "14-day certificate before half-life is healthy", lifetime: 14 * day, left: 8 * day},
		{name: "20-day certificate waits for a 7-day renewal threshold", lifetime: 20 * day, left: 8 * day, threshold: 7},
		{name: "20-day certificate past a 7-day renewal threshold is overdue", lifetime: 20 * day, left: 6 * day, threshold: 7, want: true},
		{name: "45-day certificate waits for a 22-day renewal threshold", lifetime: 45 * day, left: 25 * day, threshold: 22},
		{name: "45-day certificate past a 22-day renewal threshold is overdue", lifetime: 45 * day, left: 21 * day, threshold: 22, want: true},
		{name: "45-day certificate with a 60-day threshold renews at half-life", lifetime: 45 * day, left: 25 * day, threshold: 60},
		{name: "45-day certificate with a 60-day threshold is overdue after half-life", lifetime: 45 * day, left: 22 * day, threshold: 60, want: true},
		{name: "50-day certificate never warns earlier than 30 days", lifetime: 50 * day, left: 31 * day, threshold: 40},
		{name: "45-day certificate waits for a 7-day renewal threshold", lifetime: 45 * day, left: 10 * day, threshold: 7},
		{name: "45-day certificate past a 7-day renewal threshold is overdue", lifetime: 45 * day, left: 6 * day, threshold: 7, want: true},
		{name: "60-day certificate waits for a 1-day renewal threshold", lifetime: 60 * day, left: 2 * day, threshold: 1},
		{name: "manual 45-day certificate ignores the renewal threshold", lifetime: 45 * day, left: 25 * day, threshold: 7, manual: true, want: true},
		{name: "manual 20-day certificate warns after half-life", lifetime: 20 * day, left: 9 * day, threshold: 7, manual: true, want: true},
		{name: "1-hour certificate before half-life is healthy", lifetime: time.Hour, left: 31 * time.Minute},
		{name: "1-hour certificate past half-life is overdue without grace", lifetime: time.Hour, left: 29 * time.Minute, want: true},
		{name: "90-day certificate with 29 days left is expiring", lifetime: 90 * day, left: 29 * day, want: true},
		{name: "90-day certificate keeps the 30-day window with a 7-day threshold", lifetime: 90 * day, left: 29 * day, threshold: 7, want: true},
		{name: "90-day certificate keeps the 30-day window with a 60-day threshold", lifetime: 90 * day, left: 31 * day, threshold: 60},
		{name: "90-day certificate with 30 days left is expiring", lifetime: 90 * day, left: 30 * day, want: true},
		{name: "90-day certificate with 31 days left is healthy", lifetime: 90 * day, left: 31 * day},
		{
			name: "90-day certificate ignores a renewal time ahead", lifetime: 90 * day, left: 29 * day,
			renewAt: func(*Info) *time.Time { t := now.Add(10 * day); return &t }, want: true,
		},
		{name: "1-year certificate with 29 days left is expiring", lifetime: 365 * day, left: 29 * day, want: true},
		{name: "1-year certificate with 31 days left is healthy", lifetime: 365 * day, left: 31 * day},
		{name: "expired certificate is not expiring", lifetime: 6 * day, left: -time.Minute},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			info := infoWithLifetime(now, tt.lifetime, tt.left)
			threshold := tt.threshold
			if threshold == 0 {
				threshold = 30
			}
			var renewAt *time.Time
			switch {
			case tt.renewAt != nil:
				renewAt = tt.renewAt(info)
			case tt.threshold != 0 && !tt.manual:
				at := certificateRenewalTime(info, threshold)
				renewAt = &at
			}
			if got := isExpiringSoon(info, renewAt, now, certificateRenewalTime(info, threshold)); got != tt.want {
				t.Fatalf("isExpiringSoon() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestIsExpiringSoonWithoutNotBefore(t *testing.T) {
	now := time.Date(2026, time.December, 10, 12, 0, 0, 0, time.UTC)
	if !isExpiringSoon(&Info{NotAfter: now.Add(29 * day)}, nil, now, time.Time{}) {
		t.Fatal("a certificate of unknown lifetime falls back to the 30-day window")
	}
	if isExpiringSoon(&Info{NotAfter: now.Add(31 * day)}, nil, now, time.Time{}) {
		t.Fatal("a certificate of unknown lifetime with 31 days left is healthy")
	}
	if isExpiringSoon(nil, nil, now, time.Time{}) {
		t.Fatal("a missing certificate is not expiring")
	}
}

func TestExpiringWindowFollowsRenewalRule(t *testing.T) {
	now := time.Date(2026, time.December, 10, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		lifetime  time.Duration
		threshold int
		window    time.Duration
	}{
		{lifetime: 160 * time.Hour, threshold: 30, window: 80*time.Hour - expiringRenewalGrace},
		{lifetime: 6 * day, threshold: 30, window: 3*day - expiringRenewalGrace},
		{lifetime: 14 * day, threshold: 30, window: 7*day - expiringRenewalGrace},
		{lifetime: 20 * day, threshold: 7, window: 7*day - expiringRenewalGrace},
		{lifetime: 45 * day, threshold: 22, window: 22*day - expiringRenewalGrace},
		{lifetime: 45 * day, threshold: 30, window: 30*day - expiringRenewalGrace},
		{lifetime: 45 * day, threshold: 7, window: 7*day - expiringRenewalGrace},
		{lifetime: 60 * day, threshold: 1, window: day - expiringRenewalGrace},
		{lifetime: 50 * day, threshold: 40, window: 30 * day},
		{lifetime: 90 * day, threshold: 7, window: 30 * day},
		{lifetime: 90 * day, threshold: 30, window: 30 * day},
		{lifetime: 365 * day, threshold: 30, window: 30 * day},
	}
	for _, tt := range tests {
		info := infoWithLifetime(now, tt.lifetime, tt.lifetime)
		renewAt := certificateRenewalTime(info, tt.threshold)
		if got := expiringWindow(info, renewAt); got != tt.window {
			t.Fatalf("lifetime %s, threshold %d: window = %s, want %s", tt.lifetime, tt.threshold, got, tt.window)
		}
		if tt.lifetime > 60*day {
			continue
		}
		// Up to 60 days the window ends where the renewal job renews, unless
		// that is more than 30 days before expiry.
		if got := min(30*day, info.NotAfter.Sub(renewAt)-expiringRenewalGrace); got != tt.window {
			t.Fatalf("lifetime %s: window %s differs from the renewal time %s before expiry", tt.lifetime, tt.window, got)
		}
	}
}

func TestBuildOverviewShortLivedCertificate(t *testing.T) {
	now := time.Date(2026, time.December, 10, 12, 0, 0, 0, time.UTC)
	c := &model.Cert{AutoCert: model.AutoCertEnabled, ChallengeMethod: HTTP01}

	healthy := infoWithLifetime(now, 160*time.Hour, 4*day)
	got := BuildOverview(c, healthy, now, RenewalPolicy{ThresholdDays: 30})
	if got.State != StateValid {
		t.Fatalf("state = %q, want valid", got.State)
	}
	if got.MatchesFilter(FilterExpiring, healthy, now) {
		t.Fatal("a short-lived certificate before its renewal time is not expiring soon")
	}

	overdue := infoWithLifetime(now, 160*time.Hour, 2*day)
	got = BuildOverview(c, overdue, now, RenewalPolicy{ThresholdDays: 30})
	if got.State != StateExpiring || !got.MatchesFilter(FilterExpiring, overdue, now) {
		t.Fatalf("state = %q, want an overdue short-lived certificate to be expiring", got.State)
	}

	expired := infoWithLifetime(now, 160*time.Hour, -time.Hour)
	got = BuildOverview(c, expired, now, RenewalPolicy{ThresholdDays: 30})
	if got.State != StateExpired || got.MatchesFilter(FilterExpiring, expired, now) ||
		!got.MatchesFilter(FilterExpired, expired, now) {
		t.Fatalf("state = %q, want expired and only in the expired filter", got.State)
	}

	// The ARI schedule recorded for the current certificate moves its
	// renewal past half of the lifetime.
	ari := now.Add(2 * time.Hour)
	withARI := &model.Cert{AutoCert: model.AutoCertEnabled, ChallengeMethod: HTTP01, NextAutoRenewAt: &ari}
	pastHalf := infoWithLifetime(now, 160*time.Hour, 70*time.Hour)
	if got = BuildOverview(withARI, pastHalf, now, RenewalPolicy{ThresholdDays: 30}); got.State != StateValid {
		t.Fatalf("state = %q, want valid before the ARI renewal time", got.State)
	}
}

func TestBuildExpiryNotificationQuietForHealthyShortLivedCertificate(t *testing.T) {
	now := time.Date(2026, time.December, 10, 12, 0, 0, 0, time.UTC)
	c := &model.Cert{Name: "192.0.2.1", AutoCert: model.AutoCertEnabled}
	info := infoWithLifetime(now, 160*time.Hour, 4*day)
	if isExpiringSoon(info, nil, now, time.Time{}) {
		t.Fatal("a short-lived certificate before half-life is not expiring soon")
	}
	if notice := buildExpiryNotification(c, info, now); notice != nil {
		t.Fatalf("notice = %+v, want nil", notice)
	}
}
