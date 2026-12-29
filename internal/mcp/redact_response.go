package mcp

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"

	"github.com/uozi-tech/cosy"
	"github.com/uozi-tech/cosy/logger"
)

// The functions below work on decoded JSON, so a handler and the node proxy
// apply the same rule to the same answer, whatever version of the node wrote it.

// RedactedJSON returns value as decoded JSON after redact has changed it. The
// value itself stays as it is.
func RedactedJSON(value any, redact func(decoded any)) (any, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(bytes.NewReader(encoded))
	// Large integers must not turn into floats.
	decoder.UseNumber()
	var decoded any
	if err := decoder.Decode(&decoded); err != nil {
		return nil, err
	}
	redact(decoded)
	return decoded, nil
}

// settingURLFields are the settings that hold a URL, whatever their value looks
// like. RedactSettings also finds URLs in every other setting, but there it has
// to recognize them.
var settingURLFields = []string{
	"base_url", "ca_dir", "endpoint", "external_url", "github_proxy", "http_proxy", "proxy",
	"redirect_uri", "rp_origins", "websocket_trusted_origins",
}

// RedactSettings hides the credentials of the URLs in a settings answer.
func RedactSettings(decoded any) {
	redactStrings(decoded, "", func(field, value string) string {
		if field == "marketplace_sources" {
			return CatalogSourceView(value)
		}
		if slices.Contains(settingURLFields, field) {
			return RedactAddress(value)
		}
		if anyScheme.MatchString(value) {
			return RedactAddress(value)
		}
		return RedactAddressesInText(value)
	})
}

// redactStrings replaces every string in a decoded JSON value. field is the key
// the value, or the list that holds it, is stored under.
func redactStrings(decoded any, field string, redact func(field, value string) string) {
	switch value := decoded.(type) {
	case map[string]any:
		for key, item := range value {
			if text, ok := item.(string); ok {
				value[key] = redact(key, text)
				continue
			}
			redactStrings(item, key, redact)
		}
	case []any:
		for i, item := range value {
			if text, ok := item.(string); ok {
				value[i] = redact(field, text)
				continue
			}
			redactStrings(item, field, redact)
		}
	}
}

// catalogSourceKey keys the marks of CatalogSourceView. It lives as long as the
// process, which is as long as a page needs a mark it was given.
var catalogSourceKey = sync.OnceValue(func() []byte {
	key := make([]byte, sha256.Size)
	_, _ = rand.Read(key)
	return key
})

// CatalogSourceView is the URL of a plugin catalog as a read-only caller sees
// it. The URL also identifies the catalog, and two catalogs can differ in
// nothing but their credentials, so a URL with a hidden part gets a mark that is
// different for each of them. The mark is keyed: it does not help to test a
// guess of the hidden part.
func CatalogSourceView(rawURL string) string {
	view := RedactAddress(rawURL)
	if view == rawURL {
		return rawURL
	}
	mac := hmac.New(sha256.New, catalogSourceKey())
	mac.Write([]byte(rawURL))
	return view + "#" + hex.EncodeToString(mac.Sum(nil)[:6])
}

// RedactCatalog hides the credentials of the URLs in an answer of the plugin
// marketplace. Links and images keep their query, since the browser opens them.
func RedactCatalog(decoded any) {
	switch value := decoded.(type) {
	case []any:
		for _, item := range value {
			RedactCatalog(item)
		}
	case map[string]any:
		for key, field := range value {
			switch key {
			case "source", "default":
				redactStringField(value, key, CatalogSourceView)
			case "sources":
				redactCatalogSources(field)
			case "download_url", "signature_url", "readme_url":
				redactStringField(value, key, RedactAddress)
			case "icon_url", "catalog_icon", "dark_url", "homepage_url", "repository_url", "release_notes_url", "purchase_url":
				redactStringField(value, key, redactUserInfo)
			case "downloads":
				downloads, _ := field.(map[string]any)
				for _, download := range downloads {
					RedactCatalog(download)
					redactStringField(download, "url", RedactAddress)
				}
			case "screenshots":
				screenshots, _ := field.([]any)
				for _, screenshot := range screenshots {
					RedactCatalog(screenshot)
					redactStringField(screenshot, "url", redactUserInfo)
				}
			case "commercial", "data", "delisted", "installable_release", "plugin", "plugins", "release", "releases":
				RedactCatalog(field)
			}
		}
	}
}

