package middleware

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
)

const (
	marketplaceProxyRoute       = "/api/plugins/marketplace"
	marketplacePluginProxyRoute = "/api/plugins/marketplace/:id"
	pluginListProxyRoute        = "/api/plugins"
	pluginUpdatesProxyRoute     = "/api/plugins/updates"
)

// answersBareList reports whether the answer of a route is a list instead of an
// object that holds one.
func answersBareList(route string) bool {
	return route == pluginListProxyRoute || route == pluginUpdatesProxyRoute
}

type proxyCatalogSourceKey struct{}

// takeProxyCatalogSource removes the catalog a read-only caller selects from a
// request to a child. The caller names it as this controller showed it, which
// the child does not know, see internalmcp.CatalogSourceView. The controller
// selects from the answer instead. One plugin is offered by one catalog only,
// so the answer for a plugin is the same without the parameter.
func takeProxyCatalogSource(request *http.Request, route string, readOnly bool) {
	if !readOnly || route != marketplaceProxyRoute && route != marketplacePluginProxyRoute {
		return
	}
	values := request.URL.Query()
	source := values.Get("source")
	values.Del("source")
	request.URL.RawQuery = values.Encode()
	*request = *request.WithContext(context.WithValue(request.Context(), proxyCatalogSourceKey{}, source))
}

// selectProxyCatalogSource keeps the plugins of the catalog the caller asked
// for in a redacted catalog answer.
func selectProxyCatalogSource(payload map[string]any, route string, request *http.Request) {
	if route != marketplaceProxyRoute || request == nil {
		return
	}
	source, _ := request.Context().Value(proxyCatalogSourceKey{}).(string)
	plugins, ok := payload["plugins"].([]any)
	if source == "" || !ok {
		return
	}
	selected := make([]any, 0, len(plugins))
	for _, item := range plugins {
		if entry, ok := item.(map[string]any); ok && entry["source"] == source {
			selected = append(selected, entry)
		}
	}
	payload["plugins"] = selected
}

// readOnlyServiceTokenErrorRoutes are the routes whose errors can quote an
// address of the child's settings: that of a catalog that does not answer, or
// that of a proxy that does not parse.
var readOnlyServiceTokenErrorRoutes = map[string]struct{}{
	marketplaceProxyRoute:       {},
	marketplacePluginProxyRoute: {},
	pluginUpdatesProxyRoute:     {},
	"/api/upgrade/release":      {},
}

// redactProxyError hides the addresses in an error of a child. An encoded
// answer cannot be checked and is refused.
func redactProxyError(response *http.Response, route string) error {
	if _, listed := readOnlyServiceTokenErrorRoutes[route]; !listed {
		return nil
	}
	if response.Body == nil {
		return nil
	}
	if isContentEncoded(response) {
		return fmt.Errorf("redact service token response for %s: the error is encoded", route)
	}
	body, err := readProxyResponseBody(response, route)
	if err != nil {
		return err
	}
	var payload any
	if err := json.Unmarshal(body, &payload); err == nil {
		if text, ok := payload.(string); ok {
			payload = internalmcp.RedactAddressesInText(text)
		}
		internalmcp.RedactErrorAnswer(payload)
		return writeProxyJSONResponse(response, route, payload)
	}
	text := internalmcp.RedactAddressesInText(string(body))
	response.Body = io.NopCloser(strings.NewReader(text))
	response.ContentLength = int64(len(text))
	response.Header.Set("Content-Length", strconv.Itoa(len(text)))
	response.Header.Del("ETag")
	return nil
}
