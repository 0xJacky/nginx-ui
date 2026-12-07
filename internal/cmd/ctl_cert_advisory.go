package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"github.com/0xJacky/Nginx-UI/internal/certadvisory"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/urfave/cli/v3"
)

// ctlCertAdvisoryCommands are the certificate advisory commands of
// "nginx-ui ctl certificates". They print the API responses as JSON. Unlike
// "nginx-ui cert", --cert takes a certificate id only.
func ctlCertAdvisoryCommands() []*cli.Command {
	// Flags keep their parsed value, so every command gets its own.
	selectorFlags := func(more cli.Flag) []cli.Flag {
		return []cli.Flag{
			&cli.StringFlag{Name: "cert", Usage: "certificate id"},
			&cli.BoolFlag{Name: "all-certs", Usage: "apply the rule to every certificate (also the form for node level rules)"},
			&cli.StringFlag{Name: "rule", Usage: `rule id, or "*" with --cert for every rule of the certificate`},
			more,
		}
	}
	return []*cli.Command{
		{
			Name:  "audit",
			Usage: "List certificate advisories",
			Description: "Prints GET /api/cert_advisories. Exits with status " + strconv.Itoa(ExitCodeAdvisoryFindings) +
				" when at least one advisory needs action, 0 when none does.",
			Flags: []cli.Flag{
				&cli.BoolFlag{Name: "include-ignored", Usage: "also list ignored advisories"},
			},
			Action: ctlAuditCertAdvisories,
		},
		{
			Name:      "ignore",
			Usage:     "Ignore a certificate advisory until it is restored with unignore",
			UsageText: "nginx-ui ctl certificates ignore (--cert ID | --all-certs) --rule RULE [--reason TEXT]",
			Flags:     selectorFlags(&cli.StringFlag{Name: "reason", Usage: "why the advisory is ignored"}),
			Action:    ctlIgnoreCertAdvisory,
		},
		{
			Name:      "unignore",
			Usage:     "Restore an ignored certificate advisory",
			UsageText: "nginx-ui ctl certificates unignore (--cert ID | --all-certs) --rule RULE\n   nginx-ui ctl certificates unignore --id IGNORE_ID",
			Flags:     selectorFlags(&cli.Uint64Flag{Name: "id", Usage: "id of the ignore"}),
			Action:    ctlUnignoreCertAdvisory,
		},
		{
			Name:      "fix",
			Usage:     "Apply the automatic fix of a certificate advisory",
			UsageText: "nginx-ui ctl certificates fix --cert ID --rule RULE",
			Flags: []cli.Flag{
				&cli.StringFlag{Name: "cert", Required: true, Usage: "certificate id"},
				&cli.StringFlag{Name: "rule", Required: true, Usage: "rule id"},
			},
			Action: ctlFixCertAdvisory,
		},
	}
}

// newCtlCommandClient builds the API client and prints to the writer of the
// command.
func newCtlCommandClient(command *cli.Command) (*ctlClient, error) {
	client, err := newCtlClient(command)
	if err != nil {
		return nil, err
	}
	client.stdout = command.Writer
	return client, nil
}

// ctlCertID parses --cert, which is an id here: resolving names needs the
// database, which only "nginx-ui cert" reads.
func ctlCertID(value string) (uint64, error) {
	if value == "" {
		return 0, nil
	}
	id, err := strconv.ParseUint(value, 10, 64)
	if err != nil || id == 0 {
		return 0, fmt.Errorf("--cert takes a certificate id here, not %q", value)
	}
	return id, nil
}

