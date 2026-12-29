// Package npmimport turns the hosts of an Nginx Proxy Manager database into
// sites and streams.
//
// Nothing it writes is enabled. The certificates of Nginx Proxy Manager live
// outside its database, so an imported site starts with plain HTTP and the
// person importing it decides when it takes over.
package npmimport

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Kinds of imported configurations.
const (
	KindSite   = "site"
	KindStream = "stream"
)

// Warnings name what an imported configuration does not carry over. The web app
// explains them.
const (
	WarningHTTPS         = "https"
	WarningBlockExploits = "block_exploits"
	WarningCaching       = "caching"
	WarningAdvanced      = "advanced"
	WarningAccessMissing = "access_missing"
)

// Item is one host of the database with the configuration it becomes.
type Item struct {
	// ID is the table and the row the item was read from, such as proxy_host:3.
	ID      string   `json:"id"`
	Kind    string   `json:"kind"`
	Name    string   `json:"name"`
	Source  string   `json:"source"`
	Domains []string `json:"domains"`
	Target  string   `json:"target"`
	// Enabled is the state in Nginx Proxy Manager.
	Enabled  bool     `json:"enabled"`
	Content  string   `json:"content"`
	Warnings []string `json:"warnings"`
	// Problem says why the item cannot be imported.
	Problem string `json:"problem,omitempty"`

	accessList *accessList
}

type accessList struct {
	id          int64
	name        string
	satisfyAny  bool
	passAuth    bool
	users       []accessUser
	clientRules []string
}

type accessUser struct{ name, password string }

// slug names the password file an access list becomes.
func (a *accessList) slug() string { return fmt.Sprintf("npm-%d", a.id) }

// Problems an item can have.
const (
	ProblemInvalid = "invalid"
	ProblemExists  = "exists"
)

var (
	// reToken matches a value that cannot leave the directive it is written to.
	reToken = regexp.MustCompile(`^[^\s;{}#"'\\$]+$`)
	// reRootLocation finds a root location in custom configuration. Nginx Proxy
	// Manager leaves out its own one then.
	reRootLocation = regexp.MustCompile(`(?m)^\s*location\s+/\s*\{`)
	reHTTPCode     = regexp.MustCompile(`^30[012378]$`)
)

type builder struct {
	lists map[int64]*accessList
}

func invalid(item *Item) *Item {
	item.Problem, item.Content = ProblemInvalid, ""
	return item
}

// siteName names a site after its first domain. "*" cannot be part of a file
// name on every system.
func siteName(domains []string) string {
	return strings.Replace(domains[0], "*.", "wildcard.", 1)
}

func validTokens(values ...string) bool {
	return !slices.ContainsFunc(values, func(value string) bool { return !reToken.MatchString(value) })
}

func validPort(port int64) bool { return port > 0 && port < 65536 }

// hostItem fills the parts proxy, redirection and 404 hosts have in common.
func hostItem(table string, r row) (*Item, bool) {
	item := &Item{
		ID:       fmt.Sprintf("%s:%d", table, r.int("id")),
		Kind:     KindSite,
		Source:   table,
		Domains:  r.strings("domain_names"),
		Enabled:  r.bool("enabled"),
		Warnings: []string{},
	}
	if len(item.Domains) == 0 || !validTokens(item.Domains...) || strings.ContainsAny(item.Domains[0], `/`) {
		return invalid(item), false
	}
	item.Name = siteName(item.Domains)
	if r.int("certificate_id") > 0 {
		item.Warnings = append(item.Warnings, WarningHTTPS)
	}
	if r.bool("block_exploits") {
		item.Warnings = append(item.Warnings, WarningBlockExploits)
	}
	if strings.TrimSpace(r.string("advanced_config")) != "" {
		item.Warnings = append(item.Warnings, WarningAdvanced)
	}
	return item, true
}

