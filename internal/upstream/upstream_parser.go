package upstream

import (
	"net/url"
	"regexp"
	"strings"

	"github.com/0xJacky/Nginx-UI/settings"
)

// ProxyTarget represents a proxy destination
type ProxyTarget struct {
	Host       string `json:"host"`
	Port       string `json:"port"`
	Type       string `json:"type"`             // "proxy_pass", "grpc_pass" or "upstream"
	Scheme     string `json:"scheme,omitempty"` // Transport scheme when it is explicit in the pass directive
	Resolver   string `json:"resolver"`         // DNS resolver address (e.g., "127.0.0.1:8600")
	IsConsul   bool   `json:"is_consul"`        // Whether this is a consul service discovery target
	ServiceURL string `json:"service_url"`      // Full service URL for consul (e.g., "service.consul service=redacted-net resolve")
}

// TheUpstreamContext contains upstream-level configuration
type TheUpstreamContext struct {
	Name     string
	Resolver string
}

// ParseResult contains the results of parsing nginx configuration
type ParseResult struct {
	ProxyTargets []ProxyTarget
	Upstreams    map[string][]ProxyTarget // upstream name -> servers
}

// ParseProxyTargetsFromRawContent parses proxy targets from raw nginx configuration content
func ParseProxyTargetsFromRawContent(content string) []ProxyTarget {
	result := ParseProxyTargetsAndUpstreamsFromRawContent(content)
	return result.ProxyTargets
}

// ParseProxyTargetsAndUpstreamsFromRawContent parses both proxy targets and upstream definitions from raw nginx configuration content
func ParseProxyTargetsAndUpstreamsFromRawContent(content string) *ParseResult {
	var targets []ProxyTarget
	upstreams := make(map[string][]ProxyTarget)
	upstreamSchemes := make(map[string]string)

	// The patterns below read one directive per line, so put every directive on
	// its own line first ("location / { proxy_pass http://app; }" is valid nginx).
	content = splitDirectives(content)

	// First, collect all upstream names and their contexts
	// Also collect literal variable assignments from `set $var value;`
	upstreamNames := make(map[string]bool)
	upstreamContexts := make(map[string]*TheUpstreamContext)
	upstreamRegex := regexp.MustCompile(`(?s)upstream\s+([^\s]+)\s*\{([^}]+)\}`)
	upstreamMatches := upstreamRegex.FindAllStringSubmatch(content, -1)

	// Parse upstream blocks and collect upstream names
	for _, match := range upstreamMatches {
		if len(match) >= 3 {
			upstreamName := match[1]
			upstreamNames[upstreamName] = true
			upstreamContent := match[2]

			// Create upstream context
			ctx := &TheUpstreamContext{
				Name: upstreamName,
			}

			// Extract resolver information from upstream block
			resolverRegex := regexp.MustCompile(`(?m)^\s*resolver\s+([^;]+);`)
			if resolverMatch := resolverRegex.FindStringSubmatch(upstreamContent); len(resolverMatch) >= 2 {
				// Parse resolver directive (e.g., "127.0.0.1:8600 valid=5s ipv6=off")
				resolverParts := strings.Fields(resolverMatch[1])
				if len(resolverParts) > 0 {
					ctx.Resolver = resolverParts[0] // Take the first part as resolver address
				}
			}

			upstreamContexts[upstreamName] = ctx

			serverRegex := regexp.MustCompile(`(?m)^\s*server\s+([^;]+);`)
			serverMatches := serverRegex.FindAllStringSubmatch(upstreamContent, -1)

			var upstreamServers []ProxyTarget
			for _, serverMatch := range serverMatches {
				if len(serverMatch) >= 2 {
					target := parseServerAddress(strings.TrimSpace(serverMatch[1]), "upstream", ctx)
					if target.Host != "" {
						targets = append(targets, target)
						upstreamServers = append(upstreamServers, target)
					}
				}
			}

			// Store upstream definition
			if len(upstreamServers) > 0 {
				upstreams[upstreamName] = upstreamServers
			}
		}
	}

	// Collect simple literal variables defined via `set $var value;`
	// Only variables with literal values (no nginx variables inside) are recorded.
	variableValues := extractLiteralSetVariables(content)

	// Parse proxy_pass directives, but skip upstream references
	proxyPassRegex := regexp.MustCompile(`(?m)^\s*proxy_pass\s+([^;]+);`)
	proxyMatches := proxyPassRegex.FindAllStringSubmatch(content, -1)

	for _, match := range proxyMatches {
		if len(match) >= 2 {
			rawValue := strings.TrimSpace(match[1])

			// If the value is a single variable like `$target`, try to resolve it from `set $target ...;`
			if resolved, ok := resolveSingleVariable(rawValue, variableValues); ok {
				rawValue = resolved
			}

			proxyPassURL := rawValue
			// Skip if this proxy_pass references an upstream
			if !isUpstreamReference(proxyPassURL, upstreamNames) {
				target := parseProxyPassURL(proxyPassURL, "proxy_pass")
				if target.Host != "" {
					targets = append(targets, target)
				}
			} else if target := parseProxyPassURL(proxyPassURL, "proxy_pass"); target.Host != "" {
				upstreamSchemes[target.Host] = mergeProbeScheme(upstreamSchemes[target.Host], target.Scheme)
			}
		}
	}

	// Parse grpc_pass directives, but skip upstream references
	grpcPassRegex := regexp.MustCompile(`(?m)^\s*grpc_pass\s+([^;]+);`)
	grpcMatches := grpcPassRegex.FindAllStringSubmatch(content, -1)

	for _, match := range grpcMatches {
		if len(match) >= 2 {
			rawValue := strings.TrimSpace(match[1])

			// If the value is a single variable like `$target`, try to resolve it from `set $target ...;`
			if resolved, ok := resolveSingleVariable(rawValue, variableValues); ok {
				rawValue = resolved
			}

			grpcPassURL := rawValue
			// Skip if this grpc_pass references an upstream
			if !isUpstreamReference(grpcPassURL, upstreamNames) {
				target := parseProxyPassURL(grpcPassURL, "grpc_pass")
				if target.Host != "" {
					targets = append(targets, target)
				}
			} else if target := parseProxyPassURL(grpcPassURL, "grpc_pass"); target.Host != "" {
				upstreamSchemes[target.Host] = mergeProbeScheme(upstreamSchemes[target.Host], target.Scheme)
			}
		}
	}

	serverSchemes := make(map[string]string)
	for passHost, scheme := range upstreamSchemes {
		upstreamName, exists := findUpstreamName(upstreams, passHost)
		if !exists {
			continue
		}
		servers := upstreams[upstreamName]
		for i := range servers {
			servers[i].Scheme = mergeProbeScheme(servers[i].Scheme, scheme)
			socket := formatSocketAddress(servers[i].Host, servers[i].Port)
			serverSchemes[socket] = mergeProbeScheme(serverSchemes[socket], scheme)
		}
		upstreams[upstreamName] = servers
	}

	for i := range targets {
		if targets[i].Type != "upstream" {
			continue
		}
		socket := formatSocketAddress(targets[i].Host, targets[i].Port)
		targets[i].Scheme = mergeProbeScheme(targets[i].Scheme, serverSchemes[socket])
	}

	return &ParseResult{
		ProxyTargets: deduplicateTargets(targets),
		Upstreams:    upstreams,
	}
}

