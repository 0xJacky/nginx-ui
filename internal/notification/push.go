package notification

import (
	"net/url"
	"strings"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/event"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
)

var notificationURLByTitle = map[string]string{
	"Reload Remote Nginx Error":               "#/nodes",
	"Reload Remote Nginx Success":             "#/nodes",
	"Restart Remote Nginx Error":              "#/nodes",
	"Restart Remote Nginx Success":            "#/nodes",
	"Auto Backup Configuration Error":         "#/backup/auto-backup",
	"Auto Backup Failed":                      "#/backup/auto-backup",
	"Auto Backup Storage Failed":              "#/backup/auto-backup",
	"Auto Backup Completed":                   "#/backup/auto-backup",
	"Renew Certificate Success":               "#/certificates/list",
	"Renew Certificate Error":                 "#/certificates/list",
	"Old Certificate Not Revoked":             "#/certificates/list",
	"Certificate Expired":                     "#/certificates/list",
	"Certificate Expiration Notice":           "#/certificates/list",
	"Certificate Expiring Soon":               "#/certificates/list",
	"Sync Certificate Error":                  "#/certificates/list",
	"Sync Certificate Success":                "#/certificates/list",
	"Sync Password File Error":                "#/basic-auth",
	"Password File Usage Unknown":             "#/basic-auth",
	"Sync Password File Success":              "#/basic-auth",
	"Sync Config Error":                       "#/config",
	"Sync Config Success":                     "#/config",
	"Convert Remote Upstream Error":           "#/upstream/list",
	"Convert Remote Upstream Success":         "#/upstream/list",
	"Rename Remote Config Error":              "#/config",
	"Rename Remote Config Success":            "#/config",
	"Delete Remote Config Error":              "#/config",
	"Delete Remote Config Success":            "#/config",
	"Auto Sync Namespace Error":               "#/namespaces",
	"External Notification Test":              "#/preference",
	"Certificate Paths Migrated":              "#/certificates/list",
	"Certificate Configuration Mismatch":      "#/certificates/list",
	"Certificate Path Migration Failed":       "#/certificates/list",
	"Delete Remote Site Error":                "#/sites/list",
	"Delete Remote Site Success":              "#/sites/list",
	"Disable Remote Site Error":               "#/sites/list",
	"Disable Remote Site Success":             "#/sites/list",
	"Enable Remote Site Error":                "#/sites/list",
	"Enable Remote Site Success":              "#/sites/list",
	"Enable Remote Site Maintenance Error":    "#/sites/list",
	"Enable Remote Site Maintenance Success":  "#/sites/list",
	"Disable Remote Site Maintenance Error":   "#/sites/list",
	"Disable Remote Site Maintenance Success": "#/sites/list",
	"Rename Remote Site Error":                "#/sites/list",
	"Rename Remote Site Success":              "#/sites/list",
	"Save Remote Site Error":                  "#/sites/list",
	"Save Remote Site Success":                "#/sites/list",
	"Remote Site Reload Pending":              "#/sites/list",
	"Site Health Check Failed":                "#/sites/list",
	"Site Health Check Recovered":             "#/sites/list",
	"Delete Remote Stream Error":              "#/streams",
	"Delete Remote Stream Success":            "#/streams",
	"Disable Remote Stream Error":             "#/streams",
	"Disable Remote Stream Success":           "#/streams",
	"Enable Remote Stream Error":              "#/streams",
	"Enable Remote Stream Success":            "#/streams",
	"Rename Remote Stream Error":              "#/streams",
	"Rename Remote Stream Success":            "#/streams",
	"Save Remote Stream Error":                "#/streams",
	"Save Remote Stream Success":              "#/streams",
	"Remote Stream Reload Pending":            "#/streams",
	"All Recovery Codes Have Been Used":       "#/profile",
}

func resolveNotificationURL(title string, details any) string {
	fallback := notificationURLByTitle[title]

	payload, ok := details.(map[string]any)
	if !ok {
		return toAbsoluteNotificationURL(fallback)
	}

	customURL, ok := payload["url"].(string)
	if !ok {
		return toAbsoluteNotificationURL(fallback)
	}

	customURL = strings.TrimSpace(customURL)
	if customURL == "" {
		return toAbsoluteNotificationURL(fallback)
	}

	return toAbsoluteNotificationURL(customURL)
}

func preferredNotificationOrigin() string {
	for _, origin := range settings.WebAuthnSettings.RPOrigins {
		trimmed := strings.TrimSpace(origin)
		if trimmed == "" {
			continue
		}

		parsed, err := url.Parse(trimmed)
		if err != nil || parsed.Scheme == "" || parsed.Host == "" {
			continue
		}

		return strings.TrimRight(trimmed, "/")
	}

	return ""
}

func toAbsoluteNotificationURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}

	lower := strings.ToLower(raw)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		return raw
	}

	origin := preferredNotificationOrigin()
	if origin == "" {
		return raw
	}

	if strings.HasPrefix(raw, "#") {
		return origin + "/" + raw
	}

	if strings.HasPrefix(raw, "/") {
		return origin + raw
	}

	return origin + "/" + raw
}

func push(nType model.NotificationType, title string, content string, details any) {
	pushWithExternalTargets(nType, title, content, details, nil, false, nil)
}

func pushTo(nType model.NotificationType, title string, content string, details any, externalNotifyIDs []uint64) {
	pushWithExternalTargets(nType, title, content, details, externalNotifyIDs, true, nil)
}

func pushWithExternalTargets(nType model.NotificationType, title string, content string, details any, externalNotifyIDs []uint64, targeted bool, report func(isStored bool)) {
	data := &model.Notification{
		Type:    nType,
		Title:   title,
		Content: content,
		URL:     resolveNotificationURL(title, details),
		Details: details,
	}
	// A notification that is stored later keeps the time of its event.
	data.CreatedAt = time.Now()

	writes.write(&notificationWrite{
		data:    data,
		deliver: func() { deliver(data, externalNotifyIDs, targeted) },
		report:  report,
	})
}

// deliver sends a stored notification to the clients and external services.
func deliver(data *model.Notification, externalNotifyIDs []uint64, targeted bool) {
	// Use event system instead of direct broadcast
	event.Publish(event.Event{
		Type: event.TypeNotification,
		Data: data,
	})

	// Keep the old broadcast for backward compatibility
	broadcast(data)

	extNotify := &ExternalMessage{data}
	if targeted {
		extNotify.SendTo(externalNotifyIDs)
	} else {
		extNotify.Send()
	}
}
