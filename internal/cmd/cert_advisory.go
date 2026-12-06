package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/certadvisory"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/gin-gonic/gin"
	cLogger "github.com/uozi-tech/cosy/logger"
	"github.com/urfave/cli/v3"
)

// ExitCodeAdvisoryFindings is the exit status of an audit that found at least
// one certificate advisory no ignore covers. Errors keep exit status 1.
const ExitCodeAdvisoryFindings = 3

// openCertDatabase loads the settings and opens the database. Test seam.
var openCertDatabase = openCertAdvisoryDatabase

// openCertAdvisoryDatabase opens the database for the advisory commands.
// Their standard output is a report that other programs read (audit --json),
// and both loggers write to os.Stdout: GORM every statement when RunMode is
// debug, the migrations included, and the application logger whatever is
// below an error, such as the debug lines of the configuration scan. They are
// pointed at standard error while they are set up. The report is written to
// command.Writer, which the CLI bound to standard output before the action.
func openCertAdvisoryDatabase(command *cli.Command) error {
	stdout := os.Stdout
	os.Stdout = os.Stderr
	defer func() { os.Stdout = stdout }()

	cLogger.DefaultGormLogger.Writer = log.New(os.Stderr, "\r\n", log.LstdFlags)
	// The logger built at package load holds the real standard output and
	// serves until initCertCommand has read the settings. Build one now.
	cLogger.Init(gin.DebugMode)
	return initCertCommand(command)
}

// certAdvisoryReport has the shape of GET /api/cert_advisories.
type certAdvisoryReport struct {
	Rules    []certadvisory.Rule         `json:"rules"`
	Findings []certadvisory.Finding      `json:"findings"`
	Ignores  []*model.CertAdvisoryIgnore `json:"ignores"`
	Counts   certadvisory.Counts         `json:"counts"`
}

func certAuditCommand() *cli.Command {
	return &cli.Command{
		Name:  "audit",
		Usage: "Check managed certificates for advisories, such as settings a CA no longer issues",
		Description: "Reads the database directly; the server does not have to run. Exits with status " +
			strconv.Itoa(ExitCodeAdvisoryFindings) + " when at least one advisory needs action, 0 when none does.",
		Flags: []cli.Flag{
			&cli.BoolFlag{Name: "json", Usage: "print the structure GET /api/cert_advisories returns"},
			&cli.StringSliceFlag{Name: "rule", Usage: "only report this rule id (repeat for several)"},
			&cli.BoolFlag{Name: "include-ignored", Usage: "also list ignored advisories"},
		},
		Action: AuditCertificates,
	}
}

func certIgnoreCommand() *cli.Command {
	return &cli.Command{
		Name:      "ignore",
		Usage:     "Ignore a certificate advisory until it is restored with unignore",
		UsageText: "nginx-ui cert ignore (--cert ID|NAME | --all-certs) --rule RULE [--reason TEXT]",
		Flags: append(advisorySelectorFlags(),
			&cli.StringFlag{Name: "reason", Usage: "why the advisory is ignored"},
		),
		Action: IgnoreCertificateAdvisory,
	}
}

func certUnignoreCommand() *cli.Command {
	return &cli.Command{
		Name:      "unignore",
		Usage:     "Restore an ignored certificate advisory",
		UsageText: "nginx-ui cert unignore (--cert ID|NAME | --all-certs) --rule RULE\n   nginx-ui cert unignore --id IGNORE_ID",
		Flags: append(advisorySelectorFlags(),
			&cli.Uint64Flag{Name: "id", Usage: "id of the ignore, as listed by audit --json"},
		),
		Action: UnignoreCertificateAdvisory,
	}
}

func certFixCommand() *cli.Command {
	return &cli.Command{
		Name:      "fix",
		Usage:     "Apply the automatic fix of a certificate advisory",
		UsageText: "nginx-ui cert fix --cert ID|NAME --rule " + certadvisory.RuleMustStapleUnsupported + "|" + certadvisory.RuleAutoRenewalDisabled,
		Flags: []cli.Flag{
			&cli.StringFlag{Name: "cert", Required: true, Usage: "certificate id or name"},
			&cli.StringFlag{Name: "rule", Required: true, Usage: "rule id"},
		},
		Action: FixCertificateAdvisory,
	}
}