// parseProxyPassURL parses a proxy_pass or grpc_pass URL and extracts host and port
func parseProxyPassURL(passURL, passType string) ProxyTarget {
	passURL = strings.TrimSpace(passURL)

	// Skip URLs that contain Nginx variables
	if strings.Contains(passURL, "$") {
		return ProxyTarget{}
	}

	// Handle HTTP/HTTPS/gRPC URLs (e.g., "http://backend", "grpc://backend")
	if strings.HasPrefix(passURL, "http://") || strings.HasPrefix(passURL, "https://") || strings.HasPrefix(passURL, "grpc://") || strings.HasPrefix(passURL, "grpcs://") {
		// nginx ends an inline socket path at the next colon ("http://unix:/run/app.sock:/uri"),
		// and url.Parse would read it as host "unix" on the default port.
		_, rest, _ := strings.Cut(passURL, "://")
		if path, ok := strings.CutPrefix(rest, "unix:"); ok {
			path, _, _ = strings.Cut(path, ":")
			if path == "" {
				return ProxyTarget{}
			}
			target := parseAddressOnly("unix:" + path)
			target.Type = passType
			return target
		}

		if parsedURL, err := url.Parse(passURL); err == nil {
			host := parsedURL.Hostname()
			port := parsedURL.Port()

			// Set default ports if not specified
			if port == "" {
				switch parsedURL.Scheme {
				case "https":
					port = "443"
				case "grpcs":
					port = "443"
				case "grpc":
					port = "80"
				default: // http
					port = "80"
				}
			}

			// Skip if this is the HTTP challenge port used by Let's Encrypt
			if host == "127.0.0.1" && port == settings.CertSettings.HTTPChallengePort {
				return ProxyTarget{}
			}

			return ProxyTarget{
				Host:   host,
				Port:   port,
				Type:   passType,
				Scheme: parsedURL.Scheme,
			}
		}
	}

	// Handle direct address format for stream module (e.g., "127.0.0.1:8080", "backend.example.com:12345")
	// This is used in stream configurations where proxy_pass/grpc_pass doesn't require a protocol
	if !strings.Contains(passURL, "://") {
		target := parseServerAddress(passURL, passType, nil) // No upstream context for this function

		// Skip if this is the HTTP challenge port used by Let's Encrypt
		if target.Host == "127.0.0.1" && target.Port == settings.CertSettings.HTTPChallengePort {
			return ProxyTarget{}
		}

		return target
	}

	return ProxyTarget{}
}