// writeServer renders a server block. The custom configuration comes before the
// locations, as in Nginx Proxy Manager.
func writeServer(domains []string, advanced, locations string) string {
	var b strings.Builder
	b.WriteString("# Imported from Nginx Proxy Manager\nserver {\n    listen 80;\n    listen [::]:80;\n")
	fmt.Fprintf(&b, "    server_name %s;\n", strings.Join(domains, " "))
	if advanced = strings.TrimSpace(strings.ReplaceAll(advanced, "\r\n", "\n")); advanced != "" {
		b.WriteString("\n" + advanced + "\n")
	}
	b.WriteString(locations + "}\n")
	return b.String()
}

// location is a place requests are proxied to.
type location struct {
	path, scheme, host, uri, advanced string
	port                              int64
}

func (l location) valid() bool {
	return (l.scheme == "http" || l.scheme == "https") && validPort(l.port) &&
		validTokens(l.path, l.host) && (l.uri == "" || validTokens(l.uri))
}

func (l location) target() string {
	return fmt.Sprintf("%s://%s:%d%s", l.scheme, l.host, l.port, l.uri)
}

func (l location) render(websocket bool, access string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "\n    location %s {\n", l.path)
	if advanced := strings.TrimSpace(strings.ReplaceAll(l.advanced, "\r\n", "\n")); advanced != "" {
		b.WriteString(advanced + "\n")
	}
	b.WriteString(access)
	if websocket {
		b.WriteString("        proxy_http_version 1.1;\n" +
			"        proxy_set_header Upgrade $http_upgrade;\n" +
			"        proxy_set_header Connection $http_connection;\n")
	}
	b.WriteString("        proxy_set_header Host $host;\n" +
		"        proxy_set_header X-Real-IP $remote_addr;\n" +
		"        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;\n" +
		"        proxy_set_header X-Forwarded-Proto $scheme;\n" +
		"        proxy_set_header X-Forwarded-Scheme $scheme;\n")
	fmt.Fprintf(&b, "        proxy_pass %s;\n    }\n", l.target())
	return b.String()
}

// render returns the directives that restrict a location, and false when a rule
// cannot be written.
func (a *accessList) render() (string, bool) {
	var b strings.Builder
	if len(a.users) > 0 {
		b.WriteString("        auth_basic \"Restricted\";\n")
		fmt.Fprintf(&b, "        auth_basic_user_file %s;\n", passwordFile(a.slug()))
		if !a.passAuth {
			b.WriteString("        proxy_set_header Authorization \"\";\n")
		}
	}
	for _, rule := range a.clientRules {
		directive, address, _ := strings.Cut(rule, " ")
		if directive != "allow" && directive != "deny" || !validTokens(address) {
			return "", false
		}
		fmt.Fprintf(&b, "        %s %s;\n", directive, address)
	}
	if len(a.clientRules) > 0 {
		b.WriteString("        deny all;\n")
	}
	if a.satisfyAny {
		b.WriteString("        satisfy any;\n")
	}
	return b.String(), true
}

