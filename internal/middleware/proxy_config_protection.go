package middleware

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"github.com/0xJacky/Nginx-UI/internal/config"
	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/internal/nodeauth"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/uozi-tech/cosy/logger"
)

// configDataDirProtectedHeader confirms that a child node checks service-token
// configuration writes and activations against its own Nginx UI data directory.
const configDataDirProtectedHeader = nodeauth.ConfigDataDirProtectedHeader

// dataFilesWithheldHeader confirms that a child node withheld its own Nginx UI
// data files from a relayed service-token read.
const dataFilesWithheldHeader = "Data-Files-Withheld"

// configCapabilityPath is a read-only route that changes nothing and answers
// with configDataDirProtectedHeader when the node supports proxyServiceTokenQuery
// for configuration writes.
const configCapabilityPath = nodeauth.ConfigCapabilityPath

// proxyConfigWriteRoutes lists every relayed route through which a service
// token can write or activate Nginx configuration on a child node.
var proxyConfigWriteRoutes = map[string]struct{}{
	http.MethodPost + " /api/configs":                 {},
	http.MethodPost + " /api/config":                  {},
	http.MethodPost + " /api/config_rename":           {},
	http.MethodPost + " /api/config_sync_batch":       {},
	http.MethodPost + " /api/config_sync_directory":   {},
	http.MethodPost + " /api/sites/:name":             {},
	http.MethodPost + " /api/sites/:name/enable":      {},
	http.MethodPost + " /api/sites/:name/disable":     {},
	http.MethodPost + " /api/sites/batch/enable":      {},
	http.MethodPost + " /api/sites/batch/disable":     {},
	http.MethodPost + " /api/sites/:name/rename":      {},
	http.MethodPost + " /api/sites/:name/duplicate":   {},
	http.MethodPost + " /api/sites/:name/maintenance": {},
	http.MethodPost + " /api/sites/batch/maintenance": {},
	http.MethodGet + " /api/sites/:name/https":        {},
	http.MethodPost + " /api/streams/:name":           {},
	http.MethodPost + " /api/streams/:name/enable":    {},
	http.MethodPost + " /api/streams/:name/rename":    {},
	http.MethodPost + " /api/streams/:name/duplicate": {},
	http.MethodPost + " /api/snippets":                {},
	http.MethodPost + " /api/snippets/:file":          {},
	http.MethodPost + " /api/snippet_sync":            {},
	http.MethodPost + " /api/nodes/sync":              {},
	http.MethodPost + " /api/namespaces/:id/sync":     {},
}

// proxyConfigReadRoutes lists the relayed configuration read routes that must
// withhold Nginx UI's own data files from every service token (including
// api:write).
var proxyConfigReadRoutes = map[string]struct{}{
	"/api/config":                {},
	"/api/configs":               {},
	"/api/config_histories":      {},
	"/api/sites":                 {},
	"/api/sites/:name":           {},
	"/api/streams":               {},
	"/api/streams/:name":         {},
	"/api/snippets":              {},
	"/api/snippets/:file":        {},
	"/api/templates/blocks":      {},
	"/api/templates/block/:name": {},
	"/api/nginx_log":             {},
	"/api/nginx_log/page":        {},
}

// ConfirmDataDirProtected marks a capability-probe response when the request
// carries the relayed service-token marker.
func ConfirmDataDirProtected(c *gin.Context) {
	if actsForServiceToken(c) {
		c.Header(configDataDirProtectedHeader, "?1")
	}
}

// WithholdDataFiles reports whether a configuration read must withhold Nginx UI
// data files from its caller: any service token calling this node, or a
// controller relaying the request of one. In the relayed case it also confirms
// to the controller that this node applied the rule.
func WithholdDataFiles(c *gin.Context) bool {
	if internalmcp.IsServiceTokenRequest(c) {
		return true
	}
	if _, isNode := c.Get(nodeauth.GinPrincipalKey); !isNode ||
		!c.Request.URL.Query().Has(proxyServiceTokenQuery) {
		return false
	}
	c.Header(dataFilesWithheldHeader, "?1")
	return true
}

// DataFilesWithheldResponseHeader returns the response header needed for a
// WebSocket upgrade to confirm Data-Files-Withheld to a relaying controller.
func DataFilesWithheldResponseHeader(c *gin.Context) http.Header {
	if value := c.Writer.Header().Get(dataFilesWithheldHeader); value != "" {
		return http.Header{dataFilesWithheldHeader: {value}}
	}
	return nil
}

func isProxyConfigReadRoute(route string) bool {
	_, ok := proxyConfigReadRoutes[route]
	return ok
}

func isProxyDataFileResponseRoute(route string) bool {
	switch route {
	case "/api/config", "/api/config_histories", "/api/sites/:name", "/api/streams/:name",
		"/api/snippets", "/api/snippets/:file", "/api/templates/blocks", "/api/templates/block/:name",
		"/api/nginx_log", "/api/nginx_log/page":
		return true
	default:
		return false
	}
}

