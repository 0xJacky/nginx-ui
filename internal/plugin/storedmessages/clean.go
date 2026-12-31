// Package storedmessages removes what plugins said from the messages that
// versions before the redaction of plugin messages stored. They can hold a
// secret, also one that was replaced since and that nothing knows any more, so
// the text of a plugin goes as a whole. The status, the time and what Nginx UI
// itself wrote stay.
package storedmessages

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"slices"

	"github.com/0xJacky/Nginx-UI/model"
	"github.com/go-gormigrate/gormigrate/v2"
	"github.com/uozi-tech/cosy/logger"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	gormlogger "gorm.io/gorm/logger"
)

// batchSize limits the messages in memory. A log can be long.
const batchSize = 200

// The jobs are recorded like the migrations of the database. So each runs once,
// again after a failure, and again when a backup from before it is restored.
// They are no part of these migrations, because a failed one stops the start.
const (
	messagesID = "20261231000001"
	historyID  = "20261231000002"
)

// CleanMessages cleans the last message of backups, certificates and all the
// other features. Call it before the plugins start, since the plugin manager
// keeps the last error of a plugin in memory.
func CleanMessages(ctx context.Context) {
	runOnce(ctx, messagesID, cleanMessages)
}

// CleanHistory cleans the notifications, the deployments and the issuance logs.
// There can be many, so call it in the background.
func CleanHistory(ctx context.Context) {
	runOnce(ctx, historyID, cleanHistory)
}

// runOnce runs a job unless the database records that it is done. A failure is
// only logged.
func runOnce(ctx context.Context, id string, job func(db *gorm.DB) error) {
	defer func() {
		if r := recover(); r != nil {
			logger.Errorf("Cleaning the stored plugin messages panicked: %v\n%s", r, debug.Stack())
		}
	}()
	db := model.UseDB()
	if db == nil {
		return
	}
	// The statements hold the messages, which must not get into the log.
	db = db.Session(&gorm.Session{NewDB: true, Context: ctx, Logger: gormlogger.Discard})
	err := gormigrate.New(db, gormigrate.DefaultOptions, []*gormigrate.Migration{{ID: id, Migrate: job}}).Migrate()
	if err != nil {
		logger.Errorf("Cleaning the stored plugin messages failed, the next start tries again: %v", err)
	}
}

func cleanMessages(db *gorm.DB) error {
	c := cleaner{secrets: knownSecrets(db)}
	return errors.Join(
		cleanColumn(db, "auto_backups", "last_backup_error", c.text),
		cleanColumn(db, "blocklist_sources", "last_message", c.text),
		cleanColumn(db, "upstream_discoveries", "last_message", c.text),
		cleanColumn(db, "certs", "last_error", c.text),
		cleanColumn(db, "certs", "last_auto_renew_error", c.text),
		cleanColumn(db, "plugins", "last_error", c.text),
		cleanColumn(db, "dns_domains", "ddns_config", c.ddns),
		cleanColumn(db, "ingresses", "status", c.ingressStatus),
	)
}

func cleanHistory(db *gorm.DB) error {
	c := cleaner{secrets: knownSecrets(db)}
	return errors.Join(
		cleanColumn(db, "certs", "log", c.log),
		// The message of a successful deployment is the answer of the plugin.
		cleanColumn(db.Where("status = ?", model.CertDeploymentOK), "cert_deployments", "message",
			func(string) string { return Removed }),
		cleanColumn(db.Where("status <> ?", model.CertDeploymentOK), "cert_deployments", "message", c.text),
		cleanNotifications(db, c),
	)
}

// cleanColumn cleans one text column of a table, also in deleted rows.
func cleanColumn(scope *gorm.DB, table, column string, clean func(text string) string) error {
	// The scope must not collect the conditions of the batches.
	scope = scope.Session(&gorm.Session{})
	db := scope.Session(&gorm.Session{NewDB: true})
	name := clause.Column{Name: column}
	for last := uint64(0); ; {
		var rows []struct {
			ID   uint64
			Text string
		}
		if err := scope.Table(table).Select("id, ? AS text", name).
			Where("id > ? AND ? <> ''", last, name).
			Order("id").Limit(batchSize).Find(&rows).Error; err != nil {
			return fmt.Errorf("read %s of %s: %w", column, table, err)
		}
		for _, row := range rows {
			last = row.ID
			cleaned := clean(row.Text)
			if cleaned == row.Text {
				continue
			}
			// A message that was written meanwhile is a new one.
			if err := db.Table(table).Where("id = ? AND ? = ?", row.ID, name, row.Text).
				UpdateColumn(column, cleaned).Error; err != nil {
				return fmt.Errorf("clean %s of %s: %w", column, table, err)
			}
		}
		if len(rows) < batchSize {
			return nil
		}
	}
}

// siteAlerts are the titles of the notifications that quote the result of a site
// check. A site has recovered when it answers, also with a problem.
var siteAlerts = []string{"Site Health Check Failed", "Site Health Check Recovered"}

func cleanNotifications(db *gorm.DB, c cleaner) error {
	// A probe says without any wording around it why a site is down.
	var names []string
	if err := db.Unscoped().Model(&model.SiteConfig{}).Where("probe_kind LIKE ?", pluginKinds).
		Pluck("site_name", &names).Error; err != nil {
		return fmt.Errorf("list the sites with a probe: %w", err)
	}
	probed := make(map[string]bool, len(names))
	for _, name := range names {
		probed[name] = true
	}
	// A site that is checked without the probe now can still have its values.
	eachConfig(db, func(row *model.SiteConfig) {
		if len(row.ProbeConfig) > 0 {
			probed[row.SiteName] = true
		}
	})

	for last := uint64(0); ; {
		var rows []struct {
			ID      uint64
			Title   string
			Content string
			Details string
		}
		if err := db.Table("notifications").Select("id, title, content, details").
			Where("id > ?", last).Order("id").Limit(batchSize).Find(&rows).Error; err != nil {
			return fmt.Errorf("read the notifications: %w", err)
		}
		for _, row := range rows {
			last = row.ID
			changes := map[string]any{}
			if title := c.text(row.Title); title != row.Title {
				changes["title"] = title
			}
			if content := c.text(row.Content); content != row.Content {
				changes["content"] = content
			}
			details := c.json(row.Details)
			if slices.Contains(siteAlerts, row.Title) {
				details = c.siteAlert(details, probed)
			}
			if details != row.Details {
				changes["details"] = details
			}
			if len(changes) == 0 {
				continue
			}
			if err := db.Table("notifications").Where("id = ?", row.ID).UpdateColumns(changes).Error; err != nil {
				return fmt.Errorf("clean the notifications: %w", err)
			}
		}
		if len(rows) < batchSize {
			return nil
		}
	}
}

// probeResults are the reasons Nginx UI gives when a probe gives none.
var probeResults = map[string]bool{
	"":                                      true,
	"the probe reported the target as down": true,
	"the probe reported the target as degraded": true,
}

// siteAlert removes the reason a probe gave from an alert of one of its sites.
func (c cleaner) siteAlert(details string, probed map[string]bool) string {
	cleaned, _ := c.document(details, func(node any) any {
		alert, _ := node.(map[string]any)
		site, _ := alert["site"].(string)
		reason, _ := alert["error"].(string)
		if probed[site] && !probeResults[reason] && !pluginText.MatchString(reason) {
			alert["error"] = Removed
		}
		return node
	})
	return cleaned
}
