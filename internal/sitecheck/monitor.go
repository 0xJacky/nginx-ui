package sitecheck

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/google/uuid"
	"github.com/uozi-tech/cosy"
	"github.com/uozi-tech/cosy/logger"
	"gorm.io/gorm"
)

// externalSiteKeyPrefix starts the site key of a monitor. The key of an indexed
// site starts with "#<index>|" or the site name, which cannot hold a slash.
const externalSiteKeyPrefix = "external/"

const maxMonitorNameLength = 100

// indexedSitesOnly limits a query on the site configs to the entries that
// belong to indexed sites. The upkeep of those entries deletes and rebuilds
// rows, which must never reach the monitors a user added.
func indexedSitesOnly(db *gorm.DB) *gorm.DB {
	return db.Where("external = ?", false)
}

// ParseCheckURL validates a URL a health check may request.
func ParseCheckURL(field, rawURL string) (*url.URL, error) {
	parsed, err := url.ParseRequestURI(rawURL)
	if err != nil || parsed.Hostname() == "" || parsed.User != nil || strings.Contains(rawURL, "#") {
		return nil, fmt.Errorf("%s must be an absolute URL without user information or a fragment", field)
	}
	switch strings.ToLower(parsed.Scheme) {
	case "http", "https", "grpc", "grpcs":
		return parsed, nil
	default:
		return nil, fmt.Errorf("%s scheme must be http, https, grpc, or grpcs", field)
	}
}

// externalMonitors loads the monitors the user added.
func externalMonitors() []*model.SiteConfig {
	// Tests of the collection run without a database.
	if query.SiteConfig == nil {
		return nil
	}
	sc := query.SiteConfig
	monitors, err := sc.Where(sc.External.Is(true)).Find()
	if err != nil {
		logger.Errorf("Failed to load site monitors: %v", err)
		return nil
	}
	return monitors
}

// checkMonitor checks a monitor with the same code as a site. Its configuration
// is the one it was collected with: it has no indexed site to look one up by.
func (sc *SiteChecker) checkMonitor(ctx context.Context, snapshot *SiteInfo) (*SiteInfo, error) {
	config := snapshot.SiteConfig
	if config.HealthCheckConfig == nil {
		config.HealthCheckConfig = monitorHealthCheckConfig(config.Scheme)
	}
	return sc.checkSiteWithConfig(ctx, config.SiteKey, config.SiteName, config.GetURL(), &config, nil)
}

func monitorHealthCheckConfig(scheme string) *model.HealthCheckConfig {
	return &model.HealthCheckConfig{
		Protocol:       scheme,
		Method:         "GET",
		Path:           "/",
		ExpectedStatus: []int{200},
		GRPCMethod:     "Check",
	}
}

// SetMonitorTarget validates and applies the name and the URL of a monitor. An
// empty name selects the host.
func SetMonitorTarget(config *model.SiteConfig, name, rawURL string) error {
	rawURL = strings.TrimSpace(rawURL)
	parsed, err := ParseCheckURL("url", rawURL)
	if err != nil {
		return cosy.WrapErrorWithParams(ErrInvalidMonitorURL, err.Error())
	}
	name = strings.TrimSpace(name)
	if name == "" {
		name = parsed.Host
	}
	if utf8.RuneCountInString(name) > maxMonitorNameLength || strings.ContainsFunc(name, unicode.IsControl) {
		return ErrInvalidMonitorName
	}
	if err = config.SetFromURL(rawURL); err != nil {
		return cosy.WrapErrorWithParams(ErrInvalidMonitorURL, err.Error())
	}
	config.SiteName = name
	return nil
}

// CreateMonitor adds a monitor for a URL this instance does not serve, with the
// check settings an indexed site starts with.
func CreateMonitor(name, rawURL string) (*model.SiteConfig, error) {
	monitor := &model.SiteConfig{
		SiteKey:            externalSiteKeyPrefix + uuid.NewString(),
		External:           true,
		HealthCheckEnabled: true,
		CheckInterval:      300,
		Timeout:            10,
		UserAgent:          "Nginx-UI Site Checker/1.0",
		MaxRedirects:       3,
		FollowRedirects:    true,
		CheckFavicon:       true,
	}
	if err := SetMonitorTarget(monitor, name, rawURL); err != nil {
		return nil, err
	}
	monitor.HealthCheckConfig = monitorHealthCheckConfig(monitor.Scheme)

	// New monitors go to the end of a custom order.
	sc := query.SiteConfig
	last, err := sc.Order(sc.CustomOrder.Desc()).Limit(1).Find()
	if err != nil {
		return nil, err
	}
	if len(last) > 0 && last[0].CustomOrder > 0 {
		monitor.CustomOrder = last[0].CustomOrder + 1
	}

	if err = sc.Create(monitor); err != nil {
		return nil, err
	}
	monitorsChanged()
	return monitor, nil
}

// DeleteMonitor removes a monitor together with its alert state. The row may
// hold credentials, so it is not kept as a soft deleted one.
func DeleteMonitor(id uint64) error {
	sc := query.SiteConfig
	monitor, err := sc.Where(sc.ID.Eq(id), sc.External.Is(true)).First()
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrMonitorNotFound
	}
	if err != nil {
		return err
	}

	// A check that is still running evaluates its alert under this lock.
	unlock := lockSiteHealthAlert(monitor.SiteKey)
	err = model.UseDB().Transaction(func(tx *gorm.DB) error {
		if err := tx.Unscoped().Delete(&model.SiteConfig{}, monitor.ID).Error; err != nil {
			return err
		}
		return tx.Unscoped().Where("site_key = ?", monitor.SiteKey).Delete(&model.SiteHealthAlertState{}).Error
	})
	unlock()
	if err != nil {
		return err
	}
	InvalidateSiteConfigCacheForHost(monitor.SiteKey)
	monitorsChanged()
	return nil
}

// monitorsChanged shows a changed set of monitors on every dashboard at once
// and then checks them.
func monitorsChanged() {
	service := GetService()
	if service == nil {
		return
	}
	service.checker.CollectSites()
	service.checker.broadcastUpdate()
	service.RefreshSites()
}

// isDeletedMonitor reports whether a monitor was deleted while it was checked,
// so that the last result neither sends an alert nor stores its state again.
func isDeletedMonitor(db *gorm.DB, config *model.SiteConfig) bool {
	if !config.External {
		return false
	}
	var count int64
	err := db.Model(&model.SiteConfig{}).Where("id = ?", config.ID).Count(&count).Error
	return err == nil && count == 0
}
