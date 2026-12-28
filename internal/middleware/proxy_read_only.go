package middleware

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/0xJacky/Nginx-UI/internal/cert"
	"github.com/0xJacky/Nginx-UI/internal/config"
	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/internal/nginx_log/utils"
	"github.com/0xJacky/Nginx-UI/internal/nodeauth"
	"github.com/0xJacky/Nginx-UI/internal/template"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
)

type proxyJSONRedactor func(payload map[string]any) error

var errProxyRedactionShape = errors.New("response shape is invalid")

// readOnlyServiceTokenProxyRedactions hides the stored secrets a child node
// returns for a caller whose service token lacks api:write. The child
// authenticates the controller's node principal rather than the original
// token, so it answers in full and the controller must apply the read-only
// rule before relaying the response. Each entry mirrors the redaction its local
// handler applies, keeping the response shape and replacing values with the
// shared placeholder.
var readOnlyServiceTokenProxyRedactions = map[string]proxyJSONRedactor{
	"/api/acme_users":            redactJSONListItems(redactJSONURLs("proxy", "ca_dir")),
	"/api/acme_users/:id":        redactJSONURLs("proxy", "ca_dir"),
	"/api/auto_backup":           redactJSONListItems(redactJSONBackupEndpoint),
	"/api/auto_backup/:id":       redactJSONBackupEndpoint,
	"/api/blocklist_sources":     redactJSONStatusTexts,
	"/api/blocklist_sources/:id": redactJSONStatusTexts,
	"/api/cert_advisories": func(payload map[string]any) error {
		internalmcp.RedactAdvisories(payload["findings"])
		return nil
	},
	"/api/cert_deploy_targets/:id/deployments": redactJSONStatusTexts,
	"/api/certs":                            redactJSONListItems(redactJSONCertRecord),
	"/api/certs/:id":                        redactJSONCertificate,
	"/api/certs/:id/deploy_targets":         redactJSONStatusTexts,
	"/api/cluster/sync_tasks/:id":           redactJSONStatusTexts,
	"/api/config":                           refuseJSONPrivateKeyFile,
	"/api/config_histories":                 redactJSONListItems(redactJSONPrivateKeyBackup),
	"/api/dns/ddns":                         redactJSONStatusTexts,
	"/api/dns/domains":                      redactJSONListItems(redactJSONDomain),
	"/api/dns/domains/:id":                  redactJSONDomain,
	"/api/dns/domains/:id/ddns":             redactJSONStatusTexts,
	"/api/external_notifies":                redactJSONListItems(redactJSONValues("config")),
	"/api/external_notifies/:id":            redactJSONValues("config"),
	"/api/ingresses":                        redactJSONListItems(redactJSONIngress),
	"/api/ingresses/:name":                  redactJSONIngress,
	"/api/nodes":                            redactJSONStatusTexts,
	"/api/nodes/:id":                        redactJSONStatusTexts,
	"/api/notifications":                    redactJSONListItems(redactJSONNotification),
	"/api/notifications/:id":                redactJSONNotification,
	pluginListProxyRoute:                    redactJSONStatusTexts,
	marketplaceProxyRoute:                   redactJSONCatalog,
	marketplacePluginProxyRoute:             redactJSONCatalog,
	"/api/plugins/marketplace/consent":      redactJSONCatalog,
	"/api/plugins/marketplace/sources":      redactJSONCatalog,
	"/api/plugins/matrix":                   redactJSONStatusTexts,
	pluginUpdatesProxyRoute:                 redactJSONListItems(redactJSONCatalog),
	"/api/settings":                         redactJSONSettings,
	"/api/site_navigation":                  redactJSONListItems(redactJSONHealthCheck),
	"/api/site_navigation/health_check/:id": redactJSONHealthCheck,
	"/api/sites/:name":                      refuseJSONSecretConfig,
	"/api/snippets":                         redactJSONListItems(redactJSONSecretSnippetHeader),
	snippetProxyRoute:                       refuseJSONPrivateKey,
	"/api/streams/:name":                    refuseJSONSecretConfig,
	templateBlockProxyRoute:                 onlySnippetTemplates(refuseJSONPrivateKey),
	"/api/templates/blocks":                 redactJSONListItems(onlySnippetTemplates(redactJSONSecretSnippetHeader)),
	"/api/upstream/availability":            redactJSONStatusTexts,
	"/api/upstream/sockets":                 redactJSONStatusTexts,
	"/api/upstream_discoveries":             redactJSONStatusTexts,
	"/api/upstream_discoveries/:id":         redactJSONStatusTexts,
}

