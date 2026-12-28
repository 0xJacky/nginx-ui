package inspect

import (
	"maps"
	"regexp"
	"strconv"
	"strings"
)

// Severity ranks a finding. Its weight adds to the risk score of the client.
type Severity string

const (
	SeverityInfo     Severity = "info"
	SeverityLow      Severity = "low"
	SeverityMedium   Severity = "medium"
	SeverityHigh     Severity = "high"
	SeverityCritical Severity = "critical"
)

// Weight is what a finding of the severity adds to the risk score.
func (s Severity) Weight() float64 {
	switch s {
	case SeverityLow:
		return 2
	case SeverityMedium:
		return 5
	case SeverityHigh:
		return 10
	case SeverityCritical:
		return 20
	}
	return 1
}

// scoreOf is what a finding adds to the risk score of its client. Ordinary
// clients cause info and low findings too: a WebDAV client sends PROPFIND, an
// editor opens /wp-admin/, a script sends no User-Agent. So info findings
// add nothing, and low ones only when the server refused or did not have
// what the request asked for, as it does for a probe. Payloads, from medium
// up, always count.
//
// Anybody can send UDP datagrams, or a PROXY protocol header to a port that is
// open to all, in the name of somebody else, so nothing they do counts.
func scoreOf(f Finding, ev *Event) float64 {
	if strings.EqualFold(ev.Transport, "UDP") || !clientProven(ev) {
		return 0
	}
	switch f.Severity {
	case SeverityInfo:
		return 0
	case SeverityLow:
		if ev.Status != 0 && ev.Status < 400 || deniedByNginx(ev) {
			return 0
		}
	}
	return f.Severity.Weight()
}

// Categories group the rules in the dashboards.
const (
	CategoryInjection    = "injection"
	CategoryTraversal    = "traversal"
	CategoryXSS          = "xss"
	CategoryProbe        = "probe"
	CategoryScanner      = "scanner"
	CategoryAbuse        = "abuse"
	CategoryProtocol     = "protocol"
	CategoryAvailability = "availability"
	CategoryPerformance  = "performance"
)

// Finding is what a rule noticed. Field and Evidence say where: the part of
// the request and a short excerpt of it, never a credential.
type Finding struct {
	Rule     string   `json:"rule"`
	Category string   `json:"category"`
	Severity Severity `json:"severity"`
	Title    string   `json:"title"`
	Field    string   `json:"field,omitempty"`
	Evidence string   `json:"evidence,omitempty"`
}

// signature is a rule that looks at the values of single requests.
type signature struct {
	id       string
	category string
	severity Severity
	title    string
	// fields are the parts of the request the rule reads.
	fields []string
	re     *regexp.Regexp
}

// Request parts a signature can read.
const (
	fieldPath    = "path"
	fieldQuery   = "query"
	fieldBody    = "body"
	fieldUA      = "user_agent"
	fieldReferer = "referer"
	fieldHeaders = "headers"
)

var payloadFields = []string{fieldPath, fieldQuery, fieldBody, fieldReferer, fieldHeaders, fieldUA}

