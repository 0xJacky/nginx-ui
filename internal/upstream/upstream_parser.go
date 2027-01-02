package upstream

import (
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/0xJacky/Nginx-UI/internal/ngxconf/lexer"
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

	passes := parsePassDirectives(content)

	// Parse proxy_pass directives, but skip upstream references
	for _, proxyPassURL := range passes["proxy_pass"] {
		// Skip if this proxy_pass references an upstream
		if !isUpstreamReference(proxyPassURL, upstreamNames) {
			target := parseProxyPassURL(proxyPassURL, "proxy_pass")
			if target.Host != "" {
				targets = append(targets, target)
			}
		} else if ref := upstreamPassRegex.FindStringSubmatch(proxyPassURL); ref != nil {
			upstreamSchemes[ref[2]] = mergeProbeScheme(upstreamSchemes[ref[2]], ref[1])
		}
	}

	// Parse grpc_pass directives, but skip upstream references
	for _, grpcPassURL := range passes["grpc_pass"] {
		// Skip if this grpc_pass references an upstream
		if !isUpstreamReference(grpcPassURL, upstreamNames) {
			target := parseProxyPassURL(grpcPassURL, "grpc_pass")
			if target.Host != "" {
				targets = append(targets, target)
			}
		} else if ref := upstreamPassRegex.FindStringSubmatch(grpcPassURL); ref != nil {
			upstreamSchemes[ref[2]] = mergeProbeScheme(upstreamSchemes[ref[2]], ref[1])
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
			if host == "127.0.0.1" && port == settings.CertSettings.GetHTTPChallengePort() {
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
		if target.Host == "127.0.0.1" && target.Port == settings.CertSettings.GetHTTPChallengePort() {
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
	if target.Host == "127.0.0.1" && target.Port == settings.CertSettings.GetHTTPChallengePort() {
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

// upstreamPassRegex reads the scheme and the upstream name of a pass URL. The
// name has to end where the URI starts, which may be a variable that holds one
// ("https://app$request_uri"): "https://app$suffix" is some other host, and an
// upstream block is never used for a URL with a port.
var upstreamPassRegex = regexp.MustCompile(`^(https?|grpcs?)://([^/?:$]+)(?:[/?]|$|\$\{?(?:request_uri|uri|document_uri)\b)`)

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
			if after, ok := strings.CutPrefix(passURL, "https://"); ok {
				withoutScheme = after
			} else if after, ok := strings.CutPrefix(passURL, "http://"); ok {
				withoutScheme = after
			} else if after, ok := strings.CutPrefix(passURL, "grpc://"); ok {
				withoutScheme = after
			} else if after, ok := strings.CutPrefix(passURL, "grpcs://"); ok {
				withoutScheme = after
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

// splitDirectives drops nginx comments and Lua block bodies, and emits each
// directive on its own line terminated by ";", "{" or "}".
func splitDirectives(content string) string {
	lex := lexer.New(content, lexer.Options{SkipComments: true, AllowUnterminated: true})
	var b strings.Builder
	b.Grow(len(content))
	hasWord := false
	for {
		tok, _ := lex.Next()
		switch tok.Kind {
		case lexer.EOF:
			return b.String()
		case lexer.Word:
			if hasWord {
				b.WriteByte(' ')
			}
			b.WriteString(tok.Raw)
			hasWord = true
		case lexer.Semicolon:
			b.WriteString(";\n")
			hasWord = false
		case lexer.BlockStart:
			if hasWord {
				b.WriteByte(' ')
			}
			b.WriteString("{\n")
			hasWord = false
		case lexer.BlockEnd:
			if hasWord {
				b.WriteByte('\n')
			}
			b.WriteString("}\n")
			hasWord = false
		case lexer.LuaCode:
			// Omit Lua code bodies so Lua strings are never mistaken for Nginx directives.
		}
	}
}

// singleVariableRegex matches a value that is exactly one variable like `$target`.
var singleVariableRegex = regexp.MustCompile(`^\$([A-Za-z0-9_]+)$`)

// variableNameRegex matches every variable in a value, like `$target` or `${target}`.
var variableNameRegex = regexp.MustCompile(`\$\{?([A-Za-z0-9_]+)`)

// usesVariable reports whether the value contains the variable.
func usesVariable(value, name string) bool {
	return slices.ContainsFunc(variableNameRegex.FindAllStringSubmatch(value, -1), func(match []string) bool {
		return match[1] == name
	})
}

// variableScope holds the values `set` gives to variables in a block.
type variableScope struct {
	parent *variableScope
	values map[string][]string
	// always has the variables that are set outside of an `if`. The others may
	// still have the value of the parent.
	always map[string]bool
}

func newVariableScope(parent *variableScope) *variableScope {
	return &variableScope{parent: parent, values: make(map[string][]string), always: make(map[string]bool)}
}

// lookup returns every value a variable can have in the block. The variable
// itself is the last one if the block does not always set it. It then stands for
// the values of the whole file: a variable keeps its value in an internal
// redirect, so "location @app" can use one that another location sets.
func (s *variableScope) lookup(name string) []string {
	var values []string
	always := s.always[name]
	for ; s != nil; s = s.parent {
		values = appendNew(values, s.values[name])
		if s.always[name] {
			break
		}
	}
	if !always {
		values = appendNew(values, []string{"$" + name})
	}
	return values
}

// appendNew appends the values that list does not have yet.
func appendNew(list, values []string) []string {
	for _, value := range values {
		if !slices.Contains(list, value) {
			list = append(list, value)
		}
	}
	return list
}

// parsePassDirectives returns the values of the proxy_pass and grpc_pass
// directives by directive name. A value that is a single variable is replaced
// by the values `set` can give it where the directive stands.
func parsePassDirectives(content string) map[string][]string {
	type directive struct {
		name, value string
		scope       *variableScope
		isIf        bool
	}
	type block struct {
		scope *variableScope
		isIf  bool
	}
	var sets, passes []directive
	var words []string
	blocks := []block{{scope: newVariableScope(nil)}}

	lex := lexer.New(content, lexer.Options{SkipComments: true, AllowUnterminated: true})
	for tok, _ := lex.Next(); tok.Kind != lexer.EOF; tok, _ = lex.Next() {
		if tok.Kind == lexer.Word {
			words = append(words, tok.Raw)
			continue
		}

		current := blocks[len(blocks)-1]
		switch {
		case tok.Kind == lexer.BlockStart && len(words) > 0 && words[0] == "if":
			blocks = append(blocks, block{scope: current.scope, isIf: true})
		case tok.Kind == lexer.BlockStart:
			blocks = append(blocks, block{scope: newVariableScope(current.scope)})
		case tok.Kind == lexer.BlockEnd && len(blocks) > 1:
			blocks = blocks[:len(blocks)-1]
		case tok.Kind == lexer.Semicolon && len(words) > 1 && (words[0] == "proxy_pass" || words[0] == "grpc_pass"):
			passes = append(passes, directive{words[0], strings.Join(words[1:], " "), current.scope, current.isIf})
		case tok.Kind == lexer.Semicolon && len(words) == 3 && words[0] == "set":
			sets = append(sets, directive{strings.TrimPrefix(words[1], "$"), strings.Trim(words[2], `"'`), current.scope, current.isIf})
		}
		words = nil
	}

	// Every value in the file, for the variables that lookup leaves.
	all := make(map[string][]string)
	for _, set := range sets {
		all[set.name] = append(all[set.name], set.value)

		values := []string{set.value}
		// "set $a $a$request_uri" builds on the earlier values, so they stay.
		always := !set.isIf && !usesVariable(set.value, set.name)
		// Support simple indirection: set $a $b;
		if match := singleVariableRegex.FindStringSubmatch(set.value); match != nil {
			values = set.scope.lookup(match[1])
			// Without a value from this block or its parents it may have none.
			always = always && !singleVariableRegex.MatchString(values[0])
		}
		if always {
			set.scope.values[set.name] = values
			set.scope.always[set.name] = true
		} else {
			set.scope.values[set.name] = appendNew(set.scope.values[set.name], values)
		}
	}

	// nginx runs every `set` of a block before it passes the request on, so the
	// variables are looked up once all of them are known.
	result := make(map[string][]string)
	seen := make(map[string]bool)
	for _, pass := range passes {
		queue := []string{pass.value}
		if match := singleVariableRegex.FindStringSubmatch(pass.value); match != nil {
			queue = pass.scope.lookup(match[1])
		}
		for ; len(queue) > 0; queue = queue[1:] {
			key := pass.name + " " + queue[0]
			if seen[key] {
				continue
			}
			seen[key] = true
			if match := singleVariableRegex.FindStringSubmatch(queue[0]); match != nil {
				queue = append(queue, all[match[1]]...)
			} else {
				result[pass.name] = append(result[pass.name], queue[0])
			}
		}
	}
	return result
}
