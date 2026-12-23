package certificate

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/cert"
	"github.com/0xJacky/Nginx-UI/internal/helper"
	"github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/internal/middleware"
	"github.com/0xJacky/Nginx-UI/internal/site"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/go-acme/lego/v5/certcrypto"
	mcpgo "github.com/mark3labs/mcp-go/mcp"
	"github.com/spf13/cast"
	"github.com/uozi-tech/cosy/logger"
)

const certificateIssueToolName = "certificate_issue"

// defaultIssueWait is how long a call waits for the outcome before it hands
// the client the id to ask for it. It is well below the request timeout of
// common MCP clients. Most mistakes, such as a challenge that does not reach
// this server, show up within it.
const defaultIssueWait = 20 * time.Second

var (
	errIssueInDemo        = errors.New("issuing certificates is disabled in the demo")
	errIssueRunning       = errors.New("another certificate is being issued, wait until certificate_get no longer reports the state issuing")
	errInvalidName        = errors.New("argument 'name' must be the name of a configuration, not a path")
	errDomainsRequired    = errors.New("argument 'domains' is required")
	errWildcardNeedsDNS01 = errors.New("wildcard domains require challenge_method dns01")
	errIssueInterrupted   = errors.New("the issuance stopped because of an internal error, see the log of Nginx UI; check the certificate with certificate_list before trying again, the CA may have counted the order")
)

// Seams for tests. Production code must treat them as read-only.
var (
	issueWait        = defaultIssueWait
	issueCertificate = site.IssueCertificate
)

// issuing allows one issuance started over MCP at a time, so an agent that
// repeats a call cannot queue up orders against the rate limits of the CA.
var issuing sync.Mutex

var certificateIssueTool = mcpgo.NewTool(
	certificateIssueToolName,
	mcpgo.WithDescription("Issue a certificate from the configured ACME CA and turn on its automatic renewal. Every call places an order that counts against the rate limits of the CA: do not repeat it to poll, and fix the reported cause before trying again. The call waits a short time for the outcome. When it answers with the state issuing, the issuance continues in the background; call certificate_get with the returned id. The files are not added to any Nginx configuration: reference ssl_certificate_path and ssl_certificate_key_path in the site afterwards."),
	mcpgo.WithArray("domains", mcpgo.Required(), mcpgo.WithStringItems(), mcpgo.Description("Domain names or IP addresses the certificate covers")),
	mcpgo.WithString("name", mcpgo.Description("The site configuration the certificate belongs to, such as example.com. Defaults to the first domain, for a certificate that belongs to no site")),
	mcpgo.WithString("challenge_method", mcpgo.Enum(cert.HTTP01, cert.DNS01), mcpgo.Description("How the CA verifies the domains. http01 (default) needs the domains to reach this server on port 80. dns01 needs dns_credential_id and is required for wildcard domains")),
	mcpgo.WithNumber("dns_credential_id", mcpgo.Description("The id of a DNS credential stored in Nginx UI, for dns01")),
	mcpgo.WithString("key_type", mcpgo.Enum("EC256", "EC384", "RSA2048", "RSA3072", "RSA4096"), mcpgo.Description("Defaults to EC384")),
	mcpgo.WithNumber("acme_user_id", mcpgo.Description("The id of an ACME account stored in Nginx UI, instead of the default one")),
	mcpgo.WithBoolean("replace_existing", mcpgo.Description("Issue again although a usable certificate with this name and key type exists, or a certificate with another name covers the same domains with this key type or uses the same files. The files are replaced in place, so sites that use them serve the new certificate, with the new domains. To issue a certificate again, pass the name it was issued with")),
)