// A file can be secret on a child node only because the child's own
// configuration names it in a secret directive, which the controller cannot
// see. For the routes below the controller therefore asks the child to apply
// its own classification: it relays a read-only service token's request with
// proxyReadOnlyServiceTokenQuery, and a child that withheld secret files for
// it answers with secretFilesWithheldHeader. The controller still applies its
// own extension and content check afterwards.
//
// A child that does not answer predates this exchange and has applied nothing,
// so the controller cannot tell its secret files from the others. It then
// withholds every file instead, with the redaction listed here: a refused file
// read and history entries without content. Site, stream and snippet reads and
// templates rendered from a snippet return a file of the child as well, so they
// are refused like a file read. Lists name every snippet, but without what they
// read from its header.
var readOnlyServiceTokenUnconfirmedProxyRedactions = map[string]proxyJSONRedactor{
	"/api/config":           refuseJSONUnconfirmedFile,
	"/api/config_histories": redactJSONListItems(redactJSONBackupContent),
	"/api/sites/:name":      refuseJSONUnconfirmedFile,
	"/api/snippets":         redactJSONListItems(redactJSONSnippetHeader),
	snippetProxyRoute:       refuseJSONUnconfirmedFile,
	"/api/streams/:name":    refuseJSONUnconfirmedFile,
	templateBlockProxyRoute: onlySnippetTemplates(refuseJSONUnconfirmedFile),
	"/api/templates/blocks": redactJSONListItems(onlySnippetTemplates(redactJSONSnippetHeader)),
}

// templateBlockProxyRoute renders a template that is built in, comes from a
// plugin or, when the request asks for it, is a snippet of the node.
const templateBlockProxyRoute = "/api/templates/block/:name"

// snippetProxyRoute returns one snippet of the node.
const snippetProxyRoute = "/api/snippets/:file"

// refusesUnconfirmedSnippet reports whether a child's answer to a read-only
// service token opened one of its snippets, so that it is refused when the
// child does not confirm. Errors count as well, since they can quote the header
// or the content that does not parse. Only a refused credential and a rate
// limit are relayed as they are; a gateway error in front of the child cannot
// be told from an error of its handler.
func refusesUnconfirmedSnippet(route string, request *http.Request, upstreamStatus int) bool {
	switch upstreamStatus {
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusTooManyRequests:
		return false
	}
	return route == snippetProxyRoute ||
		route == templateBlockProxyRoute && proxyRequestRendersSnippet(request)
}

// proxyRequestRendersSnippet reports whether a relayed template request asks
// for a snippet. Like proxyRequestSearches it assumes so without a request.
func proxyRequestRendersSnippet(request *http.Request) bool {
	if request == nil || request.URL == nil {
		return true
	}
	return slices.Contains(request.URL.Query()["origin"], template.OriginCustom)
}

// readOnlyServiceTokenSearchedLists are the lists whose search parameter also
// matches file content. The controller asks the child to leave out the
// content of its secret files, as for the routes above. A child that does not
// confirm may have matched it, so the controller refuses a searched list from
// it. A list without a search matches no content and is relayed as it is.
var readOnlyServiceTokenSearchedLists = map[string]struct{}{
	"/api/configs": {},
	"/api/sites":   {},
	"/api/streams": {},
}

// childClassifiesSecretFiles reports whether the controller asks the child
// to withhold its own secret files on route.
func childClassifiesSecretFiles(route string) bool {
	_, reads := readOnlyServiceTokenUnconfirmedProxyRedactions[route]
	_, searches := readOnlyServiceTokenSearchedLists[route]
	return reads || searches
}

