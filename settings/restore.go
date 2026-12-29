package settings

import (
	"fmt"
	"reflect"
	"sort"
	"strings"

	"github.com/google/uuid"
	cosysettings "github.com/uozi-tech/cosy/settings"
	"gopkg.in/ini.v1"
)

type restoreSettingsSection struct {
	name            string
	prototype       any
	protectedFields map[string]struct{}
}

// restoreOnlyProtectedFields lists settings a portable restore keeps from the
// destination although the settings page may still edit them. A
// protected:"true" struct tag would also make cosy's ProtectedFill drop these
// fields on every settings save, so they are listed here instead. They point
// the instance at external endpoints that receive its credentials.
var restoreOnlyProtectedFields = map[string]map[string]struct{}{
	"openai": {
		"BaseUrl": {},
		"Token":   {},
		"Proxy":   {},
	},
	"http": {
		"GithubProxy": {},
	},
}

// destinationAnswers lists settings that hold this node's answer to a
// question, which a restore keeps from the destination even when it restores
// everything else from a backup of the same instance. That includes a
// question nobody has answered yet: the answer to the marketplace disclosure
// is recorded only through its consent endpoint, so a backup from before that
// answer, or from before the disclosure existed, does not turn a node that
// declined or was never asked into one that sends requests. The marketplace
// switch itself is restored from the backup; with an answer that does not
// allow the requests, a switch restored on makes the node ask again.
var destinationAnswers = []struct{ section, key string }{
	{"plugin", "MarketplaceConsent"},
}

// keepDestinationAnswers copies the destinationAnswers the current
// configuration holds into a backup restored in full. An answer the current
// configuration does not hold is taken from the backup. A restore that
// replaces a missing or unreadable configuration is not held back: the boot
// then decides the answer as it does for a configuration without one.
func keepDestinationAnswers(currentPath string, backupConfig *ini.File) []string {
	currentConfig, err := loadRestoreConfig(currentPath)
	if err != nil {
		return nil
	}
	var kept []string
	for _, answer := range destinationAnswers {
		if !currentConfig.HasSection(answer.section) || !currentConfig.Section(answer.section).HasKey(answer.key) {
			continue
		}
		if copied, err := copyINIKey(currentConfig, backupConfig, answer.section, answer.key); err == nil && copied {
			kept = append(kept, answer.section+"."+answer.key)
		}
	}
	return kept
}

func restoreSettingsSections() []restoreSettingsSection {
	result := []restoreSettingsSection{
		{
			name:      "app",
			prototype: cosysettings.AppSettings,
			protectedFields: map[string]struct{}{
				"JwtSecret": {},
			},
		},
		{
			name:      "server",
			prototype: cosysettings.ServerSettings,
			protectedFields: map[string]struct{}{
				// As auth.TrustedProxies: it belongs to the network of the
				// destination and decides whose client addresses are believed.
				"TrustedProxies": {},
			},
		},
		{name: "log", prototype: cosysettings.LogSettings},
		{name: "sls", prototype: cosysettings.SLSSettings},
	}

	for name, prototype := range sections.AllFromFront() {
		result = append(result, restoreSettingsSection{
			name:            name,
			prototype:       prototype,
			protectedFields: restoreOnlyProtectedFields[name],
		})
	}
	return result
}

// BuildRestoreConfig parses and validates a backup configuration. Portable
// restores copy every field except destination-owned protected settings.
func BuildRestoreConfig(backupPath, currentPath string, preserveProtected bool) ([]byte, []string, error) {
	backupConfig, err := loadRestoreConfig(backupPath)
	if err != nil {
		return nil, nil, fmt.Errorf("load backup settings: %w", err)
	}

	var skipped []string
	if preserveProtected {
		currentConfig, err := loadRestoreConfig(currentPath)
		if err != nil {
			return nil, nil, fmt.Errorf("load current settings: %w", err)
		}

		for _, section := range restoreSettingsSections() {
			fields, err := protectedINIFields(section)
			if err != nil {
				return nil, nil, err
			}
			for _, field := range fields {
				copied, err := copyINIKey(currentConfig, backupConfig, section.name, field)
				if err != nil {
					return nil, nil, err
				}
				if copied {
					skipped = append(skipped, section.name+"."+field)
				}
			}
		}
		skipped = append(skipped, dropLegacyServerKeys(backupConfig)...)
	} else {
		skipped = append(skipped, keepDestinationAnswers(currentPath, backupConfig)...)
	}

	if err := validateRestoreConfig(backupConfig); err != nil {
		return nil, nil, err
	}

	// The restored file must read back exactly as validated above, like every
	// other write of app.ini.
	output, err := encodeConf(backupConfig)
	if err != nil {
		return nil, nil, fmt.Errorf("serialize restored settings: %w", err)
	}
	sort.Strings(skipped)
	return output, skipped, nil
}