// SocketAddress returns the key the availability results use for an upstream
// `server` directive. server is what follows `server` as written: the address
// alone or followed by its parameters, for example "web.internal",
// "10.0.0.1:8080 weight=2" or "[::1]". It goes through the same parsing the
// config scanner registers targets with, so a server without a port gets the
// port 80 the checker probes ("web.internal" -> "web.internal:80", "[::1]" ->
// "[::1]:80"), a unix socket keeps its spelling ("unix:/run/app.sock") and a
// service discovery entry gets its dynamic key. It returns "" for a server
// the scanner never registers, such as one built from nginx variables.
func SocketAddress(server string) string {
	target := parseServerAddress(server, "upstream", nil)
	if target.Host == "" {
		return ""
	}
	return formatSocketAddress(target.Host, target.Port)
}

// parseServerAddress parses upstream server address with upstream context
func parseServerAddress(serverAddr string, targetType string, ctx *TheUpstreamContext) ProxyTarget {
	serverAddr = strings.TrimSpace(serverAddr)

	// Remove additional parameters (weight, max_fails, etc.)
	parts := strings.Fields(serverAddr)
	if len(parts) == 0 {
		return ProxyTarget{}
	}

	addr := parts[0]
	target := ProxyTarget{
		Type: targetType,
	}

	// Add resolver information from upstream context
	if ctx != nil && ctx.Resolver != "" {
		target.Resolver = ctx.Resolver
	}

	// Check if the address contains Nginx variables - skip if it does
	if strings.Contains(addr, "$") {
		return ProxyTarget{}
	}

	// Check for consul service discovery patterns
	if isConsulServiceDiscovery(serverAddr) {
		target.IsConsul = true
		target.ServiceURL = serverAddr

		// Extract consul DNS host (e.g., "service.consul")
		if strings.Contains(addr, "service.consul") {
			target.Host = "service.consul"
			// For consul service discovery, we use a placeholder port since the actual port is dynamic
			target.Port = "dynamic"
		} else {
			// Fallback to regular parsing
			parsed := parseAddressOnly(addr)
			target.Host = parsed.Host
			target.Port = parsed.Port
		}

		return target
	}

	// Regular address parsing
	parsed := parseAddressOnly(addr)
	target.Host = parsed.Host
	target.Port = parsed.Port

	// Skip if this is the HTTP challenge port used by Let's Encrypt
	if target.Host == "127.0.0.1" && target.Port == settings.CertSettings.HTTPChallengePort {
		return ProxyTarget{}
	}

	return target
}

// isConsulServiceDiscovery checks if the server address is a dynamic service discovery configuration
// This includes both Consul and standard nginx service= configurations
func isConsulServiceDiscovery(serverAddr string) bool {
	// Standard nginx service= format: "hostname service=name resolve"
	if strings.Contains(serverAddr, "service=") && strings.Contains(serverAddr, "resolve") {
		return true
	}
	// Legacy consul format: "service.consul service=name resolve"
	return strings.Contains(serverAddr, "service.consul") &&
		(strings.Contains(serverAddr, "service=") || strings.Contains(serverAddr, "resolve"))
}