// Signatures is the rule set every HTTP request is checked against. The
// patterns aim at payloads attackers send, not at full coverage of a WAF:
// a match is a reason to look, not proof.
var Signatures = []signature{
	// "select … from … where" is English too: a condition has to follow.
	// {{s}} is space the way SQL takes it, comments included.
	{
		id: "sqli", category: CategoryInjection, severity: SeverityHigh, title: "SQL injection attempt",
		fields: []string{fieldPath, fieldQuery, fieldBody, fieldHeaders, fieldUA},
		re:     regexp.MustCompile(strings.ReplaceAll(`(?i)(\bunion\b[\s(/*]+(all\s+)?select\b|\bselect\b.{1,100}\bfrom\b.{1,100}\bwhere{{s}}(not\b{{s}})?(exists\b|\(*\s*\w+\(|\(\s*\d|[^\s&=]{1,64}?{{s}}(=|[<>]=?{{s}}(['"\d(]|\w+\()|(like|in|between|regexp|rlike){{s}}(['"(\d%]|\w+\()|is{{s}}(not{{s}})?null))|'\s*(or|and)\s*'?\d+'?\s*=\s*'?\d|\b(or|and)\s+\d+\s*=\s*\d+\s*(--|#|/\*)|\bsleep\s*\(\s*\d+\s*\)|\bbenchmark\s*\(\s*\d|\bwaitfor\s+delay\b|\binformation_schema\b|\b(extractvalue|updatexml)\s*\(|;\s*(drop|truncate|alter)\s+table\b|\bpg_sleep\s*\()`, "{{s}}", `(\s|/\*.{0,60}?\*/)*`)),
	},
	// "javascript: the good parts" is a title, no code follows it.
	{
		id: "xss", category: CategoryXSS, severity: SeverityMedium, title: "Cross-site scripting attempt",
		fields: []string{fieldPath, fieldQuery, fieldBody, fieldReferer, fieldHeaders},
		re:     regexp.MustCompile(`(?i)(<\s*script\b|<\s*(img|svg|body|iframe|details|video)\b[^>]*\bon[a-z]+\s*=|\bjavascript\s*:(['(+!~\[{\\/` + "`" + `]|\s*[\w$.]+[(=\[` + "`" + `]|\s*\([^)\s]*\)\s*\(|(new|var|let|const|throw|void)\s)|\bdocument\s*\.\s*(cookie|domain)\b|<\s*iframe\b|\bon(error|load)\s*=\s*\S)`),
	},
	{
		id: "path_traversal", category: CategoryTraversal, severity: SeverityHigh, title: "Path traversal attempt",
		fields: []string{fieldPath, fieldQuery, fieldBody, fieldHeaders},
		re:     regexp.MustCompile(`(?i)(\.\.[/\\]|/etc/((passwd|shadow)\b|hosts([^\w.-]|$))|/proc/self/(environ|cmdline)|\b(c:)?\\windows\\(win\.ini|system32)|\bboot\.ini\b)`),
	},
	{
		id: "command_injection", category: CategoryInjection, severity: SeverityCritical, title: "Command injection attempt",
		fields: []string{fieldQuery, fieldBody, fieldHeaders, fieldUA},
		// A single & separates parameters, and "; id=" cookies: a command
		// needs an argument, or to stand alone right after the separator. A
		// short one after a bar is more likely a list, such as name|id|title.
		re: regexp.MustCompile(`(?i)((?:[;|]|&&)\s*(cat|id|whoami|uname|wget|curl|nc|bash|sh|powershell)\s+(?:[-/.~$*\d]|https?:|\w+[./])|(?:;|&&)(cat|id|nc|bash|sh)\s*(?:[;|&]|$)|(?:[;|]|&&)(whoami|uname|wget|curl|powershell)\s*(?:[;|&]|$)|\$\((cat|id|whoami|wget|curl|uname)\b|` + "`" + `\s*(id|whoami|uname)\s*` + "`" + `|/bin/(ba)?sh\b|\bnc\s+-e\b|\bcmd\.exe\b)`),
	},
	{
		id: "jndi", category: CategoryInjection, severity: SeverityCritical, title: "JNDI lookup (Log4Shell) attempt",
		fields: payloadFields,
		// The plain form and the obfuscated ones that nest lookups such as
		// ${lower:j} or ${::-j} to spell it.
		re: regexp.MustCompile(`(?i)\$\{\s*(jndi\s*:|[^}]{0,40}\$\{\s*(lower|upper|::-|env:|sys:|date:)[^}]*\})`),
	},
	{
		id: "ssrf", category: CategoryInjection, severity: SeverityMedium, title: "Server-side request forgery or remote include attempt",
		fields: []string{fieldQuery, fieldBody},
		re:     regexp.MustCompile(`(?i)(=\s*(gopher|dict|file|php|expect|jar)://|169\.254\.169\.254|metadata\.google\.internal|=\s*https?://(127\.|localhost|0\.0\.0\.0|\[::1\]))`),
	},
	{
		id: "sensitive_file", category: CategoryProbe, severity: SeverityMedium, title: "Probe for a sensitive file",
		fields: []string{fieldPath},
		re:     regexp.MustCompile(`(?i)/(\.env(\.\w+)?$|\.git/|\.svn/|\.hg/|\.ds_store$|\.htpasswd$|\.aws/credentials|\.ssh/|id_rsa|wp-config\.php|config\.(php|json|yml)\.(bak|old|save|swp)|phpinfo\.php$|actuator/(env|heapdump|jolokia)|server-status$|\.npmrc$|docker-compose\.ya?ml$|backup\.(zip|tar|gz|sql)$|dump\.sql$)`),
	},
	{
		id: "admin_probe", category: CategoryProbe, severity: SeverityLow, title: "Probe for a well-known admin endpoint",
		fields: []string{fieldPath},
		re:     regexp.MustCompile(`(?i)/(wp-login\.php|xmlrpc\.php|wp-admin/|phpmyadmin|pma/|adminer(\.php)?|cgi-bin/|manager/html|solr/admin|boaform|hnap1|vendor/phpunit)`),
	},
	{
		id: "scanner_ua", category: CategoryScanner, severity: SeverityMedium, title: "Known vulnerability scanner",
		fields: []string{fieldUA},
		re:     regexp.MustCompile(`(?i)(sqlmap|nikto|nmap|masscan|zgrab|nuclei|dirbuster|gobuster|ffuf|wpscan|acunetix|nessus|openvas|feroxbuster|netsparker|qualys|burp(suite)?|jaeles|whatweb)`),
	},
}

