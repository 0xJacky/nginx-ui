package cert

import (
	"math"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/event"
	"github.com/0xJacky/Nginx-UI/internal/notification"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/uozi-tech/cosy/logger"
)

type expiryNotificationStage string

const (
	expiryStageNotice   expiryNotificationStage = "notice"
	expiryStageWarning  expiryNotificationStage = "warning"
	expiryStageUrgent   expiryNotificationStage = "urgent"
	expiryStageCritical expiryNotificationStage = "critical"
	expiryStageExpired  expiryNotificationStage = "expired"
)

type expiryNotification struct {
	Stage   expiryNotificationStage
	Type    model.NotificationType
	Title   string
	Content string
	Details map[string]any
}

func ExpiredNotify() {
	c := query.Cert
	certs, err := c.Find()
	if err != nil {
		logger.Errorf("ExpiredNotify: Err: %v\n", err)
		return
	}

	now := time.Now()
	for _, certModel := range certs {
		if certModel.SSLCertificatePath == "" {
			continue
		}

		certInfo, infoErr := GetCertInfo(certModel.SSLCertificatePath)
		if infoErr != nil {
			continue
		}

		notice := buildExpiryNotification(certModel, certInfo, now)
		if notice == nil {
			continue
		}

		sendExpiryNotification(notice)
		event.PublishCertExpiring(certModel.ID, certModel.Name, certModel.Domains, certInfo.NotAfter)
		updateExpiryNotificationState(certModel, certInfo.NotAfter, notice.Stage, now)
	}
}

func buildExpiryNotification(certModel *model.Cert, info *Info, now time.Time) *expiryNotification {
	if certModel == nil || info == nil || !info.NotAfter.After(info.NotBefore) {
		return nil
	}

	remaining := info.NotAfter.Sub(now)
	stage := expiryNotificationStage("")
	if remaining <= 0 {
		if remaining < -24*time.Hour {
			return nil
		}
		stage = expiryStageExpired
	} else if isShortLivedCertificate(info) {
		if certModel.NextAutoRenewAt != nil && now.Before(*certModel.NextAutoRenewAt) {
			return nil
		}
		stage = shortLivedExpiryStage(info.NotAfter.Sub(info.NotBefore), remaining)
	} else {
		stage = standardExpiryStage(remaining)
		if certModel.AutoCert == model.AutoCertEnabled {
			policy := CurrentRenewalPolicy()
			renewAt := policy.renewalTime(certModel, info, now)
			if !renewAt.IsZero() {
				thresholdAt := certificateRenewalTime(info, policy.ThresholdDays)
				if renewAt.Before(thresholdAt) {
					// Give the renewal job time to pick the certificate up.
					renewAt = renewAt.Add(expiringRenewalGrace)
				}
				// The fixed thresholds would announce an expiry that the renewal
				// job is about to prevent. Stay quiet until that job is due, and
				// report the expiry right away once less validity is left than the
				// renewal threshold. A renewal that is due earlier because of the
				// time since issuance is no expiry problem by itself, so until
				// then only the fixed thresholds apply.
				if !now.After(renewAt) {
					return nil
				}
				if stage == "" && now.After(thresholdAt) {
					stage = expiryStageNotice
				}
			}
		}
	}
	if stage == "" || expiryNotificationAlreadySent(certModel, info.NotAfter, stage) {
		return nil
	}

	details := map[string]any{
		"name":      getAutoRenewTargetName(certModel),
		"not_after": info.NotAfter,
		"stage":     stage,
	}
	days := int(math.Ceil(remaining.Hours() / 24))
	if stage != expiryStageExpired && days > 1 {
		details["days"] = days
	}

	message := buildExpiryNotificationMessage(stage, days, details)
	return &expiryNotification{
		Stage:   stage,
		Type:    expiryNotificationType(stage),
		Title:   message.Title,
		Content: message.Content,
		Details: details,
	}
}