// EnsureSessionSecret returns the configuration in content with a new
// app.JwtSecret when it has none.
func EnsureSessionSecret(content []byte) ([]byte, error) {
	config, err := ini.LoadSources(ini.LoadOptions{AllowShadows: true}, content)
	if err != nil {
		return nil, fmt.Errorf("load restored settings: %w", err)
	}
	section := config.Section("app")
	if strings.TrimSpace(section.Key("JwtSecret").String()) != "" {
		return content, nil
	}
	section.Key("JwtSecret").SetValue(uuid.NewString())

	output, err := encodeConf(config)
	if err != nil {
		return nil, fmt.Errorf("serialize restored settings: %w", err)
	}
	return output, nil
}

// dropLegacyServerKeys removes the v1 [server] keys from a portable backup.
// A non-empty server.JwtSecret makes the next settings.Init run migrate(),
// which copies these keys into the v2 sections wherever the restored value is
// empty, so they would bypass the destination-owned settings kept above.
// Backups with a manifest are always v2 or later and never need the v1
// migration. Keys that are also current [server] fields are left alone.
func dropLegacyServerKeys(config *ini.File) []string {
	if !config.HasSection("server") {
		return nil
	}
	section := config.Section("server")

	current := map[string]struct{}{}
	serverType := reflect.TypeFor[cosysettings.Server]()
	for field := range serverType.Fields() {
		current[iniFieldName(field)] = struct{}{}
	}

	var dropped []string
	legacyType := reflect.TypeFor[serverV1]()
	for field := range legacyType.Fields() {
		name := iniFieldName(field)
		if _, ok := current[name]; ok || name == "" || !section.HasKey(name) {
			continue
		}
		section.DeleteKey(name)
		dropped = append(dropped, "server."+name)
	}
	return dropped
}

func loadRestoreConfig(configPath string) (*ini.File, error) {
	return ini.LoadSources(ini.LoadOptions{
		Loose:        false,
		AllowShadows: true,
	}, configPath)
}

func protectedINIFields(section restoreSettingsSection) ([]string, error) {
	typeOfSection := reflect.TypeOf(section.prototype)
	if typeOfSection == nil || typeOfSection.Kind() != reflect.Pointer || typeOfSection.Elem().Kind() != reflect.Struct {
		return nil, fmt.Errorf("settings section %q has an invalid prototype", section.name)
	}

	var fields []string
	sectionType := typeOfSection.Elem()
	for field := range sectionType.Fields() {
		_, manuallyProtected := section.protectedFields[field.Name]
		if field.Tag.Get("protected") != "true" && !manuallyProtected {
			continue
		}

		name := iniFieldName(field)
		if name != "" {
			fields = append(fields, name)
		}
	}
	sort.Strings(fields)
	return fields, nil
}

func iniFieldName(field reflect.StructField) string {
	name, _, _ := strings.Cut(field.Tag.Get("ini"), ",")
	if name == "-" {
		return ""
	}
	if name != "" {
		return name
	}
	return field.Name
}

func copyINIKey(source, destination *ini.File, sectionName, keyName string) (bool, error) {
	destinationHasKey := destination.HasSection(sectionName) && destination.Section(sectionName).HasKey(keyName)
	if !source.HasSection(sectionName) {
		if destinationHasKey {
			destination.Section(sectionName).DeleteKey(keyName)
		}
		return destinationHasKey, nil
	}
	sourceSection, err := source.GetSection(sectionName)
	if err != nil {
		return false, fmt.Errorf("read current settings section %q: %w", sectionName, err)
	}
	if !sourceSection.HasKey(keyName) {
		if destinationHasKey {
			destination.Section(sectionName).DeleteKey(keyName)
		}
		return destinationHasKey, nil
	}
	sourceKey, err := sourceSection.GetKey(keyName)
	if err != nil {
		return false, fmt.Errorf("read current setting %s.%s: %w", sectionName, keyName, err)
	}

	destinationSection, err := destination.NewSection(sectionName)
	if err != nil {
		return false, fmt.Errorf("create restored settings section %q: %w", sectionName, err)
	}
	destinationSection.DeleteKey(keyName)

	values := sourceKey.ValueWithShadows()
	if len(values) == 0 {
		values = []string{sourceKey.String()}
	}
	destinationKey, err := destinationSection.NewKey(keyName, values[0])
	if err != nil {
		return false, fmt.Errorf("restore protected setting %s.%s: %w", sectionName, keyName, err)
	}
	for _, value := range values[1:] {
		if err := destinationKey.AddShadow(value); err != nil {
			return false, fmt.Errorf("restore protected setting shadow %s.%s: %w", sectionName, keyName, err)
		}
	}
	return true, nil
}

func validateRestoreConfig(config *ini.File) error {
	for _, section := range restoreSettingsSections() {
		prototypeType := reflect.TypeOf(section.prototype)
		candidate := reflect.New(prototypeType.Elem()).Interface()
		if err := config.Section(section.name).StrictMapTo(candidate); err != nil {
			return fmt.Errorf("validate restored settings section %q: %w", section.name, err)
		}
	}
	return nil
}