// proxyRequestSearches reports whether a relayed request carries a search. A
// response without its request cannot show that it does not, so it counts as
// searched.
func proxyRequestSearches(request *http.Request) bool {
	if request == nil || request.URL == nil {
		return true
	}
	return slices.ContainsFunc(request.URL.Query()["search"], func(value string) bool {
		return value != ""
	})
}

// proxyReadOnlyServiceTokenQuery marks a request relayed for a read-only
// service token. Like proxyVerifiedTwoFactorQuery it is set or removed by
// every proxy before the node transport signs the complete query, so a client
// cannot supply it, and a child honors it only behind node authentication.
const proxyReadOnlyServiceTokenQuery = "__nginx_ui_proxy_read_only_service_token"

// secretFilesWithheldHeader is the child's confirmation that it withheld its
// secret files from the relayed read-only caller. The value is the RFC 9651
// boolean true, `Secret-Files-Withheld: ?1`. The controller removes it from
// every relayed response.
const secretFilesWithheldHeader = "Secret-Files-Withheld"

// WithholdSecretFiles reports whether a configuration read must withhold
// secret files from its caller: a read-only service token calling this node,
// or a controller relaying the request of one. In the relayed case it also
// confirms to the controller that this node applied the rule, so call it
// before the response is written.
func WithholdSecretFiles(c *gin.Context) bool {
	if internalmcp.IsReadOnlyServiceTokenRequest(c) {
		return true
	}
	if _, isNode := c.Get(nodeauth.GinPrincipalKey); !isNode ||
		!c.Request.URL.Query().Has(proxyReadOnlyServiceTokenQuery) {
		return false
	}
	c.Header(secretFilesWithheldHeader, "?1")
	return true
}

// setProxyReadOnlyServiceToken replaces any client-supplied marker with the
// controller's own decision, which is only sent on the routes that use it.
func setProxyReadOnlyServiceToken(request *http.Request, route string, readOnly bool) {
	values := request.URL.Query()
	values.Del(proxyReadOnlyServiceTokenQuery)
	if readOnly && childClassifiesSecretFiles(route) {
		values.Set(proxyReadOnlyServiceTokenQuery, "true")
	}
	request.URL.RawQuery = values.Encode()
}

// takeSecretFilesWithheld reports whether a child confirmed that it withheld
// secret files, and removes the confirmation from the relayed response.
func takeSecretFilesWithheld(response *http.Response) bool {
	values := response.Header.Values(secretFilesWithheldHeader)
	response.Header.Del(secretFilesWithheldHeader)
	return len(values) == 1 && strings.Trim(values[0], " \t") == "?1"
}

// relayChildSecretFileRefusal keeps the 403 a child returns when it refuses a
// secret file to a relayed read-only caller, which the proxy would otherwise
// turn into a 503. It applies only to a refusal the child confirmed. The 403
// reaches only read-only service tokens and read-only users. It carries a cosy
// error, on which the web UI does not sign out.
func relayChildSecretFileRefusal(response *http.Response, route string, upstreamStatus int, childWithheld bool) {
	if _, classifiedByChild := readOnlyServiceTokenUnconfirmedProxyRedactions[route]; !classifiedByChild ||
		!childWithheld || upstreamStatus != http.StatusForbidden {
		return
	}
	response.StatusCode = http.StatusForbidden
	response.Status = strconv.Itoa(http.StatusForbidden) + " " + http.StatusText(http.StatusForbidden)
	response.Header.Del(proxyUpstreamStatusHeader)
}

// readOnlyServiceTokenRefusedProxyWebSockets lists child node feeds that can
// stream stored secrets. WebSocket frames are relayed without being decoded,
// so the controller cannot redact them and refuses to relay them for read-only
// tokens. The controller's own feeds redact in their handlers and stay
// available, and so do those in readOnlyServiceTokenRedactedProxyWebSockets.
//
// The log feed follows a file the caller names. Only the child can tell which
// of its files are secret, and a child that predates the rule follows any of
// them, so the feed is refused rather than relayed.
var readOnlyServiceTokenRefusedProxyWebSockets = map[string]struct{}{
	"/api/nginx_log":          {},
	"/api/site_navigation_ws": {},
}