func handleCertificateIssue(ctx context.Context, request mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
	if middleware.DemoMode() {
		return nil, errIssueInDemo
	}

	args := request.GetArguments()
	name, payload, err := issuePayload(args)
	if err != nil {
		return nil, err
	}

	if !issuing.TryLock() {
		return nil, errIssueRunning
	}
	existing, err := existingCertificate(name, payload.KeyType)
	if err == nil {
		replace := mcp.GetBool(args, "replace_existing")
		err = checkReplacement(existing, payload, replace)
		if err == nil {
			err = checkOtherCertificates(existing, payload, replace)
		}
	}
	if err != nil {
		issuing.Unlock()
		return nil, err
	}

	type outcome struct {
		record *model.Cert
		err    error
	}
	done := make(chan outcome, 1)
	go func() {
		record, err := func() (*model.Cert, error) {
			// Released before the outcome is sent, so that a client can act on
			// it at once.
			defer issuing.Unlock()
			// A client that gives up does not cancel an order the CA already
			// counted.
			return issueRecovered(context.WithoutCancel(ctx), name, payload)
		}()
		if err != nil {
			logger.Errorf("Issuing the certificate of %s over MCP failed: %v", name, err)
		}
		done <- outcome{record, err}
	}()

	timer := time.NewTimer(issueWait)
	defer timer.Stop()
	select {
	case result := <-done:
		// Without a record the request was refused before it reached the CA.
		if result.record == nil {
			return nil, result.err
		}
		record, err := certificateByID(result.record.ID)
		if err != nil {
			return nil, err
		}
		return jsonResult(newCertificateView(record))
	case <-timer.C:
	case <-ctx.Done():
		return nil, ctx.Err()
	}

	record, err := existingCertificate(name, payload.KeyType)
	if err != nil {
		return nil, err
	}
	if record == nil {
		return nil, errIssueRunning
	}
	return jsonResult(newCertificateView(record))
}

// issueRecovered issues the certificate and turns a panic into an error. It
// runs in a goroutine of its own, where a panic would stop the whole process.
// The issuing code recovers from a panic during the order itself and records
// the certificate as issued, which is corrected here.
func issueRecovered(ctx context.Context, name string, payload *cert.ConfigPayload) (record *model.Cert, err error) {
	defer func() {
		if r := recover(); r != nil {
			logger.Errorf("Issuing the certificate of %s over MCP panicked: %v\n%s", name, r, debug.Stack())
			record, err = nil, errIssueInterrupted
			failInterrupted(name, payload.KeyType, cert.FailPendingCert)
		}
	}()
	record, err = issueCertificate(ctx, name, payload, nil)
	if err == nil && payload.Interrupted {
		failInterrupted(name, payload.KeyType, cert.MarkCertFailure)
		return nil, errIssueInterrupted
	}
	return record, err
}

// failInterrupted marks the record of an interrupted issuance as failed with
// mark. The cause of the interruption may hit it too, so it recovers on its own.
func failInterrupted(name string, keyType certcrypto.KeyType, mark func(id uint64, lastError string)) {
	defer func() {
		if r := recover(); r != nil {
			logger.Errorf("Marking the certificate of %s as failed panicked: %v\n%s", name, r, debug.Stack())
		}
	}()
	record, err := existingCertificate(name, keyType)
	if err != nil {
		logger.Errorf("Marking the certificate of %s as failed: %v", name, err)
		return
	}
	if record != nil {
		mark(record.ID, cert.ShortError(errIssueInterrupted))
	}
}

