package plugin

import (
	"context"
	"errors"

	"github.com/0xJacky/Nginx-UI/settings"
)

// Decisions an administrator records about the marketplace disclosure.
const (
	// ConsentDecisionAccept allows marketplace requests and turns the
	// marketplace on.
	ConsentDecisionAccept = "accept"
	// ConsentDecisionDecline refuses them, which turns the marketplace off.
	ConsentDecisionDecline = "decline"
	// ConsentDecisionAcknowledge dismisses the notice an installation from
	// before the disclosure shows once. It changes nothing else.
	ConsentDecisionAcknowledge = "acknowledge"
)

// ConsentStatus is what the UI needs to know about the marketplace disclosure
// of this node.
type ConsentStatus struct {
	// State is the stored answer, one of the settings.MarketplaceConsent*
	// values. A node the boot has not classified yet reports pending.
	State string `json:"state"`
	// Enabled is the marketplace switch.
	Enabled bool `json:"enabled"`
	// Allowed reports whether marketplace requests are sent.
	Allowed bool `json:"allowed"`
	// Prompt is set while an administrator still has to answer: the
	// marketplace is on and no stored answer allows its requests.
	Prompt bool `json:"prompt"`
	// Notice is set while the one-time notice of an installation from before
	// the disclosure has not been dismissed.
	Notice bool `json:"notice"`
	// Sources are the catalogs this node reads, the official one included.
	Sources []string `json:"sources"`
}

// operatorRequestKey marks the context of a marketplace request the operator
// asked for by hand.
type operatorRequestKey struct{}

// WithOperatorRequest marks ctx as carrying a marketplace request the
// operator runs by hand on the command line, such as "nginx-ui plugin fetch".
// Running the command is the decision to contact the catalog, so neither the
// marketplace switch nor the disclosure holds such a request back. Nothing the
// server does on its own or for an API caller may use it.
func WithOperatorRequest(ctx context.Context) context.Context {
	return context.WithValue(ctx, operatorRequestKey{}, true)
}

// marketplaceGate is the one place that decides whether this node may send a
// request to a plugin catalog or download a package a catalog lists. It
// returns nil when it may, ErrMarketplaceDisabled while the marketplace is
// off and ErrMarketplaceConsentRequired while no administrator has allowed
// the requests. Every outbound request of this package passes it in getURL;
// the callers that run unattended ask it first so they stay quiet.
func marketplaceGate(ctx context.Context) error {
	if operator, _ := ctx.Value(operatorRequestKey{}).(bool); operator {
		return nil
	}
	if !settings.PluginSettings.MarketplaceEnabled {
		return ErrMarketplaceDisabled
	}
	if !settings.PluginSettings.MarketplaceConsentGiven() {
		return ErrMarketplaceConsentRequired
	}
	return nil
}

// isMarketplaceGateError reports whether err is a refusal of marketplaceGate.
func isMarketplaceGateError(err error) bool {
	return errors.Is(err, ErrMarketplaceDisabled) || errors.Is(err, ErrMarketplaceConsentRequired)
}

// GetConsentStatus describes the marketplace disclosure of this node.
func (m *Manager) GetConsentStatus() ConsentStatus {
	state := settings.PluginSettings.MarketplaceConsent
	enabled := settings.PluginSettings.MarketplaceEnabled
	switch state {
	case settings.MarketplaceConsentAccepted, settings.MarketplaceConsentDeclined,
		settings.MarketplaceConsentImplied, settings.MarketplaceConsentAcknowledged:
	default:
		// Not classified yet, or a value this version does not know.
		state = settings.MarketplaceConsentPending
	}
	given := settings.PluginSettings.MarketplaceConsentGiven()
	// With the plugin system off there is no marketplace to ask about.
	inUse := settings.PluginSettings.Enabled && enabled
	return ConsentStatus{
		State:   state,
		Enabled: enabled,
		Allowed: enabled && given,
		// A node whose marketplace is off sends nothing and is not asked.
		// One that is on without an answer that allows it is asked, which
		// also covers a switch turned back on by hand or by a restored
		// app.ini after the requests were declined.
		Prompt:  inUse && !given,
		Notice:  inUse && state == settings.MarketplaceConsentImplied,
		Sources: m.Marketplace().Sources(),
	}
}

