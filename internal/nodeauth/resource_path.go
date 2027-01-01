package nodeauth

import (
	"context"
	"fmt"
	"strings"

	"github.com/0xJacky/Nginx-UI/internal/helper"
	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/go-resty/resty/v2"
)

// ProxyServiceTokenQuery marks a signed node request that acts on behalf of a
// service token, so the receiving node applies its own service-token rules.
const ProxyServiceTokenQuery = "__nginx_ui_proxy_service_token"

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
// service-token marker when ctx came from a service token caller.
func SendResourceRequestWithContext(ctx context.Context, node *model.Node, method, collection, name, action string, body any) (*resty.Response, error) {
	path, err := ResourcePath(collection, name, action)
	if err != nil {
		return nil, err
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