func ctlAuditCertAdvisories(ctx context.Context, command *cli.Command) error {
	client, err := newCtlCommandClient(command)
	if err != nil {
		return err
	}
	apiPath := "cert_advisories"
	if command.Bool("include-ignored") {
		apiPath += "?include_ignored=true"
	}
	body, err := client.do(ctx, http.MethodGet, apiPath, nil)
	if err != nil {
		return err
	}
	var report struct {
		Counts certadvisory.Counts `json:"counts"`
	}
	if err = json.Unmarshal(body, &report); err != nil {
		return errors.New("Nginx UI API returned an unexpected non-JSON response")
	}
	if err = writeCLIResponse(client.stdout, body); err != nil {
		return err
	}
	return advisoryExitStatus(report.Counts)
}

func ctlIgnoreCertAdvisory(ctx context.Context, command *cli.Command) error {
	selector, err := advisorySelectorFromCommand(command)
	if err != nil {
		return err
	}
	certID, err := ctlCertID(selector.Cert)
	if err != nil {
		return err
	}
	client, err := newCtlCommandClient(command)
	if err != nil {
		return err
	}
	body, err := client.do(ctx, http.MethodPost, "cert_advisories/ignores", certadvisory.IgnoreRequest{
		CertID: certID,
		RuleID: selector.RuleID,
		Reason: command.String("reason"),
	})
	if err != nil {
		return err
	}
	return writeCLIResponse(client.stdout, body)
}

func ctlUnignoreCertAdvisory(ctx context.Context, command *cli.Command) error {
	id := command.Uint64("id")
	var selector advisorySelector
	var certID uint64
	if id != 0 {
		if command.String("cert") != "" || command.Bool("all-certs") || command.String("rule") != "" {
			return errors.New("use either --id or --cert/--all-certs with --rule")
		}
	} else {
		var err error
		if selector, err = advisorySelectorFromCommand(command); err != nil {
			return err
		}
		if certID, err = ctlCertID(selector.Cert); err != nil {
			return err
		}
	}

	client, err := newCtlCommandClient(command)
	if err != nil {
		return err
	}
	if id == 0 {
		body, err := client.do(ctx, http.MethodGet, "cert_advisories", nil)
		if err != nil {
			return err
		}
		if id, err = ignoreIDFromReport(body, certID, selector.RuleID); err != nil {
			return err
		}
	}
	body, err := client.do(ctx, http.MethodDelete, "cert_advisories/ignores/"+strconv.FormatUint(id, 10), nil)
	if err != nil {
		return err
	}
	return writeCLIResponse(client.stdout, body)
}

// ignoreIDFromReport finds the ignore of a certificate and rule in a GET
// /api/cert_advisories response.
func ignoreIDFromReport(body []byte, certID uint64, ruleID string) (uint64, error) {
	var report struct {
		Ignores []*model.CertAdvisoryIgnore `json:"ignores"`
	}
	if err := json.Unmarshal(body, &report); err != nil {
		return 0, errors.New("Nginx UI API returned an unexpected non-JSON response")
	}
	for _, ignore := range report.Ignores {
		if ignore.CertID == certID && ignore.RuleID == ruleID {
			return ignore.ID, nil
		}
	}
	return 0, fmt.Errorf("%s is not ignored", describeIgnoreTarget(certID, nil, ruleID))
}

func ctlFixCertAdvisory(ctx context.Context, command *cli.Command) error {
	certID, err := ctlCertID(command.String("cert"))
	if err != nil {
		return err
	}
	client, err := newCtlCommandClient(command)
	if err != nil {
		return err
	}
	apiPath := "certs/" + strconv.FormatUint(certID, 10) + "/advisories/" + url.PathEscape(command.String("rule")) + "/fix"
	body, err := client.do(ctx, http.MethodPost, apiPath, nil)
	if err != nil {
		return err
	}
	if err = writeCLIResponse(client.stdout, body); err != nil {
		return err
	}
	var result certadvisory.FixResult
	if json.Unmarshal(body, &result) == nil && result.ReissueRequired {
		_, _ = fmt.Fprintln(command.ErrWriter,
			"A reissue is still required: the current certificate keeps the old setting until it is issued again.")
	}
	return nil
}