func takeDataFilesWithheld(response *http.Response) bool {
	values := response.Header.Values(dataFilesWithheldHeader)
	response.Header.Del(dataFilesWithheldHeader)
	return len(values) == 1 && strings.Trim(values[0], " \t") == "?1"
}

func relayChildDataFileRefusal(response *http.Response, route string, upstreamStatus int, childWithheld bool) {
	if !isProxyConfigReadRoute(route) || !childWithheld || upstreamStatus != http.StatusForbidden {
		return
	}
	response.StatusCode = http.StatusForbidden
	response.Status = strconv.Itoa(http.StatusForbidden) + " " + http.StatusText(http.StatusForbidden)
	response.Header.Del(proxyUpstreamStatusHeader)
}

func refuseConfigWriteRelay(c *gin.Context, node *model.Node) bool {
	protects, err := nodeProtectsConfigDataDir(c.Request.Context(), node)
	if err != nil {
		logger.Error(err)
		c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"message": err.Error()})
		return true
	}
	if !protects {
		logger.GetLogger().Warnw("Refusing to relay a configuration write of a service token to an older node",
			"node_id", node.ID, "method", c.Request.Method, "route", proxyRoute(c.FullPath()))
		c.AbortWithStatusJSON(http.StatusForbidden, ErrProxyNodeCannotProtectDataDir)
		return true
	}
	return false
}

func nodeProtectsConfigDataDir(ctx context.Context, node *model.Node) (bool, error) {
	return nodeauth.NodeProtectsConfigDataDir(ctx, node)
}

// redactServiceTokenDataFilesProxyResponse is the fallback redaction for a
// child node that predates Data-Files-Withheld when an api:write service token
// reads configuration or history through the proxy.
func redactServiceTokenDataFilesProxyResponse(response *http.Response, route string) error {
	if !isProxyConfigReadRoute(route) {
		return nil
	}
	if _, searchesContent := readOnlyServiceTokenSearchedLists[route]; searchesContent &&
		proxyRequestSearches(response.Request) {
		return refuseProxyResponse(response, route, ErrProxyNodeCannotWithholdSecretFiles)
	}
	var redact proxyJSONRedactor
	switch route {
	case "/api/config", "/api/sites/:name", "/api/streams/:name", snippetProxyRoute,
		"/api/nginx_log", "/api/nginx_log/page":
		redact = refuseDataFilePayload
	case templateBlockProxyRoute:
		redact = onlySnippetTemplates(refuseDataFilePayload)
	case "/api/snippets":
		redact = redactJSONListItems(redactJSONDataFileSnippetHeader)
	case "/api/templates/blocks":
		redact = redactJSONListItems(onlySnippetTemplates(redactJSONDataFileSnippetHeader))
	case "/api/config_histories":
		redact = redactDataFileHistoryPayload
	default:
		return nil
	}
	return rewriteProxyJSONResponse(response, route, redact)
}

var checkInstallationDataFile = config.IsInstallationDataFile

func refuseDataFilePayload(payload map[string]any) error {
	path, _ := payload["file_path"].(string)
	if path == "" {
		path, _ = payload["filepath"].(string)
	}
	if path == "" {
		path, _ = payload["path"].(string)
	}
	if path == "" {
		path, _ = payload["file"].(string)
	}
	if path == "" {
		path, _ = payload["filename"].(string)
	}
	if path == "" {
		path, _ = payload["name"].(string)
	}
	if checkInstallationDataFile(path, nil) {
		return config.ErrDataFileHiddenFromServiceToken
	}
	if payloadContainsInstallationData(payload) {
		return config.ErrDataFileHiddenFromServiceToken
	}
	return nil
}

func payloadContainsInstallationData(value any) bool {
	switch v := value.(type) {
	case string:
		return v != "" && checkInstallationDataFile("", []byte(v))
	case map[string]any:
		for _, item := range v {
			if payloadContainsInstallationData(item) {
				return true
			}
		}
	case []any:
		for _, item := range v {
			if payloadContainsInstallationData(item) {
				return true
			}
		}
	}
	return false
}

func redactJSONDataFileSnippetHeader(payload map[string]any) error {
	if refuseDataFilePayload(payload) == nil {
		return nil
	}
	return redactJSONSnippetHeader(payload)
}

func redactDataFileHistoryPayload(payload map[string]any) error {
	data, ok := payload["data"].([]any)
	if !ok {
		return nil
	}
	for _, item := range data {
		record, ok := item.(map[string]any)
		if !ok {
			continue
		}
		path, _ := record["filepath"].(string)
		content, _ := record["content"].(string)
		if config.IsInstallationDataFile(path, []byte(content)) {
			record["content"] = settings.RedactedSensitiveValue
		}
	}
	return nil
}
