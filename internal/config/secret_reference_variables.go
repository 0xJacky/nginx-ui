package config

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// A variable that holds a ".." element climbs out of the directories written
// before it: with "set $realm ../shared;", auth/$realm/users opens
// shared/users. The patterns treat a variable as any text below the text
// written before it, so where a variable may climb, only the text after it is
// certain, and the path is matched as if it started with that variable.
//
// Which variables may climb is read from the configuration. A value the
// configuration assigns names a file the administrator chose, so a variable
// climbs when any value it is assigned may hold a ".." element, or when its
// value is computed by code, set through an API or read from a database the
// scan cannot see. Request data such as $arg_x, $http_x or $uri is not chosen
// by the administrator and does not climb: a ".." in it opens a file the
// client chose, not one the configuration names. A regex capture climbs when
// a regex is matched against a value that climbs.

// definitionKind tells where the value of a variable comes from.
type definitionKind int

const (
	// definitionValue is a value written in the configuration.
	definitionValue definitionKind = iota
	// definitionComputed is a value the scan cannot read: computed by
	// code, or read from entries the scan does not tie to the variable.
	definitionComputed
	// definitionCapture is a named capture of a regex.
	definitionCapture
	// definitionHostnameCapture is a named capture of a server_name regex,
	// a part of a host name Nginx has validated.
	definitionHostnameCapture
)

// variableDefinition is a value the configuration assigns to a variable.
type variableDefinition struct {
	name  string
	value string
	kind  definitionKind
}

// hostnameVariables hold a host name Nginx has validated, which never holds
// "/" or a "." or ".." element, and cannot be assigned.
var hostnameVariables = map[string]struct{}{
	"host":            {},
	"ssl_server_name": {},
}

// rootVariables are built from root or alias, which the configuration sets.
// Each value of either directive is a definition of all three.
var rootVariables = []string{"document_root", "realpath_root", "request_filename"}

// uriVariables hold the normalized request URI, which holds no "." or ".."
// element unless a rewrite writes one.
var uriVariables = map[string]struct{}{
	"uri":              {},
	"document_uri":     {},
	"request_filename": {},
}

// fixedVariables are read from directives, which code cannot change.
var fixedVariables = map[string]struct{}{
	"server_name":      {},
	"document_root":    {},
	"realpath_root":    {},
	"request_filename": {},
}

// requestVariables are built-in variables that Nginx fills from the request,
// the connection or its own state, never from a value the administrator
// chose. A variable that is neither one of these nor assigned by the
// configuration comes from a module, such as keyval or geoip2, and climbs.
var requestVariables = map[string]struct{}{
	"ancient_browser": {}, "args": {}, "binary_remote_addr": {}, "body_bytes_sent": {},
	"bytes_received": {}, "bytes_sent": {}, "document_root": {}, "early_data": {},
	"modern_browser": {}, "realpath_root": {}, "request_filename": {},
	"connection": {}, "connection_requests": {}, "connection_time": {},
	"connections_active": {}, "connections_reading": {}, "connections_waiting": {},
	"connections_writing": {}, "content_length": {}, "content_type": {},
	"date_gmt": {}, "date_local": {}, "document_uri": {}, "fastcgi_path_info": {},
	"fastcgi_script_name": {}, "gzip_ratio": {}, "hostname": {}, "http2": {},
	"http3": {}, "https": {}, "invalid_referer": {}, "is_args": {},
	"limit_conn_status": {}, "limit_rate": {}, "limit_req_status": {}, "msec": {},
	"msie": {}, "nginx_version": {}, "pid": {}, "pipe": {}, "protocol": {},
	"proxy_add_x_forwarded_for": {}, "proxy_host": {}, "proxy_port": {},
	"proxy_protocol_addr": {}, "proxy_protocol_port": {},
	"proxy_protocol_server_addr": {}, "proxy_protocol_server_port": {},
	"query_string": {}, "realip_remote_addr": {}, "realip_remote_port": {},
	"remote_addr": {}, "remote_port": {}, "remote_user": {}, "request": {},
	"request_body": {}, "request_body_file": {}, "request_completion": {},
	"request_id": {}, "request_length": {}, "request_method": {},
	"request_time": {}, "request_uri": {}, "scheme": {}, "secure_link": {},
	"secure_link_expires": {}, "server_addr": {}, "server_name": {},
	"server_port": {}, "server_protocol": {}, "session_time": {},
	"slice_range": {}, "status": {}, "tcpinfo_rcv_space": {}, "tcpinfo_rtt": {},
	"tcpinfo_rttvar": {}, "tcpinfo_snd_cwnd": {}, "time_iso8601": {},
	"time_local": {}, "uid_got": {}, "uid_reset": {}, "uid_set": {}, "uri": {},
	"upstream_addr": {}, "upstream_bytes_received": {}, "upstream_bytes_sent": {},
	"upstream_cache_status": {}, "upstream_connect_time": {},
	"upstream_first_byte_time": {}, "upstream_header_time": {},
	"upstream_queue_time": {}, "upstream_response_length": {},
	"upstream_response_time": {}, "upstream_session_time": {}, "upstream_status": {},
}

