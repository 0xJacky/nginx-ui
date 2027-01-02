package nodeauth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/helper"
	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/go-resty/resty/v2"
)

const (
	// ProxyServiceTokenQuery marks a signed node request that acts on behalf of
	// a service token, so the receiving node applies its own service-token rules.
	ProxyServiceTokenQuery = "__nginx_ui_proxy_service_token"

	// ConfigDataDirProtectedHeader confirms that a child node checks
	// service-token configuration writes and activations against its own data
	// directory.
	ConfigDataDirProtectedHeader = "Config-Data-Dir-Protected"

	// ConfigCapabilityPath is a read-only route that changes nothing and answers
	// with ConfigDataDirProtectedHeader when the node supports
	// ProxyServiceTokenQuery for configuration writes.
	ConfigCapabilityPath = "/api/config_base_path"
)

// ErrNodeCannotProtectConfigDataDir is returned when a service-token
// configuration write or sync targets a remote node that has not been upgraded
// to enforce data-directory protection.
var ErrNodeCannotProtectConfigDataDir = errors.New("service tokens can change or activate configuration on this remote node only after the node is upgraded")

// NodeProtectsConfigDataDir probes node's read-only config capability route
// with ProxyServiceTokenQuery and reports whether the node confirmed it checks
// service-token configuration writes against its own data directory.
func NodeProtectsConfigDataDir(ctx context.Context, node *model.Node) (bool, error) {
	client, err := NewHTTPClient(node, 15*time.Second)
	if err != nil {
		return false, err
	}
	target, err := node.GetUrl(ConfigCapabilityPath)
	if err != nil {
		return false, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return false, err
	}
	q := request.URL.Query()
	q.Set(ProxyServiceTokenQuery, "1")
	request.URL.RawQuery = q.Encode()
	response, err := client.Do(request)
	if err != nil {
		return false, err
	}
	defer response.Body.Close()
	values := response.Header.Values(ConfigDataDirProtectedHeader)
	return response.StatusCode == http.StatusOK && len(values) == 1 && strings.Trim(values[0], " \t") == "?1", nil
}

// RequireConfigDataDirProtection probes node when ctx came from a service token
// and fails closed if the node does not confirm support.
func RequireConfigDataDirProtection(ctx context.Context, node *model.Node) error {
	if !internalmcp.IsServiceTokenContext(ctx) {
		return nil
	}
	protects, err := NodeProtectsConfigDataDir(ctx, node)
	if err != nil {
		return err
	}
	if !protects {
		return ErrNodeCannotProtectConfigDataDir
	}
	return nil
}

// resourceNameEscaper escapes the characters that end or change a path
// segment. Every other character is left to net/url, which encodes it the way
// earlier releases did: a reverse proxy that rewrites the path of a node may
// not restore a stricter encoding, and the signature covers the path.
var resourceNameEscaper = strings.NewReplacer("%", "%25", "?", "%3F", "#", "%23")

// CheckResourceName reports an error for the name of a site or stream that a
// node would apply to another one. A name takes one segment of the path, so it
// cannot hold a slash. Nodes since v2.1 decode it until nothing is left
// to decode, so an escape such as "%20" that is part of the name is lost,
// however often it is escaped here.
func CheckResourceName(name string) error {
	if name == "" || strings.Contains(name, "/") {
		return fmt.Errorf("the name %q cannot be sent to a node: it must not be empty or contain a slash", name)
	}
	if read := helper.UnescapeURL(name); read != name {
		return fmt.Errorf("the name %q cannot be sent to a node: the node would read it as %q", name, read)
	}
	return nil
}

// ResourcePath returns the API path of the site or stream called name, or of
// an action on it. The collection is "sites" or "streams", and an empty action
// addresses the resource itself.
func ResourcePath(collection, name, action string) (string, error) {
	if err := CheckResourceName(name); err != nil {
		return "", err
	}
	path := "/api/" + collection + "/" + resourceNameEscaper.Replace(name)
	if action != "" {
		path += "/" + action
	}
	return path, nil
}

// SendResourceRequest sends a request for a site or stream to a node, see
// ResourcePath. A nil body sends none.
func SendResourceRequest(node *model.Node, method, collection, name, action string, body any) (*resty.Response, error) {
	return SendResourceRequestWithContext(context.Background(), node, method, collection, name, action, body)
}

// SendResourceRequestWithContext is SendResourceRequest that propagates the
// service-token marker when ctx came from a service token caller, and refuses
// older nodes that do not confirm data-directory protection.
func SendResourceRequestWithContext(ctx context.Context, node *model.Node, method, collection, name, action string, body any) (*resty.Response, error) {
	path, err := ResourcePath(collection, name, action)
	if err != nil {
		return nil, err
	}
	if internalmcp.IsServiceTokenContext(ctx) {
		if err := RequireConfigDataDirProtection(ctx, node); err != nil {
			return nil, err
		}
	}
	request := NewRestyClient(node).SetBaseURL(node.URL).R()
	if internalmcp.IsServiceTokenContext(ctx) {
		request.SetQueryParam(ProxyServiceTokenQuery, "1")
	}
	if body != nil {
		request.SetBody(body)
	}
	return request.Execute(method, path)
}
