package certificate

import (
	"github.com/0xJacky/Nginx-UI/internal/middleware"
	"github.com/gin-gonic/gin"
)

func InitDNSCredentialRouter(r *gin.RouterGroup) {
	r.GET("dns_credentials", GetDnsCredentialList)
	r.GET("dns_credentials/:id", GetDnsCredential)
	o := r.Group("", middleware.RequireSecureSession())
	{
		o.POST("dns_credentials", AddDnsCredential)
		o.POST("dns_credentials/:id", EditDnsCredential)
		o.DELETE("dns_credentials/:id", DeleteDnsCredential)
		o.PATCH("dns_credentials/:id", RecoverDnsCredential)
	}
}

func InitCertificateRouter(r *gin.RouterGroup) {
	r.GET("certs", GetCertList)
	r.GET("certs/:id", GetCert)
	r.POST("certs/:id/download", DownloadCert)
	r.POST("cert_recommendation", RecommendCert)
	r.GET("certificate/dns_providers", GetDNSProvidersList)
	r.GET("certificate/dns_provider/:code", GetDNSProvider)
	r.GET("certificate/challenge_methods", GetChallengeMethods)
	r.GET("cert_advisories", GetCertAdvisories)
	o := r.Group("", middleware.RequireSecureSession())
	{
		o.POST("certs", AddCert)
		o.POST("certs/:id", ModifyCert)
		o.DELETE("certs/:id", RemoveCert)
		o.POST("certs/:id/auto_renewal", SetCertAutoRenewal)
		// The listing prepares the change, so it needs what the change needs.
		o.GET("certs/:id/replace_targets", GetReplaceTargets)
		o.POST("certs/:id/replace", ReplaceOnTargets)
		o.POST("certs/:id/advisories/:rule_id/fix", FixCertAdvisory)
		o.POST("cert_advisories/ignores", AddCertAdvisoryIgnore)
		o.DELETE("cert_advisories/ignores/:id", RemoveCertAdvisoryIgnore)
		o.POST("cert_import", ImportExistingCert)
		o.POST("cert_discover_new", DiscoverNewCerts)
		o.POST("cert_parse_archive", ParseCertificateArchive)
		o.PUT("cert_sync", SyncCertificate)
		o.POST("cert_sync/paths", SyncCertificatePaths)
		o.DELETE("cert_sync", RemoveSyncedCertificate)
		o.POST("self_signed_cert", GenerateSelfSignedCert)
		o.POST("self_signed_cert/:id", ModifySelfSignedCert)
	}
}

func InitCertificateWebSocketRouter(r *gin.RouterGroup) {
	// Issuing and revoking talk to a real ACME CA, so they stay closed in demo mode.
	o := r.Group("", middleware.RequireSecureSession(), middleware.RejectInDemo())
	{
		o.GET("domain/:name/cert", IssueCert)
		o.GET("nodes/:id/domain/:name/cert", IssueCertForNode)
		o.GET("certs/:id/revoke", RevokeCert)
	}
}

func InitAcmeUserRouter(r *gin.RouterGroup) {
	r.GET("acme_users", GetAcmeUserList)
	r.GET("acme_users/:id", GetAcmeUser)
	// The stored EAB credentials are revealed on the same terms as a node's
	// secret: to an interactive administrator with a verified secure session.
	r.GET("acme_users/:id/eab", middleware.RequireInteractiveUser(), middleware.RequireSecureSession(), RevealAcmeUserEAB)
	o := r.Group("", middleware.RequireSecureSession())
	{
		// Adding, changing and registering a user send requests to its CA, so
		// they stay closed in demo mode.
		o.POST("acme_users", middleware.RejectInDemo(), CreateAcmeUser)
		o.POST("acme_users/:id", middleware.RejectInDemo(), ModifyAcmeUser)
		o.POST("acme_users/:id/register", middleware.RejectInDemo(), RegisterAcmeUser)
		o.DELETE("acme_users/:id", DestroyAcmeUser)
		o.PATCH("acme_users/:id", RecoverAcmeUser)
	}
}
