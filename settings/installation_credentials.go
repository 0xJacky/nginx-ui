package settings

import (
	"fmt"
	"net/url"
	"slices"
	"strings"

	cosysettings "github.com/uozi-tech/cosy/settings"
	"gopkg.in/ini.v1"
)

type settingName struct{ section, key string }

// installationCredentials lists the app.ini keys that authenticate this
// installation or the nodes it controls, or that protect what does: the node
// secret, the secrets that sign sessions and encrypt stored credentials, and
// the node URLs with the secrets of other nodes. A backup made for a service
// token leaves them out.
var installationCredentials = []settingName{
	{"app", "JwtSecret"},
	{"cluster", "Node"},
	{"crypto", "Secret"},
	{"node", "Secret"},
}

// legacyInstallationCredentials are the names some of them had in v1.
var legacyInstallationCredentials = []settingName{
	{"server", "JwtSecret"},
	{"server", "NodeSecret"},
}

// WithoutInstallationCredentials returns the configuration at path without the
// installationCredentials and without comments, and their names as section.Key, also of those it
// does not set.
func WithoutInstallationCredentials(path string) ([]byte, []string, error) {
	config, err := loadRestoreConfig(path)
	if err != nil {
		return nil, nil, fmt.Errorf("load settings: %w", err)
	}

	for _, credential := range slices.Concat(installationCredentials, legacyInstallationCredentials) {
		if !config.HasSection(credential.section) {
			continue
		}
		section := config.Section(credential.section)
		for _, name := range section.KeyStrings() {
			if strings.EqualFold(name, credential.key) {
				section.DeleteKey(name)
			}
		}
	}
	dropComments(config)

	output, err := encodeConf(config)
	if err != nil {
		return nil, nil, fmt.Errorf("serialize settings: %w", err)
	}
	withheld := make([]string, 0, len(installationCredentials))
	for _, credential := range installationCredentials {
		withheld = append(withheld, credential.section+"."+credential.key)
	}
	return output, withheld, nil
}

// dropComments removes every comment: one can hold a credential, such as the
// previous value of a key.
func dropComments(config *ini.File) {
	for _, section := range config.Sections() {
		section.Comment = ""
		for _, key := range section.Keys() {
			key.Comment = ""
		}
	}
}

// KeepWithheldSettings returns the configuration in content with every setting
// a backup left out, named as section.Key, set to the value the configuration
// at currentPath has.
func KeepWithheldSettings(content []byte, currentPath string, withheld []string) ([]byte, error) {
	config, err := ini.LoadSources(ini.LoadOptions{AllowShadows: true}, content)
	if err != nil {
		return nil, fmt.Errorf("load restored settings: %w", err)
	}
	current, err := loadRestoreConfig(currentPath)
	if err != nil {
		return nil, fmt.Errorf("load current settings: %w", err)
	}
	for _, name := range withheld {
		section, key, _ := strings.Cut(name, ".")
		if _, err := copyINIKey(current, config, section, key); err != nil {
			return nil, err
		}
	}
	output, err := encodeConf(config)
	if err != nil {
		return nil, fmt.Errorf("serialize restored settings: %w", err)
	}
	return output, nil
}

// InstallationCredentialValues returns the values of the
// installationCredentials in use, which the environment may have set. The
// master secrets are never used outside this installation; the node secrets
// are what one node sends to another.
func InstallationCredentialValues() (master, node []string) {
	master = []string{cosysettings.AppSettings.JwtSecret, CryptoSettings.Secret}
	node = []string{NodeSettings.Secret}
	for _, address := range ClusterSettings.Node {
		parsed, err := url.Parse(address)
		if err != nil {
			continue
		}
		node = append(node, parsed.Query().Get("node_secret"))
		// As app.ini has it when the secret is percent-encoded.
		for parameter := range strings.SplitSeq(parsed.RawQuery, "&") {
			if secret, found := strings.CutPrefix(parameter, "node_secret="); found {
				node = append(node, secret)
			}
		}
	}
	empty := func(value string) bool { return strings.TrimSpace(value) == "" }
	return slices.DeleteFunc(master, empty), slices.DeleteFunc(node, empty)
}