// redactCatalogSources handles both forms of a list of catalogs: their URLs, or
// a record for each.
func redactCatalogSources(decoded any) {
	sources, _ := decoded.([]any)
	for i, source := range sources {
		if rawURL, ok := source.(string); ok {
			sources[i] = CatalogSourceView(rawURL)
			continue
		}
		RedactCatalog(source)
		redactStringField(source, "url", CatalogSourceView)
	}
}

func redactStringField(decoded any, key string, redact func(string) string) {
	record, _ := decoded.(map[string]any)
	if text, ok := record[key].(string); ok {
		record[key] = redact(text)
	}
}

// RedactURLsInError hides the credentials of the URLs an error quotes, see
// RedactAddressesInText. An error without any is returned as it is.
func RedactURLsInError(err error, known ...string) error {
	text := err.Error()
	if RedactAddressesInText(text, known...) == text {
		return err
	}
	coded, ok := errors.AsType[*cosy.Error](err)
	if !ok {
		return errors.New(RedactAddressesInText(text, known...))
	}
	redacted := *coded
	redacted.Message = RedactAddressesInText(coded.Message, known...)
	redacted.Params = make([]string, len(coded.Params))
	for i, param := range coded.Params {
		redacted.Params[i] = RedactAddressesInText(param, known...)
	}
	return &redacted
}

// RedactBackupEndpoint hides the credentials of the S3 address of a backup task
// and of the last error, which can quote the address without its scheme.
func RedactBackupEndpoint(endpoint, lastError string) (redactedEndpoint, redactedError string) {
	_, withoutScheme, _ := strings.Cut(endpoint, "://")
	return RedactAddress(endpoint), RedactAddressesInText(lastError, endpoint, withoutScheme)
}

// RedactIngress hides the credentials of the URLs in the conditions of an
// ingress, which repeat the error of its certificate.
func RedactIngress(decoded any) {
	redactStrings(decoded, "", func(field, value string) string {
		if field == "message" {
			return RedactAddressesInText(value)
		}
		return value
	})
}

// statusTextFields are the fields that hold the outcome of a run: of a plugin, a
// synchronization, a deployment or a check of a server.
var statusTextFields = []string{"error", "last_error", "last_message", "message"}

// RedactStatusTexts hides the credentials of the URLs in every status text of
// an answer, wherever it is in it.
func RedactStatusTexts(decoded any) {
	redactStrings(decoded, "", func(field, value string) string {
		if slices.Contains(statusTextFields, field) {
			return RedactAddressesInText(value)
		}
		return value
	})
}

// StatusTextsFor returns an answer as it is, or for a read-only caller after
// RedactStatusTexts. An answer that cannot be encoded is nil for that caller.
func StatusTextsFor(readOnly bool, answer any) any {
	if !readOnly {
		return answer
	}
	redacted, err := RedactedJSON(answer, RedactStatusTexts)
	if err != nil {
		logger.Error("Failed to redact the status texts of an answer:", err)
		return nil
	}
	return redacted
}

// RedactErrorAnswer hides the credentials of the URLs in every text of an error
// answer, whatever its shape.
func RedactErrorAnswer(decoded any) {
	redactStrings(decoded, "", func(_, value string) string { return RedactAddressesInText(value) })
}

// RedactEvent hides the credentials of the URLs in an event of the event feed:
// those in the details of a notification, and those a status text quotes, such as
// the error of a failed plugin installation or the results of a synchronization.
func RedactEvent(decoded any) {
	event, _ := decoded.(map[string]any)
	if details, ok := event["details"].(map[string]any); ok {
		RedactNotificationDetails(details)
		return
	}
	RedactStatusTexts(event)
}

// RedactAdvisories hides the credentials of the CA address in the details of
// certificate advisories.
func RedactAdvisories(decoded any) {
	redactStrings(decoded, "", func(field, value string) string {
		if field == "ca_dir" {
			return RedactAddress(value)
		}
		return value
	})
}