// readOnlyServiceTokenRedactedProxyWebSockets lists child node feeds of JSON
// messages that are decoded and redacted for read-only tokens, see
// wsProxy.relayRedacted. Each redactor gets the whole message.
var readOnlyServiceTokenRedactedProxyWebSockets = map[string]func(message map[string]any){
	"/api/analytic/intro":           redactStatusTextMessage,
	"/api/analytic/nodes":           redactStatusTextMessage,
	"/api/events":                   func(message map[string]any) { internalmcp.RedactEvent(message["data"]) },
	"/api/upstream/availability_ws": redactStatusTextMessage,
}

func redactJSONListItems(redact proxyJSONRedactor) proxyJSONRedactor {
	return func(payload map[string]any) error {
		if payload["data"] == nil {
			return nil
		}
		items, ok := payload["data"].([]any)
		if !ok {
			return errProxyRedactionShape
		}
		for _, value := range items {
			item, ok := value.(map[string]any)
			if !ok {
				return errProxyRedactionShape
			}
			if err := redact(item); err != nil {
				return err
			}
		}
		return nil
	}
}

// jsonObjectAt follows path through nested objects. A missing or null step
// means there is nothing to redact.
func jsonObjectAt(payload map[string]any, path ...string) (map[string]any, error) {
	current := payload
	for _, key := range path {
		value, ok := current[key]
		if !ok || value == nil {
			return nil, nil
		}
		next, ok := value.(map[string]any)
		if !ok {
			return nil, errProxyRedactionShape
		}
		current = next
	}
	return current, nil
}

// redactJSONValues replaces every value of the object at path with the
// placeholder and keeps its keys.
func redactJSONValues(path ...string) proxyJSONRedactor {
	return func(payload map[string]any) error {
		values, err := jsonObjectAt(payload, path...)
		if err != nil || values == nil {
			return err
		}
		for key := range values {
			values[key] = settings.RedactedSensitiveValue
		}
		return nil
	}
}

// redactJSONCertificate leaves a relayed certificate as the local handler
// answers it: the certificates of the certificate file, a placeholder for the
// private key and masked challenge options. The controller judges the content
// itself, so this works with every version of the child. No other field should
// hold a private key; an answer that shows a PEM private key in one is refused.
func redactJSONCertificate(payload map[string]any) error {
	if value := payload["ssl_certificate"]; value != nil {
		content, ok := value.(string)
		if !ok {
			return errProxyRedactionShape
		}
		payload["ssl_certificate"] = cert.CertificatesOnly(content)
	}
	if value := payload["ssl_certificate_key"]; value != nil && value != "" {
		payload["ssl_certificate_key"] = settings.RedactedSensitiveValue
	}
	if err := redactJSONCertRecord(payload); err != nil {
		return err
	}
	return refuseJSONPrivateKey(payload)
}

// redactJSONCertRecord masks the challenge options of a certificate and the
// credentials of the URLs an issuance error quotes.
func redactJSONCertRecord(payload map[string]any) error {
	redactJSONTexts(payload, "last_error", "last_renewal_error")
	if log, ok := payload["log"].(string); ok {
		payload["log"] = internalmcp.RedactCertificateLog(log)
	}
	internalmcp.RedactAdvisories(payload["advisories"])
	return redactJSONChallengeConfig(payload)
}

func redactJSONChallengeConfig(payload map[string]any) error {
	options, err := jsonObjectAt(payload, "challenge_config")
	if err != nil || options == nil {
		return err
	}
	payload["challenge_config"] = cert.MaskChallengeConfig(options)
	return nil
}