// parseAddressOnly parses just the address portion without consul-specific logic
// Supports both IPv4 and IPv6 addresses
func parseAddressOnly(addr string) ProxyTarget {
	// Handle IPv6 addresses with brackets
	if strings.HasPrefix(addr, "[") {
		// IPv6 format: [::1]:8080 or [2001:db8::1]:8080
		if idx := strings.LastIndex(addr, "]:"); idx != -1 {
			host := addr[1:idx]
			port := addr[idx+2:]
			return ProxyTarget{
				Host: host,
				Port: port,
			}
		}
		// IPv6 without port: [::1] or [2001:db8::1]
		host := strings.Trim(addr, "[]")
		return ProxyTarget{
			Host: host,
			Port: "80",
		}
	}

	// Check if this might be an IPv6 address without brackets
	// IPv6 addresses contain multiple colons
	colonCount := strings.Count(addr, ":")
	if colonCount > 1 {
		// This is likely an IPv6 address without brackets and without port
		// e.g., ::1, 2001:db8::1, fe80::1%eth0
		return ProxyTarget{
			Host: addr,
			Port: "80",
		}
	}

	// Handle IPv4 addresses and hostnames with port
	if strings.Contains(addr, ":") {
		parts := strings.Split(addr, ":")
		if len(parts) == 2 {
			return ProxyTarget{
				Host: parts[0],
				Port: parts[1],
			}
		}
	}

	// No port specified, use default
	return ProxyTarget{
		Host: addr,
		Port: "80",
	}
}

// deduplicateTargets removes duplicate proxy targets
func deduplicateTargets(targets []ProxyTarget) []ProxyTarget {
	seen := make(map[string]int)
	var result []ProxyTarget

	for _, target := range targets {
		// Create a unique key that includes resolver and consul information
		// Use formatSocketAddress for proper IPv6 handling in the key
		socketAddr := formatSocketAddress(target.Host, target.Port)
		key := socketAddr + ":" + target.Type + ":" + target.Resolver
		if target.IsConsul {
			key += ":consul:" + target.ServiceURL
		}

		if index, exists := seen[key]; exists {
			result[index].Scheme = mergeProbeScheme(result[index].Scheme, target.Scheme)
			continue
		}

		seen[key] = len(result)
		result = append(result, target)
	}

	return result
}

func mergeProbeScheme(current, candidate string) string {
	if isTLSProbeScheme(candidate) {
		return candidate
	}
	if current != "" {
		return current
	}
	return candidate
}

func isTLSProbeScheme(scheme string) bool {
	return scheme == "https" || scheme == "grpcs"
}

// hasUpstreamName reports whether name is one of the upstream names. nginx
// compares them without regard to case (ngx_http_upstream_add), so
// "proxy_pass http://Backend" uses the upstream declared as "backend".
func hasUpstreamName(names map[string]bool, name string) bool {
	if names[name] {
		return true
	}
	for candidate := range names {
		if strings.EqualFold(candidate, name) {
			return true
		}
	}
	return false
}

// findUpstreamName returns the name an upstream was declared with that nginx
// treats as name, comparing without regard to case like hasUpstreamName.
func findUpstreamName(upstreams map[string][]ProxyTarget, name string) (string, bool) {
	if _, ok := upstreams[name]; ok {
		return name, true
	}
	for candidate := range upstreams {
		if strings.EqualFold(candidate, name) {
			return candidate, true
		}
	}
	return "", false
}

// isUpstreamReference checks if a proxy_pass or grpc_pass URL references an upstream block
func isUpstreamReference(passURL string, upstreamNames map[string]bool) bool {
	passURL = strings.TrimSpace(passURL)

	// For HTTP/HTTPS/gRPC URLs, parse the URL to extract the hostname
	if strings.HasPrefix(passURL, "http://") || strings.HasPrefix(passURL, "https://") || strings.HasPrefix(passURL, "grpc://") || strings.HasPrefix(passURL, "grpcs://") {
		// Handle URLs with nginx variables (e.g., "https://myUpStr$request_uri")
		// Extract the scheme and hostname part before any nginx variables
		schemeAndHost := passURL
		if dollarIndex := strings.Index(passURL, "$"); dollarIndex != -1 {
			schemeAndHost = passURL[:dollarIndex]
		}

		// Try to parse the URL, if it fails, try manual extraction
		if parsedURL, err := url.Parse(schemeAndHost); err == nil {
			hostname := parsedURL.Hostname()
			// Check if the hostname matches any upstream name
			return hasUpstreamName(upstreamNames, hostname)
		} else {
			// Fallback: manually extract hostname for URLs with variables
			// Remove scheme prefix
			withoutScheme := passURL
			if strings.HasPrefix(passURL, "https://") {
				withoutScheme = strings.TrimPrefix(passURL, "https://")
			} else if strings.HasPrefix(passURL, "http://") {
				withoutScheme = strings.TrimPrefix(passURL, "http://")
			} else if strings.HasPrefix(passURL, "grpc://") {
				withoutScheme = strings.TrimPrefix(passURL, "grpc://")
			} else if strings.HasPrefix(passURL, "grpcs://") {
				withoutScheme = strings.TrimPrefix(passURL, "grpcs://")
			}

			// Extract hostname before any path, port, or variable
			hostname := withoutScheme
			if slashIndex := strings.Index(hostname, "/"); slashIndex != -1 {
				hostname = hostname[:slashIndex]
			}
			if colonIndex := strings.Index(hostname, ":"); colonIndex != -1 {
				hostname = hostname[:colonIndex]
			}
			if dollarIndex := strings.Index(hostname, "$"); dollarIndex != -1 {
				hostname = hostname[:dollarIndex]
			}

			return hasUpstreamName(upstreamNames, hostname)
		}
	}

	// For stream module, proxy_pass/grpc_pass can directly reference upstream name without protocol
	// Check if the pass value directly matches an upstream name
	if !strings.Contains(passURL, "://") && !strings.Contains(passURL, ":") {
		return hasUpstreamName(upstreamNames, passURL)
	}

	return false
}