func advisorySelectorFlags() []cli.Flag {
	return []cli.Flag{
		&cli.StringFlag{Name: "cert", Usage: "certificate id or name"},
		&cli.BoolFlag{Name: "all-certs", Usage: "apply the rule to every certificate (also the form for node level rules)"},
		&cli.StringFlag{Name: "rule", Usage: `rule id, or "*" with --cert for every rule of the certificate`},
	}
}

// AuditCertificates evaluates the advisories of every managed certificate.
func AuditCertificates(_ context.Context, command *cli.Command) error {
	ruleFilter, err := advisoryRuleFilter(command.StringSlice("rule"), certadvisory.Rules())
	if err != nil {
		return err
	}
	if err = openCertDatabase(command); err != nil {
		return err
	}

	result, err := certadvisory.Evaluate(certadvisory.Options{})
	if err != nil {
		return err
	}
	includeIgnored := command.Bool("include-ignored")
	evaluated, unchecked := withoutOfflineProviderChecks(result.Findings)
	findings, counts := filterAdvisoryFindings(evaluated, ruleFilter, includeIgnored)
	unchecked, _ = filterAdvisoryFindings(unchecked, ruleFilter, includeIgnored)

	report := certAdvisoryReport{
		Rules:    certadvisory.Rules(),
		Findings: findings,
		Ignores:  result.Ignores,
		Counts:   counts,
	}
	if command.Bool("json") {
		err = writeAdvisoryJSON(command.Writer, report)
	} else {
		err = writeAdvisoryTable(command.Writer, report)
	}
	if err != nil {
		return err
	}
	if len(unchecked) > 0 {
		_, _ = fmt.Fprintf(command.ErrWriter,
			"Note: %s was not checked for whether an enabled plugin provides the DNS provider of %d DNS-01 certificate(s): "+
				"plugins are only loaded by the running server. Run \"nginx-ui ctl certificates audit\" to include that check.\n",
			certadvisory.RuleValidationUnavailable, len(unchecked))
	}
	return advisoryExitStatus(counts)
}

// withoutOfflineProviderChecks takes out the validation_unavailable findings
// that blame a missing DNS provider. The providers come from plugins, which
// only the running server loads, so this process cannot tell a missing
// provider from one a plugin offers. A missing DNS credential is read from the
// database and stays.
func withoutOfflineProviderChecks(findings []certadvisory.Finding) (kept, unchecked []certadvisory.Finding) {
	kept = make([]certadvisory.Finding, 0, len(findings))
	for _, finding := range findings {
		if finding.RuleID == certadvisory.RuleValidationUnavailable &&
			finding.Details["reason"] == certadvisory.ReasonDNSProviderUnavailable {
			unchecked = append(unchecked, finding)
			continue
		}
		kept = append(kept, finding)
	}
	return kept, unchecked
}

// advisoryRuleFilter checks the rule ids of --rule. An empty filter keeps
// every rule.
func advisoryRuleFilter(values []string, rules []certadvisory.Rule) (map[string]bool, error) {
	filter := make(map[string]bool, len(values))
	for _, value := range values {
		ruleID := strings.TrimSpace(value)
		if ruleID == "" {
			continue
		}
		if !slices.ContainsFunc(rules, func(rule certadvisory.Rule) bool { return rule.ID == ruleID }) {
			return nil, fmt.Errorf("unknown rule %q; known rules: %s", ruleID, strings.Join(advisoryRuleIDs(rules), ", "))
		}
		filter[ruleID] = true
	}
	return filter, nil
}

func advisoryRuleIDs(rules []certadvisory.Rule) []string {
	ids := make([]string, 0, len(rules))
	for _, rule := range rules {
		ids = append(ids, rule.ID)
	}
	return ids
}

// filterAdvisoryFindings keeps the findings of the filtered rules and counts
// them, ignored ones included, the way the API counts. Ignored findings are
// only listed when asked for.
func filterAdvisoryFindings(findings []certadvisory.Finding, ruleFilter map[string]bool, includeIgnored bool) ([]certadvisory.Finding, certadvisory.Counts) {
	var counts certadvisory.Counts
	visible := make([]certadvisory.Finding, 0, len(findings))
	for _, finding := range findings {
		if len(ruleFilter) > 0 && !ruleFilter[finding.RuleID] {
			continue
		}
		if finding.Ignored {
			counts.Ignored++
		} else {
			counts.NeedsAction++
		}
		if includeIgnored || !finding.Ignored {
			visible = append(visible, finding)
		}
	}
	return visible, counts
}