func (b *builder) proxyHost(r row) *Item {
	item, ok := hostItem("proxy_host", r)
	if !ok {
		return item
	}
	if r.bool("caching_enabled") {
		item.Warnings = append(item.Warnings, WarningCaching)
	}

	access := ""
	if id := r.int("access_list_id"); id > 0 {
		list, found := b.lists[id]
		if !found {
			// Better closed than open to everyone.
			access = "        deny all;\n"
			item.Warnings = append(item.Warnings, WarningAccessMissing)
		} else if access, ok = list.render(); !ok {
			return invalid(item)
		} else if len(list.users) > 0 {
			item.accessList = list
		}
	}

	root := location{path: "/", scheme: r.string("forward_scheme"), host: r.string("forward_host"), port: r.int("forward_port")}
	if !root.valid() {
		return invalid(item)
	}
	item.Target = root.target()

	advanced := r.string("advanced_config")
	hasRoot := reRootLocation.MatchString(advanced)
	websocket := r.bool("allow_websocket_upgrade")
	var locations strings.Builder
	for _, custom := range r.objects("locations") {
		// A path behind the host is where the requests go to.
		host, uri, hasURI := strings.Cut(custom.string("forward_host"), "/")
		if hasURI {
			uri = "/" + uri
		}
		l := location{
			path: custom.string("path"), scheme: custom.string("forward_scheme"), host: host, uri: uri,
			port: custom.int("forward_port"), advanced: custom.string("advanced_config"),
		}
		if !l.valid() {
			return invalid(item)
		}
		if strings.TrimSpace(l.advanced) != "" && !slices.Contains(item.Warnings, WarningAdvanced) {
			item.Warnings = append(item.Warnings, WarningAdvanced)
		}
		hasRoot = hasRoot || l.path == "/"
		locations.WriteString(l.render(websocket, access))
	}
	if !hasRoot {
		locations.WriteString(root.render(websocket, access))
	}
	item.Content = writeServer(item.Domains, advanced, locations.String())
	return item
}

func (b *builder) redirectionHost(r row) *Item {
	item, ok := hostItem("redirection_host", r)
	if !ok {
		return item
	}
	scheme, domain, code := r.string("forward_scheme"), r.string("forward_domain_name"), r.string("forward_http_code")
	switch scheme {
	case "http", "https":
	case "", "auto", "$scheme":
		scheme = "$scheme"
	default:
		return invalid(item)
	}
	if code == "" {
		code = "302"
	}
	if !validTokens(domain) || !reHTTPCode.MatchString(code) {
		return invalid(item)
	}
	item.Target = scheme + "://" + domain
	target := item.Target
	if r.bool("preserve_path") {
		target += "$request_uri"
	}
	advanced, locations := r.string("advanced_config"), ""
	if !reRootLocation.MatchString(advanced) {
		locations = fmt.Sprintf("\n    location / {\n        return %s %s;\n    }\n", code, target)
	}
	item.Content = writeServer(item.Domains, advanced, locations)
	return item
}

func (b *builder) deadHost(r row) *Item {
	item, ok := hostItem("dead_host", r)
	if !ok {
		return item
	}
	item.Target = "404"
	advanced, locations := r.string("advanced_config"), ""
	if !reRootLocation.MatchString(advanced) {
		locations = "\n    location / {\n        return 404;\n    }\n"
	}
	item.Content = writeServer(item.Domains, advanced, locations)
	return item
}

func (b *builder) stream(r row) *Item {
	port, host := r.int("incoming_port"), r.string("forwarding_host")
	item := &Item{
		ID: fmt.Sprintf("stream:%d", r.int("id")), Kind: KindStream, Source: "stream",
		Name: fmt.Sprintf("stream-%d", port), Domains: []string{},
		Target: fmt.Sprintf("%s:%d", host, r.int("forwarding_port")), Enabled: r.bool("enabled"), Warnings: []string{},
	}
	tcp, udp := r.bool("tcp_forwarding"), r.bool("udp_forwarding")
	if !validPort(port) || !validPort(r.int("forwarding_port")) || !validTokens(host) || !tcp && !udp {
		return invalid(item)
	}
	if r.int("certificate_id") > 0 {
		item.Warnings = append(item.Warnings, WarningHTTPS)
	}
	var out strings.Builder
	out.WriteString("# Imported from Nginx Proxy Manager\n")
	for _, protocol := range []struct {
		on     bool
		suffix string
	}{{tcp, ""}, {udp, " udp"}} {
		if protocol.on {
			fmt.Fprintf(&out, "server {\n    listen %d%s;\n    listen [::]:%d%s;\n    proxy_pass %s;\n}\n",
				port, protocol.suffix, port, protocol.suffix, item.Target)
		}
	}
	item.Content = out.String()
	return item
}