// splitDirectives drops nginx comments and starts a new line after every ";",
// "{" and "}", so each directive starts its own line. Like nginx, it reads "#"
// as a comment only where a token starts and outside quotes, so "a#b" and
// "\"#\"" are kept. Quoted text and "${name}" are copied as they are.
func splitDirectives(content string) string {
	var b strings.Builder
	b.Grow(len(content))
	var quote byte
	tokenStart := true
	for i := 0; i < len(content); i++ {
		c := content[i]
		if quote != 0 {
			b.WriteByte(c)
			if c == '\\' && i+1 < len(content) {
				i++
				b.WriteByte(content[i])
			} else if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '#':
			if tokenStart {
				for i+1 < len(content) && content[i+1] != '\n' {
					i++
				}
				continue
			}
		case '"', '\'':
			if tokenStart {
				quote = c
			}
		case '\\':
			b.WriteByte(c)
			if i+1 < len(content) {
				i++
				b.WriteByte(content[i])
			}
			tokenStart = false
			continue
		}
		b.WriteByte(c)
		switch {
		// "${name}" is a variable, not a block.
		case c == '{' && i > 0 && content[i-1] == '$':
			tokenStart = false
		// Inside a token, "}" is a plain character, as in nginx.
		case c == ';' || c == '{' || (c == '}' && tokenStart):
			b.WriteByte('\n')
			tokenStart = true
		case c == ' ' || c == '\t' || c == '\r' || c == '\n':
			tokenStart = true
		default:
			tokenStart = false
		}
	}
	return b.String()
}

// extractLiteralSetVariables parses `set $var value;` directives from the entire content and
// returns a map of variable name to its literal value. Values containing nginx variables are ignored.
func extractLiteralSetVariables(content string) map[string]string {
	result := make(map[string]string)

	// Capture variable name and raw value (without trailing semicolon)
	setRegex := regexp.MustCompile(`(?m)^\s*set\s+\$([A-Za-z0-9_]+)\s+([^;]+);`)
	matches := setRegex.FindAllStringSubmatch(content, -1)
	for _, m := range matches {
		if len(m) < 3 {
			continue
		}
		name := m[1]
		value := strings.TrimSpace(m[2])

		// Remove surrounding quotes if any
		if len(value) >= 2 {
			if (strings.HasPrefix(value, `"`) && strings.HasSuffix(value, `"`)) ||
				(strings.HasPrefix(value, `'`) && strings.HasSuffix(value, `'`)) {
				value = strings.Trim(value, `"'`)
			}
		}

		// Ignore values containing nginx variables unless it is a single variable reference
		if strings.Contains(value, "$") {
			// Support simple indirection: set $a $b;
			if resolved, ok := resolveSingleVariable(value, result); ok {
				result[name] = resolved
			}
			continue
		}

		// Record literal value
		result[name] = value
	}
	return result
}

// resolveSingleVariable resolves an expression that is exactly a single variable like `$target`
// using the provided map. Returns (resolvedValue, true) if resolvable; otherwise ("", false).
func resolveSingleVariable(expr string, variables map[string]string) (string, bool) {
	expr = strings.TrimSpace(expr)
	// Match exactly `$varName` with optional surrounding spaces
	varOnlyRegex := regexp.MustCompile(`^\$([A-Za-z0-9_]+)$`)
	sub := varOnlyRegex.FindStringSubmatch(expr)
	if len(sub) < 2 {
		return "", false
	}
	name := sub[1]
	val, ok := variables[name]
	if !ok {
		return "", false
	}
	// Guard against cyclic or unresolved values that still contain variables
	if strings.Contains(val, "$") {
		return "", false
	}
	return val, true
}