// advisoryExitStatus fails with ExitCodeAdvisoryFindings, and no message,
// when an advisory needs action.
func advisoryExitStatus(counts certadvisory.Counts) error {
	if counts.NeedsAction > 0 {
		return cli.Exit("", ExitCodeAdvisoryFindings)
	}
	return nil
}

func writeAdvisoryJSON(w io.Writer, report certAdvisoryReport) error {
	encoder := json.NewEncoder(w)
	encoder.SetIndent("", "  ")
	return encoder.Encode(report)
}

// writeAdvisoryTable prints one row per finding, grouped by certificate in the
// order of the evaluation, then what to do once per rule.
func writeAdvisoryTable(w io.Writer, report certAdvisoryReport) error {
	if len(report.Findings) == 0 {
		message := "No certificate advisory needs action."
		if report.Counts.Ignored > 0 {
			message += fmt.Sprintf(" %d ignored, list them with --include-ignored.", report.Counts.Ignored)
		}
		_, err := fmt.Fprintln(w, message)
		return err
	}

	table := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(table, "CERTIFICATE\tRULE\tSEVERITY\tSTATE\tFIX\tSUMMARY")
	var previous string
	var ruleIDs []string
	for _, finding := range report.Findings {
		certificate := advisoryCertificateLabel(finding)
		if certificate == previous {
			certificate = ""
		} else {
			previous = certificate
		}
		description, _ := certadvisory.Describe(finding.RuleID)
		_, _ = fmt.Fprintf(table, "%s\t%s\t%s\t%s\t%s\t%s\n",
			certificate, finding.RuleID, finding.Severity, advisoryStateLabel(finding), finding.Fix, description.Summary)
		if !slices.Contains(ruleIDs, finding.RuleID) {
			ruleIDs = append(ruleIDs, finding.RuleID)
		}
	}
	if err := table.Flush(); err != nil {
		return err
	}

	_, _ = fmt.Fprintln(w, "\nWhat to do:")
	for _, ruleID := range ruleIDs {
		description, _ := certadvisory.Describe(ruleID)
		_, _ = fmt.Fprintf(w, "  %s (%s)\n    %s\n    %s\n", description.Title, ruleID, description.Action, certadvisory.DocsURL(ruleID))
	}
	_, err := fmt.Fprintf(w, "\n%d need action, %d ignored.\n", report.Counts.NeedsAction, report.Counts.Ignored)
	return err
}

func advisoryCertificateLabel(finding certadvisory.Finding) string {
	if finding.CertID == 0 {
		return "(node)"
	}
	return fmt.Sprintf("%s (#%d)", finding.CertName, finding.CertID)
}

func advisoryStateLabel(finding certadvisory.Finding) string {
	var label string
	switch {
	case finding.EffectiveFrom == nil:
		label = string(finding.State)
	case finding.State == certadvisory.StateUpcoming:
		label = "from " + finding.EffectiveFrom.Format(time.DateOnly)
	default:
		label = "since " + finding.EffectiveFrom.Format(time.DateOnly)
	}
	if finding.Ignored {
		label += fmt.Sprintf(", ignored (#%d)", finding.IgnoreID)
	}
	return label
}

// advisorySelector names what an ignore covers. An empty Cert means every
// certificate, which is also how a node level rule is addressed.
type advisorySelector struct {
	Cert   string
	RuleID string
}

func parseAdvisorySelector(cert string, allCerts bool, ruleID string) (advisorySelector, error) {
	cert, ruleID = strings.TrimSpace(cert), strings.TrimSpace(ruleID)
	switch {
	case ruleID == "":
		return advisorySelector{}, errors.New("--rule is required")
	case cert != "" && allCerts:
		return advisorySelector{}, errors.New("use only one of --cert and --all-certs")
	case cert == "" && !allCerts:
		return advisorySelector{}, errors.New("use --cert for one certificate or --all-certs for every certificate")
	case ruleID == model.CertAdvisoryRuleAll && cert == "":
		return advisorySelector{}, errors.New(`--rule "*" covers every rule of one certificate and needs --cert`)
	}
	return advisorySelector{Cert: cert, RuleID: ruleID}, nil
}