// issuePayload builds the request the certificate page would send.
func issuePayload(args map[string]any) (string, *cert.ConfigPayload, error) {
	domains := cast.ToStringSlice(args["domains"])
	if len(domains) == 0 {
		return "", nil, errDomainsRequired
	}

	keyType := certcrypto.KeyType(mcp.GetString(args, "key_type"))
	if keyType == "" {
		keyType = certcrypto.EC384
	}
	if !helper.IsValidKeyType(keyType) {
		return "", nil, fmt.Errorf("unknown key_type %q", keyType)
	}

	acmeUserID, err := acmeUserArgument(args["acme_user_id"])
	if err != nil {
		return "", nil, err
	}

	payload := &cert.ConfigPayload{
		ServerName:      domains,
		ChallengeMethod: mcp.GetString(args, "challenge_method"),
		KeyType:         helper.GetKeyType(keyType),
		DNSCredentialID: cast.ToUint64(args["dns_credential_id"]),
		ACMEUserID:      acmeUserID,
	}
	if err := cert.NormalizeAndValidateIdentifiers(payload); err != nil {
		return "", nil, err
	}
	if len(payload.ServerName) == 0 {
		return "", nil, errDomainsRequired
	}

	switch payload.ChallengeMethod {
	case cert.HTTP01:
		if slices.ContainsFunc(payload.ServerName, func(name string) bool { return strings.HasPrefix(name, "*.") }) {
			return "", nil, errWildcardNeedsDNS01
		}
		payload.DNSCredentialID = 0
	case cert.DNS01:
		if err := checkDNSCredential(payload.DNSCredentialID); err != nil {
			return "", nil, err
		}
	default:
		return "", nil, fmt.Errorf("unknown challenge_method %q", payload.ChallengeMethod)
	}

	name := strings.TrimSpace(mcp.GetString(args, "name"))
	if name == "" {
		name = payload.ServerName[0]
	}
	if name != filepath.Base(name) || name == "." || name == ".." || strings.ContainsAny(name, `/\`) {
		return "", nil, errInvalidName
	}
	payload.ConfigName = name
	return name, payload, nil
}

// acmeUserArgument returns the id of the ACME account to use, 0 for the default
// one. The issuing code falls back to the default account for an unknown id, so
// the id is checked here: the order would go to another account or CA than the
// client asked for.
func acmeUserArgument(value any) (uint64, error) {
	if value == nil {
		return 0, nil
	}
	id, err := cast.ToUint64E(value)
	if number, ok := value.(float64); err != nil || ok && number != float64(id) {
		return 0, fmt.Errorf("argument 'acme_user_id' must be the id of an ACME account, not %v", value)
	}
	if id == 0 {
		return 0, nil
	}

	u := query.AcmeUser
	users, err := u.Select(u.ID, u.Name).Order(u.ID).Find()
	if err != nil {
		return 0, err
	}
	choices := make([]string, 0, len(users))
	for _, user := range users {
		if user.ID == id {
			return id, nil
		}
		choices = append(choices, fmt.Sprintf("%d (%s)", user.ID, user.Name))
	}
	if len(choices) == 0 {
		return 0, fmt.Errorf("ACME account %d does not exist, and none is stored in Nginx UI; leave out acme_user_id to use the default one", id)
	}
	return 0, fmt.Errorf("ACME account %d does not exist; leave out acme_user_id to use the default one, or use one of: %s", id, strings.Join(choices, ", "))
}

// checkDNSCredential rejects a missing or unknown credential with the ones the
// client can choose from. Only their id, name and provider are named.
func checkDNSCredential(id uint64) error {
	d := query.DnsCredential
	credentials, err := d.Select(d.ID, d.Name, d.Provider).Order(d.ID).Find()
	if err != nil {
		return err
	}
	choices := make([]string, 0, len(credentials))
	for _, credential := range credentials {
		if id != 0 && credential.ID == id {
			return nil
		}
		choices = append(choices, fmt.Sprintf("%d (%s, %s)", credential.ID, credential.Name, credential.Provider))
	}
	if len(choices) == 0 {
		return errors.New("dns01 needs a DNS credential, and none is stored in Nginx UI")
	}
	return fmt.Errorf("dns01 needs dns_credential_id, one of: %s", strings.Join(choices, ", "))
}

// existingCertificate returns the record an issuance would write over, or nil.
func existingCertificate(name string, keyType certcrypto.KeyType) (*model.Cert, error) {
	c := query.Cert
	records, err := c.Where(c.Filename.Eq(name), c.KeyType.In(helper.GetKeyTypeAliasStrings(keyType)...)).Limit(1).Find()
	if err != nil || len(records) == 0 {
		return nil, err
	}
	return records[0], nil
}

// checkReplacement refuses an issuance that would waste an order or change the
// domains of a certificate in use without the client saying so.
func checkReplacement(existing *model.Cert, payload *cert.ConfigPayload, replace bool) error {
	if existing == nil {
		return nil
	}
	view := newCertificateView(existing)
	if view.State == cert.StateIssuing {
		return errIssueRunning
	}
	if replace || view.DaysLeft == nil || *view.DaysLeft < 0 {
		return nil
	}
	if view.State == cert.StateExpiring && cert.SameIdentifiers(existing.Domains, payload.ServerName) {
		return nil
	}
	return fmt.Errorf("certificate %d for %s is valid for %d more days; set replace_existing to issue it again for %s",
		existing.ID, strings.Join(view.Domains, ", "), *view.DaysLeft, strings.Join(payload.ServerName, ", "))
}

// checkOtherCertificates refuses an issuance that repeats the certificate of
// another record or writes over its files without the client saying so.
// existing is the record the issuance writes to, or nil for a new one.
func checkOtherCertificates(existing *model.Cert, payload *cert.ConfigPayload, replace bool) error {
	c := query.Cert
	// The key material is not needed, and a record whose key cannot be decrypted
	// must not block the issuance of other certificates.
	records, err := c.Omit(c.Resource, c.Log).Order(c.ID).Find()
	if err != nil {
		return err
	}

	// A copy, because the path getters store what they derive.
	target := &cert.ConfigPayload{ServerName: payload.ServerName, KeyType: payload.KeyType}
	if existing != nil {
		target.UseExistingCertificatePaths(existing.SSLCertificatePath, existing.SSLCertificateKeyPath)
	}

	for _, record := range records {
		if existing != nil && record.ID == existing.ID {
			continue
		}
		covered := record.GetKeyType() == payload.KeyType && coversExactly(record, payload.ServerName)
		if !covered && !usesFilesOf(record, target) {
			continue
		}
		view := newCertificateView(record)
		if view.State == cert.StateIssuing {
			return fmt.Errorf("certificate %d with the name %q: %w", record.ID, view.Name, errIssueRunning)
		}
		if replace {
			continue
		}
		if covered {
			return fmt.Errorf("certificate %d with the name %q already covers %s with the key type %s; use that certificate, or set replace_existing to issue another one",
				record.ID, view.Name, strings.Join(payload.ServerName, ", "), payload.KeyType)
		}
		return fmt.Errorf("certificate %d with the name %q uses the files this issuance would write, in %s; set replace_existing to write over them",
			record.ID, view.Name, filepath.Dir(target.GetCertificatePath()))
	}
	return nil
}

// usesFilesOf reports whether an issuance to target writes over the files of
// record, or over those record will get when it is issued.
func usesFilesOf(record *model.Cert, target *cert.ConfigPayload) bool {
	certificatePath, keyPath := record.SSLCertificatePath, record.SSLCertificateKeyPath
	if certificatePath == "" && keyPath == "" {
		if len(record.Domains) == 0 {
			return false
		}
		planned := &cert.ConfigPayload{ServerName: record.Domains, KeyType: record.GetKeyType()}
		certificatePath, keyPath = planned.GetCertificatePath(), planned.GetCertificateKeyPath()
	}
	return certificatePath != "" && filepath.Clean(certificatePath) == filepath.Clean(target.GetCertificatePath()) ||
		keyPath != "" && filepath.Clean(keyPath) == filepath.Clean(target.GetCertificateKeyPath())
}

// coversExactly reports whether record is a certificate for exactly these
// domains, by its own list or by its file: the record of an imported
// certificate names only one of its domains.
func coversExactly(record *model.Cert, domains []string) bool {
	if cert.SameIdentifiers(record.Domains, domains) {
		return true
	}
	info, _ := cert.GetCertInfo(record.SSLCertificatePath)
	return info != nil && cert.SameIdentifiers(append([]string{info.SubjectName}, info.SubjectAltNames...), domains)
}
