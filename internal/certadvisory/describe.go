package certadvisory

import "strings"

// Description is the English text of a rule for the command line. The web
// interface carries translated text of its own; this is not part of any API
// response.
type Description struct {
	Title string
	// Summary tells in one line what is wrong.
	Summary string
	// Action tells in one line what to do about it.
	Action string
}

// docsBaseURL is the migration guide. Every rule has a section there whose
// anchor is DocsAnchor of its id, in every language of the documentation.
const docsBaseURL = "https://nginxui.com/guide/cert-migration"

var descriptions = map[string]Description{
	RuleMustStapleUnsupported: {
		Title:   "OCSP Must-Staple is no longer issued",
		Summary: "Let's Encrypt rejects every order that asks for OCSP Must-Staple, so this certificate cannot renew.",
		Action:  "Run the fix to turn OCSP Must-Staple off, then reissue the certificate.",
	},
	RuleCADiscontinued: {
		Title:   "Buypass no longer issues certificates",
		Summary: "Buypass stopped issuing TLS certificates and its ACME directories are gone, so this certificate cannot renew.",
		Action:  "Switch the certificate to an ACME account of another certificate authority and reissue it.",
	},
	RuleAutoRenewalDisabled: {
		Title:   "Automatic renewal is off",
		Summary: "Certificate lifetimes are getting shorter, so a certificate that is not renewed automatically expires sooner.",
		Action:  "Run the fix to turn automatic renewal back on.",
	},
	RuleClientAuthEKURemoved: {
		Title:   "Client authentication usage is no longer issued",
		Summary: "The certificate is an upstream client certificate, but its CA no longer issues the TLS client authentication usage.",
		Action:  "Present a certificate issued for client authentication, such as one from a private CA, to these upstreams instead.",
	},
	RuleValidationUnavailable: {
		Title:   "DNS-01 validation is unavailable",
		Summary: "The DNS credential of this certificate is missing, or no enabled plugin provides its DNS provider.",
		Action:  "Choose an existing DNS credential, or install and enable the plugin that provides the DNS provider.",
	},
	RuleRenewalIntervalTooLong: {
		Title:   "Renewal threshold is too long for shorter lifetimes",
		Summary: "The renewal threshold is more than half of the shorter Let's Encrypt lifetime, so certificates renew before half of it has passed.",
		Action:  "Lower the certificate renewal threshold (RenewalInterval) to at most half of the new lifetime.",
	},
}

// Describe returns the English text of a rule.
func Describe(ruleID string) (Description, bool) {
	description, ok := descriptions[ruleID]
	return description, ok
}

// DocsAnchor returns the anchor of the section of a rule in the migration
// guide: the rule id with hyphens for underscores.
func DocsAnchor(ruleID string) string {
	return strings.ReplaceAll(ruleID, "_", "-")
}

// DocsURL returns the English migration guide section of a rule.
func DocsURL(ruleID string) string {
	return docsBaseURL + "#" + DocsAnchor(ruleID)
}
