package kernel

import (
	"context"
	"errors"

	"github.com/0xJacky/Nginx-UI/internal/demo"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/uozi-tech/cosy/logger"
	"gorm.io/gorm"
)

// classifyMarketplaceConsent decides, on the first boot of a version that
// knows the marketplace disclosure, how this installation answers it. Until an
// answer is stored no marketplace request is sent, so this runs before the
// plugin system starts. An answer an administrator gave is never touched.
//
//   - A marketplace that is off stays off and nobody is asked. Its answer is
//     left open, so the operator can turn it on later.
//   - An installation that was already in use keeps sending the requests it
//     sent before, so what relies on them (the DNS-01 plugin install behind a
//     certificate renewal, for one) keeps working, and shows the disclosure
//     once as a notice.
//   - A new installation waits for an administrator, unless the operator
//     turned the marketplace on in the environment. That also answers on a
//     later boot, as long as nobody has answered in the meantime.
func classifyMarketplaceConsent(context.Context) {
	switch settings.PluginSettings.MarketplaceConsent {
	case "":
		storeMarketplaceConsent(initialMarketplaceConsent())
	case settings.MarketplaceConsentPending:
		if marketplaceAllowedByEnv() {
			storeMarketplaceConsent(settings.MarketplaceConsentAccepted)
		}
	case settings.MarketplaceConsentDeclined:
		// The variable turns the switch back on at every boot. It does not
		// overrule the administrator who said no, and it must not make the
		// prompt come back either, so the stored answer keeps the switch off.
		if marketplaceAllowedByEnv() {
			settings.PluginSettings.MarketplaceEnabled = false
			logger.Warn(settings.MarketplaceEnabledEnv + "=true is ignored: an administrator did not allow " +
				"plugin marketplace requests. Review and allow them under Marketplace Requests in Preferences > Plugins")
		}
	}

	if settings.PluginSettings.Enabled && settings.PluginSettings.MarketplaceEnabled &&
		!settings.PluginSettings.MarketplaceConsentGiven() {
		logger.Info("Plugin marketplace requests wait for an administrator to allow them; set " +
			settings.MarketplaceEnabledEnv + "=true to allow them or =false to turn the marketplace off without being asked")
	}
}

// storeMarketplaceConsent saves the answer the boot decided on.
func storeMarketplaceConsent(consent string) {
	err := settings.Update(func() {
		settings.PluginSettings.MarketplaceConsent = consent
	})
	if err != nil {
		// Update rolls back values app.ini cannot store. The answer still
		// holds for this run, and the next boot classifies again. By then a
		// new installation may look like one that was in use.
		settings.PluginSettings.MarketplaceConsent = consent
		logger.Errorf("Failed to save the marketplace consent %q of this installation, the next start decides again "+
			"and treats an installation that is in use by then as allowed: %v", consent, err)
	}
	if consent == settings.MarketplaceConsentAccepted {
		logger.Info("Plugin marketplace requests are allowed by " + settings.MarketplaceEnabledEnv)
	}
}

// marketplaceAllowedByEnv reports whether the operator turned the marketplace
// on in the environment, which answers the disclosure for an installation
// nobody has answered for. The same line in app.ini does not count: Nginx UI
// writes the default "MarketplaceEnabled = true" into the file itself, so it
// says nothing about what the operator wants.
func marketplaceAllowedByEnv() bool {
	return settings.PluginSettings.MarketplaceEnabled && settings.MarketplaceEnabledSetByEnv()
}

// initialMarketplaceConsent is the answer an installation without a stored
// one starts with.
func initialMarketplaceConsent() string {
	switch {
	case !settings.PluginSettings.MarketplaceEnabled:
		// Off stays off: the gate is closed and nobody is asked while the
		// switch is off. Nobody declined either, so the operator who turned
		// it off can still turn it on in the environment or in Preferences.
		return settings.MarketplaceConsentPending
	case demo.Enabled():
		// The demo refuses every write, so nobody could answer or dismiss a
		// notice there. Its operator runs it with the marketplace on.
		return settings.MarketplaceConsentAcknowledged
	case !newInstallation():
		return settings.MarketplaceConsentImplied
	case marketplaceAllowedByEnv():
		return settings.MarketplaceConsentAccepted
	default:
		return settings.MarketplaceConsentPending
	}
}

// newInstallation reports whether nobody can have used this installation yet:
// the initial account has no password, the database holds nothing (see
// unusedDatabase) and no plugin is installed. Any doubt answers false, which
// keeps an existing installation working as before.
func newInstallation() bool {
	if query.User == nil || query.Plugin == nil {
		return false
	}

	u := query.User
	initial, err := u.Where(u.ID.Eq(1)).First()
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		initial = nil
	case err != nil:
		return false
	case initial.Password != "":
		return false
	}
	if !unusedDatabase(initial) {
		return false
	}

	db := model.UseDB()
	if db == nil {
		return false
	}
	var plugins int64
	if err = db.Unscoped().Model(&model.Plugin{}).Count(&plugins).Error; err != nil || plugins > 0 {
		return false
	}
	return true
}
