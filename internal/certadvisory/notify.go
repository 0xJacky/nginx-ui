package certadvisory

import (
	"fmt"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/notification"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/uozi-tech/cosy/logger"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// confirmationAge is how long a finding that needs confirmation must have
// been seen before a later check may announce it. An hour outlasts plugin
// installation and bursts of restarts, such as right after an upgrade when
// every boot runs a check, and stays well below the six hour check interval,
// so the regular next check still confirms it.
const confirmationAge = time.Hour

// send delivers a notification. Test seam.
var send = func(severity Severity, n *model.Notification) {
	if severity == SeverityError {
		notification.Error(n.Title, n.Content, n.Details)
		return
	}
	notification.Warning(n.Title, n.Content, n.Details)
}

// Notify announces every finding once while it persists. Ignored findings are
// never announced and keep their state, a resolved finding forgets it, so the
// finding is announced again when it returns.
//
// A finding that needs confirmation is only recorded by the first check that
// reports it and announced by a later one that still reports it at least
// confirmationAge after it was first seen, so a plugin that is still being
// installed or restarted does not raise a false alarm.
func Notify() {
	db := model.UseDB()
	if db == nil {
		return
	}
	if err := purgeDeletedCertificateRecords(db); err != nil {
		logger.Errorf("Certificate advisories: purge deleted certificates: %v", err)
	}

	result, err := Evaluate(Options{})
	if err != nil {
		logger.Errorf("Certificate advisories: %v", err)
		return
	}

	notices, err := query.CertAdvisoryNotice.Find()
	if err != nil {
		logger.Errorf("Certificate advisories: load notices: %v", err)
		return
	}
	seen := make(map[ignoreKey]*model.CertAdvisoryNotice, len(notices))
	for _, notice := range notices {
		seen[ignoreKey{notice.CertID, notice.RuleID}] = notice
	}

	current := make(map[ignoreKey]bool, len(result.Findings))
	at := now()
	for _, finding := range result.Findings {
		key := ignoreKey{finding.CertID, finding.RuleID}
		current[key] = true
		notice := seen[key]
		if finding.Ignored || (notice != nil && notice.Announced()) {
			continue
		}
		message := notificationFor(finding)
		if message == nil {
			continue
		}
		announce, err := recordNotice(db, notice, finding, at)
		if err != nil {
			logger.Errorf("Certificate advisories: record notice: %v", err)
			continue
		}
		if announce {
			send(finding.Severity, message)
		}
	}

	for key, notice := range seen {
		if current[key] {
			continue
		}
		if err = db.Delete(&model.CertAdvisoryNotice{}, notice.ID).Error; err != nil {
			logger.Errorf("Certificate advisories: forget resolved notice: %v", err)
		}
	}
}

// recordNotice stores that a finding was seen and reports whether it is to be
// announced now. notice is the row an earlier check left, nil when none did.
// Only one caller claims a notification: the insert ignores a row a
// concurrent check created and the update only takes a pending row.
func recordNotice(db *gorm.DB, notice *model.CertAdvisoryNotice, finding Finding, at time.Time) (bool, error) {
	if notice != nil {
		// A pending row is the first check of a finding that needed
		// confirmation. This check confirms it once the finding is old
		// enough; an earlier one leaves the row as it is. A finding that
		// needs no confirmation any more is announced at once.
		if finding.needsConfirmation && at.Sub(notice.FirstSeenAt) < confirmationAge {
			return false, nil
		}
		res := db.Model(&model.CertAdvisoryNotice{}).
			Where("id = ? AND notified_at IS NULL", notice.ID).
			Update("notified_at", at)
		return res.RowsAffected == 1, res.Error
	}

	notice = &model.CertAdvisoryNotice{CertID: finding.CertID, RuleID: finding.RuleID, FirstSeenAt: at}
	if !finding.needsConfirmation {
		notice.NotifiedAt = &at
	}
	res := db.Clauses(clause.OnConflict{DoNothing: true}).Create(notice)
	return res.RowsAffected == 1 && notice.Announced(), res.Error
}

// notificationFor builds the message of a finding. The titles and contents
// are literals so cmd/notification can collect them for translation.
func notificationFor(finding Finding) *model.Notification {
	details := map[string]any{
		"name":    finding.CertName,
		"rule_id": finding.RuleID,
		"state":   finding.State,
		"url":     "#/certificates/list",
	}
	if finding.CertID != 0 {
		details["cert_id"] = finding.CertID
		details["url"] = fmt.Sprintf("#/certificates/%d", finding.CertID)
	}
	if finding.EffectiveFrom != nil {
		details["date"] = finding.EffectiveFrom.Format(time.DateOnly)
	}

	switch finding.RuleID {
	case RuleMustStapleUnsupported:
		return notification.Define("Certificate Cannot Renew",
			"Certificate %{name} requests OCSP Must-Staple, which Let's Encrypt no longer issues", details)
	case RuleCADiscontinued:
		return notification.Define("Certificate Authority Discontinued",
			"Certificate %{name} uses Buypass, which no longer issues certificates", details)
	case RuleAutoRenewalDisabled:
		return notification.Define("Certificate Auto Renewal Disabled",
			"Automatic renewal of certificate %{name} is turned off", details)
	case RuleClientAuthEKURemoved:
		return notification.Define("Client Certificate Usage Removed",
			"Certificate %{name} is an upstream client certificate, but its CA no longer issues client authentication", details)
	case RuleValidationUnavailable:
		if finding.Details["reason"] == ReasonDNSProviderUnavailable {
			details["provider"] = finding.Details["provider_code"]
			return notification.Define("Certificate Validation Unavailable",
				"No enabled plugin provides the DNS provider %{provider} of certificate %{name}", details)
		}
		return notification.Define("Certificate Validation Unavailable",
			"The DNS credential of certificate %{name} is missing", details)
	case RuleRenewalIntervalTooLong:
		details["days"] = finding.Details["threshold_days"]
		details["validity"] = finding.Details["validity_days"]
		return notification.Define("Certificate Renewal Interval Too Long",
			"The renewal interval of %{days} days is too long for the %{validity} day certificates Let's Encrypt issues from %{date}", details)
	case RuleRenewAfterIssuanceTooShort:
		details["days"] = finding.Details["renew_after_days"]
		return notification.Define("Certificate Renewal Too Frequent",
			"Certificates renew %{days} days after they were issued, which can run into the Let's Encrypt rate limits", details)
	default:
		return nil
	}
}
