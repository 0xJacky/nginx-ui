package middleware

// ProxyServiceTokenRedactedRoutes reports the routes whose child node
// responses the node proxies rewrite or refuse for service tokens: those
// redacted for every service token, those redacted or refused for read-only
// tokens, including the searched lists refused from a child that cannot
// withhold its secret files, and the WebSocket feeds refused to or redacted
// for read-only tokens.
func ProxyServiceTokenRedactedRoutes() (allTokens, readOnly, refusedFeeds map[string]bool) {
	allTokens, readOnly, refusedFeeds = map[string]bool{}, map[string]bool{}, map[string]bool{}
	for route := range serviceTokenRedactedResponseFields {
		allTokens[route] = true
	}
	for route := range serviceTokenProxyRedactions {
		allTokens[route] = true
	}
	for route := range readOnlyServiceTokenProxyRedactions {
		readOnly[route] = true
	}
	for route := range readOnlyServiceTokenSearchedLists {
		readOnly[route] = true
	}
	for route := range readOnlyServiceTokenRefusedRequests {
		readOnly[route] = true
	}
	for route := range readOnlyServiceTokenRedactedProxyWebSockets {
		refusedFeeds[route] = true
	}
	for route := range readOnlyServiceTokenRefusedProxyWebSockets {
		refusedFeeds[route] = true
	}
	return allTokens, readOnly, refusedFeeds
}

// ProxyReadOnlyServiceTokenQuery lets tests stand in for a child node that
// predates the secret file exchange by dropping the controller's marker.
const ProxyReadOnlyServiceTokenQuery = proxyReadOnlyServiceTokenQuery

// SecretFilesWithheldHeader lets tests stand in for a child node that confirms,
// or does not confirm, that it withheld its secret files.
const SecretFilesWithheldHeader = secretFilesWithheldHeader

// ResetRegisteredRoutes forgets the routes of UseRegisteredRoutes.
func ResetRegisteredRoutes() { registeredRoutes.Store(nil) }
