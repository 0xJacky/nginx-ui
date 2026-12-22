package certificate

import (
	"encoding/json"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/cert"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
	mcpgo "github.com/mark3labs/mcp-go/mcp"
)

// certificateView is what the tools tell about a certificate. The fields are
// listed one by one instead of embedding the record, so a field added there
// never reaches an MCP client unnoticed.
type certificateView struct {
	ID uint64 `json:"id"`
	// Name is the configuration the certificate was issued for, or the first
	// domain of one that belongs to no site.
	Name            string   `json:"name"`
	Domains         []string `json:"domains"`
	KeyType         string   `json:"key_type"`
	ChallengeMethod string   `json:"challenge_method,omitempty"`
	DNSCredentialID uint64   `json:"dns_credential_id,omitempty"`
	// State is valid, expiring, expired, failed, issuing, not_issued or
	// manual.
	State              cert.State         `json:"state"`
	RenewalMethod      cert.RenewalMethod `json:"renewal_method"`
	AutoRenewal        bool               `json:"auto_renewal"`
	Issuer             string             `json:"issuer,omitempty"`
	NotBefore          *time.Time         `json:"not_before,omitempty"`
	NotAfter           *time.Time         `json:"not_after,omitempty"`
	DaysLeft           *int               `json:"days_left,omitempty"`
	RenewAt            *time.Time         `json:"renew_at,omitempty"`
	LastAttemptAt      *time.Time         `json:"last_attempt_at,omitempty"`
	LastError          string             `json:"last_error,omitempty"`
	CertificatePath    string             `json:"ssl_certificate_path,omitempty"`
	CertificateKeyPath string             `json:"ssl_certificate_key_path,omitempty"`
}

func newCertificateView(record *model.Cert) certificateView {
	info, _ := cert.GetCertInfo(record.SSLCertificatePath)
	overview := cert.BuildOverview(record, info, time.Now(), settings.CertSettings.GetCertRenewalInterval())

	name := record.Filename
	if name == "" {
		name = record.Name
	}
	view := certificateView{
		ID:                 record.ID,
		Name:               name,
		Domains:            record.Domains,
		KeyType:            string(record.GetKeyType()),
		ChallengeMethod:    record.ChallengeMethod,
		DNSCredentialID:    record.DnsCredentialID,
		State:              overview.State,
		RenewalMethod:      overview.RenewalMethod,
		AutoRenewal:        record.AutoCert == model.AutoCertEnabled || record.AutoCert == model.AutoCertSelfSigned,
		DaysLeft:           overview.DaysLeft,
		RenewAt:            overview.RenewAt,
		LastAttemptAt:      overview.LastRenewalAt,
		LastError:          overview.LastRenewalError,
		CertificatePath:    record.SSLCertificatePath,
		CertificateKeyPath: record.SSLCertificateKeyPath,
	}
	if info != nil {
		view.Issuer = info.IssuerName
		view.NotBefore = &info.NotBefore
		view.NotAfter = &info.NotAfter
		if len(view.Domains) == 0 {
			view.Domains = info.SubjectAltNames
		}
	}
	return view
}

func jsonResult(value any) (*mcpgo.CallToolResult, error) {
	content, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	return mcpgo.NewToolResultText(string(content)), nil
}