// redactJSONDomain masks the provider credential of a domain and shortens the
// addresses in its last DDNS error.
func redactJSONDomain(payload map[string]any) error {
	ddns, err := jsonObjectAt(payload, "ddns_config")
	if err != nil {
		return err
	}
	redactJSONTexts(ddns, "last_error")
	return redactJSONDomainCredential(payload)
}

func redactJSONDomainCredential(payload map[string]any) error {
	for _, field := range []string{"credentials", "additional"} {
		redact := redactJSONValues("dns_credential", "config", "configuration", field)
		if err := redact(payload); err != nil {
			return err
		}
	}
	return nil
}

// redactJSONNotification mirrors the local notification redaction. Details that
// are no object hold no URL of a site alert.
func redactJSONNotification(payload map[string]any) error {
	if details, ok := payload["details"].(map[string]any); ok {
		internalmcp.RedactNotificationDetails(details)
	}
	return nil
}

// redactJSONHealthCheck mirrors the local health check redaction for
// read-only tokens: header values, the request body, and credentials embedded
// in the URL of a monitor, in the probe, click and favicon URLs, in the request
// path, and in the title and the error that quote one of them. The form values
// of a plugin probe kind are hidden from every service token by
// serviceTokenProxyRedactions.
func redactJSONHealthCheck(payload map[string]any) error {
	if err := redactJSONValues("health_check_config", "headers")(payload); err != nil {
		return err
	}
	healthCheck, err := jsonObjectAt(payload, "health_check_config")
	if err != nil {
		return err
	}
	displayURL, _ := payload["display_url"].(string)
	targetURL, _ := healthCheck["target_url"].(string)
	if text, ok := payload["error"].(string); ok {
		payload["error"] = internalmcp.RedactURLsInText(text, displayURL, targetURL)
	}
	if favicon, ok := payload["favicon_url"].(string); ok {
		payload["favicon_url"] = internalmcp.RedactURLCredentials(favicon)
	}
	if external, _ := payload["external"].(bool); external {
		if title, ok := payload["title"].(string); ok {
			payload["title"] = internalmcp.RedactURLsInText(title, displayURL, targetURL)
		}
		if displayURL != "" {
			payload["display_url"] = internalmcp.RedactURLCredentials(displayURL)
		}
	}
	if healthCheck == nil {
		return nil
	}
	if body, ok := healthCheck["body"].(string); ok && body != "" {
		healthCheck["body"] = settings.RedactedSensitiveValue
	}
	for _, field := range []string{"target_url", "click_url"} {
		if rawURL, ok := healthCheck[field].(string); ok {
			healthCheck[field] = internalmcp.RedactURLCredentials(strings.TrimSpace(rawURL))
		}
	}
	if path, ok := healthCheck["path"].(string); ok {
		healthCheck["path"] = internalmcp.RedactRequestPath(path)
	}
	return nil
}

// jsonSecretFile judges a relayed file by its extension and content. The
// references a child's own configuration makes are not visible here, so files
// that are secret only because a directive names them depend on the child
// applying the rule itself.
//
// A file with the name of a log is withheld too, as the local handlers do. A
// child that predates that rule confirms only the older one.
func jsonSecretFile(payload map[string]any) bool {
	path, _ := payload["filepath"].(string)
	content, _ := payload["content"].(string)
	return utils.HasLogFileName(path) || config.IsSecretFileContent(path, []byte(content))
}

func redactJSONPrivateKeyBackup(payload map[string]any) error {
	if jsonSecretFile(payload) {
		payload["content"] = settings.RedactedSensitiveValue
	}
	return nil
}

func refuseJSONPrivateKeyFile(payload map[string]any) error {
	if jsonSecretFile(payload) {
		return config.ErrSecretFileHiddenFromReadOnly
	}
	return nil
}

// refuseJSONSecretConfig refuses a relayed site or stream whose path or
// configuration text marks it as secret. Like jsonSecretFile it does not see
// the references the child's own configuration makes.
func refuseJSONSecretConfig(payload map[string]any) error {
	path, _ := payload["filepath"].(string)
	content, _ := payload["config"].(string)
	if utils.HasLogFileName(path) || config.IsSecretFileContent(path, []byte(content)) {
		return config.ErrSecretFileHiddenFromReadOnly
	}
	return nil
}