// targets returns the values of a request a signature reads, decoded the
// way the application would see them. Values are decoded twice to see
// through double encoding.
func targets(ev *Event, field string) []string {
	switch field {
	case fieldPath:
		return []string{decode(ev.URI)}
	case fieldQuery:
		if ev.Query == "" {
			return nil
		}
		return []string{decode(strings.ReplaceAll(ev.Query, "+", " "))}
	case fieldBody:
		if ev.Body == "" {
			return nil
		}
		return []string{decode(strings.ReplaceAll(ev.Body, "+", " "))}
	case fieldUA:
		return []string{ev.UserAgent}
	case fieldReferer:
		return []string{decode(ev.Referer)}
	case fieldHeaders:
		// Cookies are read too, payloads hide there; their excerpt stays
		// out of the finding, see excerpt.
		values := make([]string, 0, len(ev.RequestHeaders))
		for _, v := range ev.RequestHeaders {
			values = append(values, decode(v))
		}
		return values
	}
	return nil
}

// decode undoes the URL encoding of a value, twice.
func decode(s string) string { return unescape(unescape(s)) }

// unescape decodes the valid escapes of a value and keeps the others, so that
// one broken escape hides nothing.
func unescape(s string) string {
	if !strings.Contains(s, "%") {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s) {
			if n, err := strconv.ParseUint(s[i+1:i+3], 16, 8); err == nil {
				b.WriteByte(byte(n))
				i += 2
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// maxEvidence bounds the excerpt a finding keeps.
const maxEvidence = 96

// evidence cuts an excerpt around a match.
func evidence(value string, loc []int) string {
	start, end := loc[0], loc[1]
	if end-start > maxEvidence {
		end = start + maxEvidence
	}
	pad := (maxEvidence - (end - start)) / 2
	from := max(0, start-pad)
	to := min(len(value), end+pad)
	out := strings.ToValidUTF8(value[from:to], "")
	if from > 0 {
		out = "…" + out
	}
	if to < len(value) {
		out += "…"
	}
	return out
}

// matchSignatures returns the findings of the signature rules, one per rule.
func matchSignatures(ev *Event) []Finding {
	if ev.Kind != KindHTTP {
		return nil
	}
	var findings []Finding
	// shown is the event without its credentials, made for the first match.
	var shown *Event
	for i := range Signatures {
		sig := &Signatures[i]
	fields:
		for _, field := range sig.fields {
			for _, v := range targets(ev, field) {
				if !sig.re.MatchString(v) {
					continue
				}
				if shown == nil {
					shown = withoutCredentials(ev)
				}
				findings = append(findings, Finding{
					Rule: sig.id, Category: sig.category, Severity: sig.severity, Title: sig.title, Field: field,
					Evidence: excerpt(sig, shown, field),
				})
				break fields
			}
		}
	}
	return findings
}

// withoutCredentials returns a copy of an event as it will be stored.
func withoutCredentials(ev *Event) *Event {
	shown := *ev
	shown.RequestHeaders = maps.Clone(ev.RequestHeaders)
	shown.ResponseHeaders = maps.Clone(ev.ResponseHeaders)
	Redact(&shown)
	return &shown
}

// excerpt is the evidence of a match. It is cut from the event as it will be
// stored, so it never shows more than that: a payload in a password matches
// nothing there and leaves no excerpt.
func excerpt(sig *signature, shown *Event, field string) string {
	for _, v := range targets(shown, field) {
		if loc := sig.re.FindStringIndex(v); loc != nil {
			return evidence(v, loc)
		}
	}
	return ""
}

// standardMethods are the methods ordinary clients send.
var standardMethods = map[string]bool{
	"GET": true, "HEAD": true, "POST": true, "PUT": true, "PATCH": true,
	"DELETE": true, "OPTIONS": true,
}

// webdavMethods are what WebDAV, CalDAV and CardDAV clients send besides. They
// get 401 before they sign in and 404 for the files they look for, so an answer
// of that kind does not make them a probe.
var webdavMethods = map[string]bool{
	"PROPFIND": true, "PROPPATCH": true, "MKCOL": true, "COPY": true, "MOVE": true,
	"LOCK": true, "UNLOCK": true, "REPORT": true, "SEARCH": true, "ACL": true,
	"MKCALENDAR": true,
}

// matchProtocol returns findings about requests no browser would send.
func matchProtocol(ev *Event) []Finding {
	if ev.Kind != KindHTTP {
		return nil
	}
	var findings []Finding
	switch {
	case ev.Method == "" && ev.Status == 400:
		findings = append(findings, Finding{Rule: "malformed_request", Category: CategoryProtocol, Severity: SeverityLow, Title: "Malformed request"})
	case ev.Method != "" && !standardMethods[ev.Method]:
		severity := SeverityLow
		if webdavMethods[ev.Method] {
			severity = SeverityInfo
		}
		findings = append(findings, Finding{Rule: "unusual_method", Category: CategoryProtocol, Severity: severity, Title: "Unusual HTTP method", Field: "method", Evidence: truncateUTF8(ev.Method, 32)})
	}
	if ev.Method != "" && ev.UserAgent == "" {
		findings = append(findings, Finding{Rule: "missing_user_agent", Category: CategoryProtocol, Severity: SeverityInfo, Title: "Request without a User-Agent"})
	}
	return findings
}