// RecordConsent stores the decision of an administrator about the marketplace
// disclosure and returns the resulting status. The caller checks that an
// administrator is asking. Accepting starts the background work that waited
// for the answer.
func (m *Manager) RecordConsent(decision string) (ConsentStatus, error) {
	var wasAllowed, changed bool
	err := settings.Update(func() {
		current := settings.PluginSettings
		wasAllowed = current.MarketplaceAllowed()
		switch decision {
		case ConsentDecisionAccept:
			changed = !wasAllowed || current.MarketplaceConsent != settings.MarketplaceConsentAccepted
			current.MarketplaceEnabled = true
			current.MarketplaceConsent = settings.MarketplaceConsentAccepted
		case ConsentDecisionDecline:
			changed = current.MarketplaceEnabled || current.MarketplaceConsent != settings.MarketplaceConsentDeclined
			current.MarketplaceEnabled = false
			current.MarketplaceConsent = settings.MarketplaceConsentDeclined
		case ConsentDecisionAcknowledge:
			// Only the notice of an installation from before the
			// disclosure is dismissed; any other state stays as it is.
			if current.MarketplaceConsent == settings.MarketplaceConsentImplied {
				changed = true
				current.MarketplaceConsent = settings.MarketplaceConsentAcknowledged
			}
		}
	})
	if err != nil {
		return ConsentStatus{}, err
	}
	if changed {
		m.MarketplaceAccessChanged(wasAllowed)
	}
	return m.GetConsentStatus(), nil
}

// MarketplaceAccessChanged applies a change of the marketplace switch or of
// the consent. What was read from the catalogs is dropped either way. When
// the requests have just become allowed, the work the boot would have done is
// started in the background: the partner keyring refresh and the install of
// the DNS-01 plugin when a certificate needs it. The daily maintenance job is
// always scheduled and asks the gate itself.
func (m *Manager) MarketplaceAccessChanged(wasAllowed bool) {
	m.Marketplace().ClearCache()
	if wasAllowed || !settings.PluginSettings.Enabled || !settings.PluginSettings.MarketplaceAllowed() {
		return
	}
	startAfterConsent(m)
}

// startAfterConsent runs the marketplace work of the boot once the requests
// are allowed, a seam for tests.
var startAfterConsent = func(m *Manager) {
	ctx := m.context()
	go m.refreshPartners(ctx)
	go m.ensureDNS01PluginAndRenew(ctx)
}

// SetStartAfterConsentForTesting replaces the background work an accepted
// consent starts and returns a function that restores it. A test of another
// package uses it so no goroutine outlives the test.
func SetStartAfterConsentForTesting(start func(*Manager)) (restore func()) {
	previous := startAfterConsent
	startAfterConsent = start
	return func() { startAfterConsent = previous }
}

// ApplyMarketplaceSwitch keeps the consent in line with the marketplace
// switch when an administrator saves the plugin settings: turning it on next
// to the disclosure is the answer yes, turning it off is the answer no. A
// save that leaves the switch alone leaves the consent alone, so saving other
// settings never answers for the administrator. It runs inside the settings
// update that applies the save.
func ApplyMarketplaceSwitch(previous, current *settings.Plugin) {
	if previous.MarketplaceEnabled == current.MarketplaceEnabled {
		return
	}
	if current.MarketplaceEnabled {
		current.MarketplaceConsent = settings.MarketplaceConsentAccepted
		return
	}
	current.MarketplaceConsent = settings.MarketplaceConsentDeclined
}