// jsonHoldsPrivateKey judges a relayed answer by everything it shows. A
// rendered snippet, for one, is spread over several fields, and its header is
// part of the file as well.
func jsonHoldsPrivateKey(payload map[string]any) (bool, error) {
	encoded, err := json.Marshal(payload)
	if err != nil {
		return false, err
	}
	return config.IsSecretFileContent("", encoded), nil
}

func refuseJSONPrivateKey(payload map[string]any) error {
	secret, err := jsonHoldsPrivateKey(payload)
	if err != nil {
		return err
	}
	if secret {
		return config.ErrSecretFileHiddenFromReadOnly
	}
	return nil
}

// onlySnippetTemplates applies redact to the templates that are a snippet of
// the child. Built-in and plugin templates are no file of its configuration.
func onlySnippetTemplates(redact proxyJSONRedactor) proxyJSONRedactor {
	return func(payload map[string]any) error {
		if payload["origin"] != template.OriginCustom {
			return nil
		}
		return redact(payload)
	}
}

func redactJSONSecretSnippetHeader(payload map[string]any) error {
	secret, err := jsonHoldsPrivateKey(payload)
	if err != nil || !secret {
		return err
	}
	return redactJSONSnippetHeader(payload)
}

// redactJSONSnippetHeader leaves a listed snippet as the local lists show one
// the caller may not read: under its file name, without its header.
func redactJSONSnippetHeader(payload map[string]any) error {
	file, ok := payload["file"].(string)
	if !ok {
		file, _ = payload["filename"].(string)
	}
	payload["name"] = strings.TrimSuffix(file, ".conf")
	payload["author"] = ""
	for _, field := range []string{"name_i18n", "description", "variables"} {
		payload[field] = map[string]any{}
	}
	return nil
}

func refuseJSONUnconfirmedFile(map[string]any) error {
	return ErrProxyNodeCannotWithholdSecretFiles
}

func redactJSONBackupContent(payload map[string]any) error {
	if _, ok := payload["content"]; ok {
		payload["content"] = settings.RedactedSensitiveValue
	}
	return nil
}

// redactJSONURLs hides the credentials of the URLs in fields.
func redactJSONURLs(fields ...string) proxyJSONRedactor {
	return func(payload map[string]any) error {
		for _, field := range fields {
			if rawURL, ok := payload[field].(string); ok {
				payload[field] = internalmcp.RedactAddress(rawURL)
			}
		}
		return nil
	}
}

// redactJSONTexts hides the credentials of the URLs the text in fields quotes.
func redactJSONTexts(payload map[string]any, fields ...string) {
	for _, field := range fields {
		if text, ok := payload[field].(string); ok {
			payload[field] = internalmcp.RedactAddressesInText(text)
		}
	}
}

// redactJSONStatusTexts hides the credentials of the URLs in the status texts of
// an answer, such as the last message of a blocklist source.
func redactJSONStatusTexts(payload map[string]any) error {
	internalmcp.RedactStatusTexts(payload)
	return nil
}

func redactStatusTextMessage(message map[string]any) { internalmcp.RedactStatusTexts(message) }

func redactJSONBackupEndpoint(payload map[string]any) error {
	endpoint, _ := payload["s3_endpoint"].(string)
	lastError, _ := payload["last_backup_error"].(string)
	endpoint, lastError = internalmcp.RedactBackupEndpoint(endpoint, lastError)
	for field, text := range map[string]string{"s3_endpoint": endpoint, "last_backup_error": lastError} {
		if _, ok := payload[field]; ok {
			payload[field] = text
		}
	}
	return nil
}

func redactJSONIngress(payload map[string]any) error {
	internalmcp.RedactIngress(payload)
	return nil
}

func redactJSONSettings(payload map[string]any) error {
	internalmcp.RedactSettings(payload)
	return nil
}

func redactJSONCatalog(payload map[string]any) error {
	internalmcp.RedactCatalog(payload)
	return nil
}