func advisorySelectorFromCommand(command *cli.Command) (advisorySelector, error) {
	return parseAdvisorySelector(command.String("cert"), command.Bool("all-certs"), command.String("rule"))
}

// findCertificate resolves --cert: a certificate id, else a name. A
// certificate without a name goes by its first domain, as audit lists it.
func findCertificate(selector string) (*model.Cert, error) {
	selector = strings.TrimSpace(selector)
	if id, err := strconv.ParseUint(selector, 10, 64); err == nil {
		certModel, err := certByID(id)
		if err != nil || certModel != nil {
			return certModel, err
		}
	}

	certs, err := query.Cert.Find()
	if err != nil {
		return nil, err
	}
	var matches []*model.Cert
	for _, c := range certs {
		if c.Name == selector || (c.Name == "" && len(c.Domains) > 0 && c.Domains[0] == selector) {
			matches = append(matches, c)
		}
	}
	switch len(matches) {
	case 0:
		return nil, fmt.Errorf("no certificate has the id or name %q", selector)
	case 1:
		return matches[0], nil
	default:
		ids := make([]string, 0, len(matches))
		for _, c := range matches {
			ids = append(ids, "#"+strconv.FormatUint(c.ID, 10))
		}
		return nil, fmt.Errorf("%d certificates are named %q (%s); use the id", len(matches), selector, strings.Join(ids, ", "))
	}
}

// certByID returns the certificate with the id, nil when there is none. Find
// keeps a missing row out of the query log, unlike First.
func certByID(id uint64) (*model.Cert, error) {
	q := query.Cert
	certs, err := q.Where(q.ID.Eq(id)).Limit(1).Find()
	if err != nil || len(certs) == 0 {
		return nil, err
	}
	return certs[0], nil
}

func certificateLabel(c *model.Cert) string {
	name := c.Name
	if name == "" && len(c.Domains) > 0 {
		name = c.Domains[0]
	}
	return fmt.Sprintf("certificate %q (#%d)", name, c.ID)
}

// describeIgnoreTarget tells what an ignore covers. certModel is nil for an
// ignore of every certificate, or when its certificate is gone.
func describeIgnoreTarget(certID uint64, certModel *model.Cert, ruleID string) string {
	certificate := fmt.Sprintf("certificate #%d", certID)
	if certModel != nil {
		certificate = certificateLabel(certModel)
	}
	switch {
	case certID != 0 && ruleID == model.CertAdvisoryRuleAll:
		return "every advisory of " + certificate
	case certID != 0:
		return ruleID + " of " + certificate
	}
	if rule, ok := certadvisory.RuleByID(ruleID); ok && rule.Scope == certadvisory.ScopeNode {
		return ruleID + " (node level)"
	}
	return ruleID + " for every certificate"
}

// resolveAdvisorySelector returns the certificate of a selector, nil for
// every certificate.
func resolveAdvisorySelector(selector advisorySelector) (uint64, *model.Cert, error) {
	if selector.Cert == "" {
		return 0, nil, nil
	}
	certModel, err := findCertificate(selector.Cert)
	if err != nil {
		return 0, nil, err
	}
	return certModel.ID, certModel, nil
}

// findIgnore returns the ignore of a certificate and rule, nil when there is
// none.
func findIgnore(certID uint64, ruleID string) (*model.CertAdvisoryIgnore, error) {
	q := query.CertAdvisoryIgnore
	return firstIgnore(q.Where(q.CertID.Eq(certID), q.RuleID.Eq(ruleID)).Limit(1).Find())
}

func ignoreByID(id uint64) (*model.CertAdvisoryIgnore, error) {
	q := query.CertAdvisoryIgnore
	return firstIgnore(q.Where(q.ID.Eq(id)).Limit(1).Find())
}

func firstIgnore(ignores []*model.CertAdvisoryIgnore, err error) (*model.CertAdvisoryIgnore, error) {
	if err != nil || len(ignores) == 0 {
		return nil, err
	}
	return ignores[0], nil
}