// requestVariablePrefixes start the names of built-in variables that hold a
// part of the request, the response or the TLS handshake. Headers an upstream
// sends are not among them: the upstream may be a service the administrator
// runs to choose the file.
var requestVariablePrefixes = []string{
	"arg_", "http_", "cookie_", "sent_http_", "sent_trailer_", "jwt_claim_",
	"jwt_header_", "ssl_", "proxy_protocol_tlv_",
}

func isRequestVariable(name string) bool {
	if _, ok := requestVariables[name]; ok {
		return true
	}
	for _, prefix := range requestVariablePrefixes {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

// valueBlockDirectives open blocks whose entries assign a value to the
// variable their last argument names.
var valueBlockDirectives = map[string]struct{}{
	"map":           {},
	"geo":           {},
	"split_clients": {},
}

// literalSetDirectives assign their second argument to the variable their
// first argument names.
var literalSetDirectives = map[string]struct{}{
	"set":              {},
	"js_var":           {},
	"auth_request_set": {},
}

// namedCapturePattern finds the named captures of a PCRE regex, each of which
// Nginx turns into a variable.
var namedCapturePattern = regexp.MustCompile(`\(\?(?:P?<|')([A-Za-z_][A-Za-z0-9_]*)[>']`)

// isScriptingDirective reports whether a directive runs code able to assign
// variables at request time: Lua, njs, Perl or mruby.
func isScriptingDirective(directive string) bool {
	return strings.Contains(directive, "_by_lua") || strings.Contains(directive, "_by_mruby") ||
		strings.HasPrefix(directive, "js_") || strings.HasPrefix(directive, "perl") || strings.HasPrefix(directive, "mruby_")
}

// variableName returns the lower-cased name of the variable a word such as
// "$realm" or "${realm}" names. Nginx looks variables up without regard to
// case.
func variableName(word string) (string, bool) {
	if !strings.HasPrefix(word, "$") {
		return "", false
	}
	name := word[1:variableNameEnd(word, 1)]
	name = strings.TrimSuffix(strings.TrimPrefix(name, "{"), "}")
	return strings.ToLower(name), true
}

// variableCollector records the values a configuration assigns to variables,
// statement by statement, following which value block each statement is in.
type variableCollector struct {
	// blocks holds, for each open block, the variable its entries assign,
	// or "" for any other block.
	blocks  []string
	summary *configSummary
	word    func(string) string
}

func (collector *variableCollector) statement(statement []string, terminator rune) {
	if len(statement) > 0 {
		collector.captures(statement)
		collector.assignment(statement, terminator)
	}

	switch terminator {
	case '{':
		if isLuaBlockDirective(statement) {
			// The lexer skips the body together with its closing brace.
			break
		}
		assigned := ""
		if len(statement) >= 2 {
			if _, ok := valueBlockDirectives[strings.ToLower(statement[0])]; ok {
				assigned, _ = variableName(collector.word(statement[len(statement)-1]))
			}
		}
		collector.blocks = append(collector.blocks, assigned)
	case '}':
		if len(collector.blocks) > 0 {
			collector.blocks = collector.blocks[:len(collector.blocks)-1]
		}
	}
}

// captures records the named captures of the regexes in a statement. Those of
// server_name match the validated host name.
func (collector *variableCollector) captures(statement []string) {
	kind := definitionCapture
	if strings.EqualFold(statement[0], "server_name") {
		kind = definitionHostnameCapture
	}
	for _, word := range statement {
		if !strings.Contains(word, "(?") {
			continue
		}
		for _, match := range namedCapturePattern.FindAllStringSubmatch(collector.word(word), -1) {
			collector.define(strings.ToLower(match[1]), "", kind)
		}
	}
}

func (collector *variableCollector) assignment(statement []string, terminator rune) {
	directive := strings.ToLower(statement[0])

	if terminator != '{' && len(collector.blocks) > 0 {
		if assigned := collector.blocks[len(collector.blocks)-1]; assigned != "" {
			// An entry of a map, geo or split_clients block, whose key is
			// not a directive. Entries an include adds are not tied to the
			// block by this scan.
			switch {
			case directive == "include":
				// The scan reads the entries it adds once every file
				// is scanned; see valueIncludeDefinitions.
				if len(statement) >= 2 {
					collector.summary.valueIncludes = append(collector.summary.valueIncludes,
						valueInclude{name: assigned, pattern: collector.word(statement[1])})
				} else {
					collector.define(assigned, "", definitionComputed)
				}
			case len(statement) >= 2:
				collector.define(assigned, collector.word(statement[len(statement)-1]), definitionValue)
			}
			return
		}
	}

	if isScriptingDirective(directive) {
		collector.summary.scripting = true
	}

	if _, ok := valueBlockDirectives[directive]; ok && terminator == '{' {
		if len(statement) < 2 {
			return
		}
		// A value block without a default assigns the empty string.
		if name, ok := variableName(collector.word(statement[len(statement)-1])); ok {
			collector.define(name, "", definitionValue)
		}
		// Regex keys of a map match its source.
		if directive == "map" && len(statement) >= 3 {
			collector.summary.regexSubjects = append(collector.summary.regexSubjects, collector.word(statement[1]))
		}
		return
	}

	// A statement that starts with a variable assigns it from a module, as
	// the entries of a geoip2 block do.
	if name, ok := variableName(collector.word(statement[0])); ok {
		collector.define(name, "", definitionComputed)
		return
	}

	switch {
	case directive == "root" || directive == "alias":
		if len(statement) >= 2 {
			for _, name := range rootVariables {
				collector.define(name, collector.word(statement[1]), definitionValue)
			}
		}
	case directive == "rewrite":
		if len(statement) >= 3 {
			collector.summary.rewrites = append(collector.summary.rewrites, collector.word(statement[2]))
		}
	case directive == "keyval":
		// keyval $key $variable zone=name; the value is set through the API.
		if len(statement) >= 3 {
			if name, ok := variableName(collector.word(statement[2])); ok {
				collector.define(name, "", definitionComputed)
			}
		}
	case directive == "server_name":
		// A regex name is the value too; its "$" is no variable.
		for _, name := range statement[1:] {
			collector.define("server_name", strings.ReplaceAll(collector.word(name), "$", ""), definitionValue)
		}
	case directive == "if" && len(statement) >= 2:
		// if ($name ~ regex) matches the variable it names.
		subject := strings.TrimPrefix(collector.word(statement[1]), "(")
		if subject == "" && len(statement) >= 3 {
			subject = collector.word(statement[2])
		}
		subject = strings.TrimSuffix(subject, ")")
		collector.summary.regexSubjects = append(collector.summary.regexSubjects, subject)
	case len(statement) >= 2:
		name, ok := variableName(collector.word(statement[1]))
		if !ok {
			return
		}
		if _, literal := literalSetDirectives[directive]; literal {
			value := ""
			if len(statement) >= 3 {
				value = collector.word(statement[2])
			}
			collector.define(name, value, definitionValue)
		} else if strings.Contains(directive, "set") {
			// js_set, perl_set, set_by_lua, set_by_lua_block and the
			// other set_* directives compute the value.
			collector.define(name, "", definitionComputed)
		}
	}
}

func (collector *variableCollector) define(name, value string, kind definitionKind) {
	collector.summary.definitions = append(collector.summary.definitions, variableDefinition{name: name, value: value, kind: kind})
}

// variableClimbing decides which variables may hold a ".." element, from the
// values the whole configuration assigns to them.
type variableClimbing struct {
	definitions map[string][]variableDefinition
	// regexSubjects are the values regexes are matched against, apart from
	// the request URI and the host name.
	regexSubjects []string
	// rewrites are the replacements rewrite writes into the URI.
	rewrites []string
	// scripting is set when the configuration runs code that may assign any
	// variable it can write at request time.
	scripting bool
	memo      map[string]bool
}

// capturesKey and rewritesKey are the memo entries for regex captures and for
// the rewritten URI, which no variable name can be.
const (
	capturesKey = "\x00captures"
	rewritesKey = "\x00rewrites"
)

func (climbing *variableClimbing) climbs(name string) bool {
	if climbs, ok := climbing.memo[name]; ok {
		return climbs
	}
	// A variable assigned from itself climbs: the scan cannot bound it.
	climbing.memo[name] = true
	var climbs bool
	switch name {
	case capturesKey:
		climbs = climbing.capturesClimb()
	case rewritesKey:
		climbs = climbing.rewritesClimb()
	default:
		climbs = climbing.evaluate(name)
	}
	climbing.memo[name] = climbs
	return climbs
}

// capturesClimb reports whether a regex capture may hold a ".." element. The
// regexes of location, rewrite and server_name match the URI or the
// validated host name; the others match the values in regexSubjects.
func (climbing *variableClimbing) capturesClimb() bool {
	if climbing.climbs(rewritesKey) {
		return true
	}
	for _, subject := range climbing.regexSubjects {
		if climbing.valueClimbs(subject) {
			return true
		}
	}
	return false
}

// rewritesClimb reports whether a rewrite may write a ".." element into the
// URI, which Nginx does not normalize again. The captures a replacement
// copies come from the URI it rewrites, so only its own text and its other
// variables count.
func (climbing *variableClimbing) rewritesClimb() bool {
	for _, replacement := range climbing.rewrites {
		fragments, names := splitVariableNames(strings.ReplaceAll(replacement, "\\", "/"))
		for _, name := range names {
			if !climbing.isCapture(name) && climbing.climbs(name) {
				return true
			}
		}
		if literalClimbs(fragments) {
			return true
		}
	}
	return false
}

// isCapture reports whether name is a regex capture and nothing else.
func (climbing *variableClimbing) isCapture(name string) bool {
	if len(name) == 1 && name[0] >= '1' && name[0] <= '9' {
		return true
	}
	definitions, ok := climbing.definitions[name]
	if !ok {
		return false
	}
	for _, definition := range definitions {
		if definition.kind != definitionCapture && definition.kind != definitionHostnameCapture {
			return false
		}
	}
	return true
}

func (climbing *variableClimbing) evaluate(name string) bool {
	switch {
	case name == "":
		return true
	case len(name) == 1 && name[0] >= '1' && name[0] <= '9':
		return climbing.climbs(capturesKey)
	}
	if _, ok := hostnameVariables[name]; ok {
		return false
	}
	if _, ok := uriVariables[name]; ok && climbing.climbs(rewritesKey) {
		return true
	}
	definitions, ok := climbing.definitions[name]
	if !ok {
		return !isRequestVariable(name)
	}
	// Code may assign any variable the configuration declares, captures
	// included, but not one read from a directive.
	if _, fixed := fixedVariables[name]; climbing.scripting && !fixed {
		return true
	}
	for _, definition := range definitions {
		switch definition.kind {
		case definitionHostnameCapture:
			continue
		case definitionCapture:
			if climbing.climbs(capturesKey) {
				return true
			}
		case definitionComputed:
			return true
		case definitionValue:
			if climbing.valueClimbs(definition.value) {
				return true
			}
		}
	}
	return false
}

// valueClimbs reports whether an assigned value may hold a ".." element,
// alone or together with the text around the variable it is assigned to.
// A backslash counts as a separator, as it does for Nginx on Windows.
func (climbing *variableClimbing) valueClimbs(value string) bool {
	fragments, names := splitVariableNames(strings.ReplaceAll(value, "\\", "/"))
	for _, name := range names {
		if climbing.climbs(name) {
			return true
		}
	}
	return literalClimbs(fragments)
}

// literalClimbs reports whether the text around the variables of a value may
// hold a ".." element, alone or together with the text next to the value.
func literalClimbs(fragments []string) bool {
	if hasDotElementNextToVariable(fragments) {
		return true
	}
	isDot := func(element string) bool { return element == "." || element == ".." }
	for _, fragment := range fragments {
		for _, element := range strings.Split(fragment, "/") {
			if element == ".." {
				return true
			}
		}
	}
	// A "." at either end may join a "." written next to the variable.
	first := strings.Split(fragments[0], "/")
	last := strings.Split(fragments[len(fragments)-1], "/")
	return isDot(first[0]) || isDot(last[len(last)-1])
}

// widenClimbingVariables returns value with everything up to the last
// variable that may climb replaced by a variable, so the path is matched by
// what follows that variable alone. ok is false when no variable climbs, or
// when the value already starts with the last one that does.
func widenClimbingVariables(value string, climbs func(name string) bool) (widened string, ok bool) {
	end := -1
	start := 0
	for i := 0; i < len(value); i++ {
		if value[i] != '$' {
			continue
		}
		nameEnd := variableNameEnd(value, i+1)
		name, _ := variableName(value[i:nameEnd])
		if climbs(name) {
			start, end = i, nameEnd
		}
		i = nameEnd - 1
	}
	if end < 0 || start == 0 {
		return "", false
	}
	return "${}" + value[end:], true
}

// valueInclude is an include inside a map, geo or split_clients block, whose
// entries assign the variable name.
type valueInclude struct {
	name, pattern string
}

// valueIncludeDefinitions reads the entries the include of a value block
// adds, as entries of that block. Where they cannot be read, the variable is
// computed.
func valueIncludeDefinitions(fsys secretScanFS, include valueInclude, base string, followIncludes bool) []variableDefinition {
	computed := []variableDefinition{{name: include.name, kind: definitionComputed}}
	if !followIncludes {
		return computed
	}
	matches, err := resolveIncludePattern(includeFullPath(base, include.pattern))
	if err != nil {
		return computed
	}
	var summary configSummary
	for _, match := range matches {
		info, err := fsys.stat(match)
		if err != nil || !info.Mode().IsRegular() || info.Size() > maxConfigIncludeBytes {
			return computed
		}
		content, err := fsys.readFile(match)
		if err != nil {
			return computed
		}
		word := func(value string) string { return value }
		if !utf8.Valid(content) {
			content, word = widenBytes(content), narrowRunes
		}
		collector := variableCollector{blocks: []string{include.name}, summary: &summary, word: word}
		_ = visitConfigBlocksAsNginx(content, func(statement []string, terminator rune) error {
			collector.statement(statement, terminator)
			return nil
		})
	}
	// An include inside the included file is not followed again.
	for _, nested := range summary.valueIncludes {
		summary.definitions = append(summary.definitions, variableDefinition{name: nested.name, kind: definitionComputed})
	}
	return summary.definitions
}
