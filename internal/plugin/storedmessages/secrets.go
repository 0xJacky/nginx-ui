package storedmessages

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"

	"github.com/0xJacky/Nginx-UI/internal/inspect"
	"github.com/0xJacky/Nginx-UI/internal/redact"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/uozi-tech/cosy/logger"
	"gorm.io/gorm"
)

const pluginKinds = "plugin:%"

// secretName matches the names of fields that often hold a credential and that
// inspect.IsSensitive leaves out, since they are too common in requests.
var secretName = regexp.MustCompile(`(?i)(?:^|[_-])(?:key|dsn|webhook|url|uri)$`)

// knownSecrets returns the secrets a plugin gets now. A replaced one is gone, so
// they only serve for the texts that cannot be told apart from those of Nginx
// UI. The plugin does not have to be installed: without its form, the name of a
// field tells which values to look at, and only those that look like a token
// count.
func knownSecrets(db *gorm.DB) (redact.Secrets, error) {
	var values []string
	add := func(config map[string]string, declared ...string) {
		for key, value := range config {
			if inspect.IsSensitive(key) || secretName.MatchString(key) || slices.Contains(declared, key) {
				values = append(values, value)
			}
		}
	}

	// Settings and options can also be lists and objects.
	addAny := func(config map[string]any) {
		texts := make(map[string]string, len(config))
		for key, value := range config {
			switch value := value.(type) {
			case string:
				texts[key] = value
			case []any, map[string]any:
				if encoded, err := json.Marshal(value); err == nil {
					texts[key] = string(encoded)
				}
			}
		}
		add(texts)
	}

	err := errors.Join(
		eachConfig(db, func(row *model.AutoBackup) { add(row.StorageConfig) }),
		eachConfig(db, func(row *model.CertDeployTarget) {
			// The keys that were secret when the values were saved.
			var declared []string
			_ = json.Unmarshal([]byte(row.ConfigSecretKeys), &declared)
			add(row.Config, declared...)
		}),
		eachConfig(db, func(row *model.BlocklistSource) { add(row.Config) }),
		eachConfig(db, func(row *model.UpstreamDiscovery) { add(row.Config) }),
		eachConfig(db.Where("type LIKE ?", pluginKinds), func(row *model.ExternalNotify) { add(row.Config) }),
		eachConfig(db, func(row *model.SiteConfig) { add(row.ProbeConfig) }),
		eachConfig(db, func(row *model.UpstreamConfig) { add(row.ProbeConfig) }),
		eachConfig(db, func(row *model.Cert) { addAny(row.ChallengeConfig) }),
		eachConfig(db, func(row *model.DnsCredential) {
			if row.Config != nil && row.Config.Configuration != nil {
				add(row.Config.Configuration.Credentials)
				add(row.Config.Configuration.Additional)
			}
		}),
		eachConfig(db, func(row *model.Plugin) { addAny(row.Settings) }),
	)
	return redact.OfUnrelated(values...), err
}

// eachConfig visits the rows of a table, also the deleted ones. It loads them
// one by one, so that a configuration that cannot be decrypted does not hide the
// others.
func eachConfig[T any](db *gorm.DB, visit func(row *T)) error {
	var ids []uint64
	if err := db.Unscoped().Model(new(T)).Order("id").Pluck("id", &ids).Error; err != nil {
		return fmt.Errorf("list the configurations of %T: %w", *new(T), err)
	}
	unreadable := 0
	for _, id := range ids {
		row := new(T)
		if err := db.Session(&gorm.Session{NewDB: true}).Unscoped().First(row, id).Error; err != nil {
			unreadable++
			continue
		}
		visit(row)
	}
	if unreadable > 0 {
		logger.Warnf("Stored plugin messages: %d configurations of %T cannot be read, their secrets are not looked for", unreadable, *new(T))
	}
	return nil
}