// IgnoreCertificateAdvisory stores an ignore.
func IgnoreCertificateAdvisory(_ context.Context, command *cli.Command) error {
	selector, err := advisorySelectorFromCommand(command)
	if err != nil {
		return err
	}
	if err = openCertDatabase(command); err != nil {
		return err
	}
	certID, certModel, err := resolveAdvisorySelector(selector)
	if err != nil {
		return err
	}
	target := describeIgnoreTarget(certID, certModel, selector.RuleID)

	existing, err := findIgnore(certID, selector.RuleID)
	if err != nil {
		return err
	}
	if existing != nil {
		_, err = fmt.Fprintf(command.Writer, "Already ignored: %s (ignore #%d).\n", target, existing.ID)
		return err
	}

	ignore, err := certadvisory.AddIgnore(certadvisory.IgnoreRequest{
		CertID: certID,
		RuleID: selector.RuleID,
		Reason: command.String("reason"),
	}, 0)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(command.Writer, "Ignored %s (ignore #%d). It stays ignored until \"nginx-ui cert unignore --id %d\".\n",
		target, ignore.ID, ignore.ID)
	return err
}

// UnignoreCertificateAdvisory removes an ignore, by id or by what it covers.
func UnignoreCertificateAdvisory(_ context.Context, command *cli.Command) error {
	id := command.Uint64("id")
	var selector advisorySelector
	if id != 0 {
		if command.String("cert") != "" || command.Bool("all-certs") || command.String("rule") != "" {
			return errors.New("use either --id or --cert/--all-certs with --rule")
		}
	} else {
		var err error
		if selector, err = advisorySelectorFromCommand(command); err != nil {
			return err
		}
	}
	if err := openCertDatabase(command); err != nil {
		return err
	}

	var ignore *model.CertAdvisoryIgnore
	var certModel *model.Cert
	if id != 0 {
		var err error
		if ignore, err = ignoreByID(id); err != nil {
			return err
		}
		if ignore == nil {
			return fmt.Errorf("no ignore has the id %d", id)
		}
		if ignore.CertID != 0 {
			// A missing certificate is described by its id.
			certModel, _ = certByID(ignore.CertID)
		}
	} else {
		certID, resolved, err := resolveAdvisorySelector(selector)
		if err != nil {
			return err
		}
		certModel = resolved
		if ignore, err = findIgnore(certID, selector.RuleID); err != nil {
			return err
		}
		if ignore == nil {
			return fmt.Errorf("%s is not ignored; \"nginx-ui cert audit --include-ignored\" lists the ignored advisories",
				describeIgnoreTarget(certID, certModel, selector.RuleID))
		}
	}

	if err := certadvisory.RemoveIgnore(ignore.ID); err != nil {
		return err
	}
	_, err := fmt.Fprintf(command.Writer, "Restored %s (removed ignore #%d).\n",
		describeIgnoreTarget(ignore.CertID, certModel, ignore.RuleID), ignore.ID)
	return err
}

// FixCertificateAdvisory applies the automatic fix of an advisory.
func FixCertificateAdvisory(_ context.Context, command *cli.Command) error {
	ruleID := strings.TrimSpace(command.String("rule"))
	if err := openCertDatabase(command); err != nil {
		return err
	}
	certModel, err := findCertificate(command.String("cert"))
	if err != nil {
		return err
	}
	result, err := certadvisory.ApplyFix(certModel.ID, ruleID)
	if err != nil {
		return err
	}

	done := "applied the fix"
	switch ruleID {
	case certadvisory.RuleMustStapleUnsupported:
		done = "turned OCSP Must-Staple off"
	case certadvisory.RuleAutoRenewalDisabled:
		done = "turned automatic renewal on"
	}
	if _, err = fmt.Fprintf(command.Writer, "Fixed %s of %s: %s.\n", ruleID, certificateLabel(certModel), done); err != nil {
		return err
	}
	if result.ReissueRequired {
		_, err = fmt.Fprintln(command.Writer,
			"A reissue is still required: the current certificate keeps the old setting until it is issued again. "+
				"Issue it again with Renew now in the certificate editor of the web interface.")
	}
	return err
}
