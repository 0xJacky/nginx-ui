package certificate

import (
	"net/http"

	"github.com/0xJacky/Nginx-UI/internal/certadvisory"
	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/gin-gonic/gin"
	"github.com/spf13/cast"
	"github.com/uozi-tech/cosy"
)

// CertAdvisoriesResponse is the answer of GET /cert_advisories.
type CertAdvisoriesResponse struct {
	Rules    []certadvisory.Rule         `json:"rules"`
	Findings []certadvisory.Finding      `json:"findings"`
	Ignores  []*model.CertAdvisoryIgnore `json:"ignores"`
	Counts   certadvisory.Counts         `json:"counts"`
}

// GetCertAdvisories lists the advisories of every managed certificate and of
// the node. Ignored findings are only listed with include_ignored=true, the
// counts always cover both.
func GetCertAdvisories(c *gin.Context) {
	result, err := certadvisory.Evaluate(certadvisory.Options{Now: overviewNow()})
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	findings := result.Visible(cast.ToBool(c.Query("include_ignored")))
	if internalmcp.IsReadOnlyServiceTokenRequest(c) {
		findings = hideAdvisorySecrets(findings)
	}
	c.JSON(http.StatusOK, CertAdvisoriesResponse{
		Rules:    certadvisory.Rules(),
		Findings: findings,
		Ignores:  result.Ignores,
		Counts:   result.Counts(),
	})
}

// AddCertAdvisoryIgnore ignores one rule of a certificate, every rule of a
// certificate (rule_id "*") or one rule for every certificate (cert_id 0).
func AddCertAdvisoryIgnore(c *gin.Context) {
	var json certadvisory.IgnoreRequest
	if !cosy.BindAndValid(c, &json) {
		return
	}

	var userID uint64
	if user, ok := c.Get("user"); ok {
		if u, valid := user.(*model.User); valid && u != nil {
			userID = u.ID
		}
	}

	ignore, err := certadvisory.AddIgnore(json, userID)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	c.JSON(http.StatusOK, ignore)
}

// RemoveCertAdvisoryIgnore deletes an ignore.
func RemoveCertAdvisoryIgnore(c *gin.Context) {
	if err := certadvisory.RemoveIgnore(cast.ToUint64(c.Param("id"))); err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "ok"})
}

// FixCertAdvisory applies the automatic fix of an advisory the certificate
// currently has.
func FixCertAdvisory(c *gin.Context) {
	result, err := certadvisory.ApplyFix(cast.ToUint64(c.Param("id")), c.Param("rule_id"))
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}