func buildExpiryNotificationMessage(stage expiryNotificationStage, days int,
	details map[string]any) *model.Notification {
	switch {
	case stage == expiryStageExpired:
		return notification.Define("Certificate Expired",
			"Certificate %{name} has expired", details)
	case stage == expiryStageNotice && days <= 1:
		return notification.Define("Certificate Expiration Notice",
			"Certificate %{name} will expire in 1 day", details)
	case stage == expiryStageNotice:
		return notification.Define("Certificate Expiration Notice",
			"Certificate %{name} will expire in %{days} days", details)
	case days <= 1:
		return notification.Define("Certificate Expiring Soon",
			"Certificate %{name} will expire in 1 day", details)
	default:
		return notification.Define("Certificate Expiring Soon",
			"Certificate %{name} will expire in %{days} days", details)
	}
}

func shortLivedExpiryStage(validity, remaining time.Duration) expiryNotificationStage {
	criticalThreshold := validity / 24
	if criticalThreshold < 6*time.Hour {
		criticalThreshold = 6 * time.Hour
	}

	switch {
	case remaining <= criticalThreshold:
		return expiryStageCritical
	case remaining <= validity/8:
		return expiryStageUrgent
	case remaining <= validity/4:
		return expiryStageNotice
	default:
		return ""
	}
}

func standardExpiryStage(remaining time.Duration) expiryNotificationStage {
	switch {
	case remaining <= 24*time.Hour:
		return expiryStageCritical
	case remaining <= 3*24*time.Hour:
		return expiryStageUrgent
	case remaining <= 7*24*time.Hour:
		return expiryStageWarning
	case remaining <= 14*24*time.Hour:
		return expiryStageNotice
	default:
		return ""
	}
}

func expiryNotificationAlreadySent(certModel *model.Cert, notAfter time.Time,
	stage expiryNotificationStage) bool {
	if certModel.LastExpiryNotifyNotAfter == nil ||
		!certModel.LastExpiryNotifyNotAfter.Equal(notAfter) {
		return false
	}
	return expiryNotificationStageRank(expiryNotificationStage(certModel.LastExpiryNotifyStage)) >=
		expiryNotificationStageRank(stage)
}

func expiryNotificationStageRank(stage expiryNotificationStage) int {
	switch stage {
	case expiryStageNotice:
		return 1
	case expiryStageWarning:
		return 2
	case expiryStageUrgent:
		return 3
	case expiryStageCritical:
		return 4
	case expiryStageExpired:
		return 5
	default:
		return 0
	}
}

func expiryNotificationType(stage expiryNotificationStage) model.NotificationType {
	switch stage {
	case expiryStageCritical, expiryStageExpired:
		return model.NotificationError
	case expiryStageWarning, expiryStageUrgent:
		return model.NotificationWarning
	default:
		return model.NotificationInfo
	}
}

func sendExpiryNotification(notice *expiryNotification) {
	switch notice.Type {
	case model.NotificationError:
		notification.Error(notice.Title, notice.Content, notice.Details)
	case model.NotificationWarning:
		notification.Warning(notice.Title, notice.Content, notice.Details)
	default:
		notification.Info(notice.Title, notice.Content, notice.Details)
	}
}

func updateExpiryNotificationState(certModel *model.Cert, notAfter time.Time,
	stage expiryNotificationStage, notifiedAt time.Time) {
	certModel.LastExpiryNotifyAt = &notifiedAt
	certModel.LastExpiryNotifyNotAfter = &notAfter
	certModel.LastExpiryNotifyStage = string(stage)

	db := model.UseDB()
	if db == nil || certModel.ID == 0 {
		return
	}
	if err := db.Model(&model.Cert{}).Where("id = ?", certModel.ID).Updates(map[string]any{
		"last_expiry_notify_at":        notifiedAt,
		"last_expiry_notify_not_after": notAfter,
		"last_expiry_notify_stage":     string(stage),
	}).Error; err != nil {
		logger.Error(err)
	}
}
