package certificate

import (
	"net/http"
	"strings"

	"github.com/0xJacky/Nginx-UI/api/audit"
	"github.com/0xJacky/Nginx-UI/internal/middleware"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/spf13/cast"
	"github.com/uozi-tech/cosy"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// eabCredentialFields are the request and response fields of the EAB
// credentials of an ACME user.
var eabCredentialFields = []string{"eab_key_id", "eab_hmac_key"}

// newAcmeUserResponse is an ACME user as every answer carries it. The EAB
// credentials are stored secrets: a stored one is answered as the redaction
// placeholder, for every caller, so the edit form knows it is there without
// receiving it. RevealAcmeUserEAB hands them back behind a verified secure
// session, like a node's secret. The account a CA returned may repeat the
// binding the user registered with, whose header names the key ID, so it is
// left out as well.
func newAcmeUserResponse(user *model.AcmeUser) model.AcmeUser {
	response := *user
	response.EABKeyID = redactedEABCredential(user.EABKeyID)
	response.EABHMACKey = redactedEABCredential(user.EABHMACKey)
	response.Registration.Body.ExternalAccountBinding = nil
	return response
}

func redactedEABCredential(value string) string {
	if value == "" {
		return ""
	}
	return settings.RedactedSensitiveValue
}

// respondWithAcmeUser answers a create or modify with the stored user, its
// EAB credentials redacted.
func respondWithAcmeUser(core *cosy.Ctx[model.AcmeUser]) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.JSON(http.StatusOK, newAcmeUserResponse(&core.Model))
	}
}

// keepStoredEABCredentials drops from a create or modify an EAB credential
// that is empty or is the redaction placeholder the edit form sends back, so
// the stored value is kept, as for a node's secret, and the placeholder is
// never stored as a credential. Any other value replaces the stored one.
func keepStoredEABCredentials(ctx *cosy.Ctx[model.AcmeUser]) {
	for _, field := range eabCredentialFields {
		value, ok := ctx.Payload[field]
		if !ok {
			continue
		}
		text, isText := value.(string)
		if value == nil || isText && isKeptEABCredential(text) {
			delete(ctx.Payload, field)
		}
	}
}

func isKeptEABCredential(value string) bool {
	value = strings.TrimSpace(value)
	return value == "" || value == settings.RedactedSensitiveValue
}

func GetAcmeUser(c *gin.Context) {
	u := query.AcmeUser
	id := cast.ToUint64(c.Param("id"))
	user, err := u.FirstByID(id)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	c.JSON(http.StatusOK, newAcmeUserResponse(user))
}

// RevealAcmeUserEAB hands back the stored EAB credentials of an ACME user so
// an administrator can read or copy them. Revealing them costs a verified
// secure session, as revealing a node's secret does: the route's own
// middleware only demands one from users who have two-factor authentication
// enabled.
func RevealAcmeUserEAB(c *gin.Context) {
	if !middleware.VerifiedSecureSession(c, "Two-factor authentication is required to reveal the EAB credentials") {
		return
	}
	user, err := query.AcmeUser.FirstByID(cast.ToUint64(c.Param("id")))
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	audit.MarkSensitiveResponse(c)
	c.JSON(http.StatusOK, gin.H{
		"eab_key_id":   user.EABKeyID,
		"eab_hmac_key": user.EABHMACKey,
	})
}

func CreateAcmeUser(c *gin.Context) {
	core := cosy.Core[model.AcmeUser](c)
	core.SetValidRules(gin.H{
		"name":                "required",
		"email":               "required,email",
		"ca_dir":              "omitempty",
		"proxy":               "omitempty",
		"register_on_startup": "omitempty",
		"eab_key_id":          "omitempty",
		"eab_hmac_key":        "omitempty",
	}).BeforeDecodeHook(keepStoredEABCredentials).BeforeExecuteHook(func(ctx *cosy.Ctx[model.AcmeUser]) {
		if ctx.Model.CADir == "" {
			ctx.Model.CADir = settings.CertSettings.GetCADir()
		}
		err := ctx.Model.Register()
		if err != nil {
			ctx.AbortWithError(err)
			return
		}
	}).SetNextHandler(respondWithAcmeUser(core)).Create()
}

func ModifyAcmeUser(c *gin.Context) {
	core := cosy.Core[model.AcmeUser](c)
	core.SetValidRules(gin.H{
		"name":                "omitempty",
		"email":               "omitempty,email",
		"ca_dir":              "omitempty",
		"proxy":               "omitempty",
		"register_on_startup": "omitempty",
		"eab_key_id":          "omitempty",
		"eab_hmac_key":        "omitempty",
	}).BeforeDecodeHook(func(ctx *cosy.Ctx[model.AcmeUser]) {
		// Decode the request onto the stored user, so a field the request
		// leaves out keeps its stored value, also for the registration below.
		ctx.Model = ctx.OriginModel
	}, keepStoredEABCredentials).BeforeExecuteHook(func(ctx *cosy.Ctx[model.AcmeUser]) {
		if ctx.Model.CADir == "" {
			ctx.Model.CADir = settings.CertSettings.GetCADir()
		}

		if ctx.OriginModel.Email != ctx.Model.Email ||
			ctx.OriginModel.CADir != ctx.Model.CADir {
			err := ctx.Model.Register()
			if err != nil {
				ctx.AbortWithError(err)
				return
			}
			// Only the posted fields are saved otherwise: store the new
			// account together with the CA directory it belongs to.
			ctx.AddSelectedFields("ca_dir", "key", "registration")
		}
	}).SetNextHandler(respondWithAcmeUser(core)).Modify()
}

func GetAcmeUserList(c *gin.Context) {
	core := cosy.Core[model.AcmeUser](c).AllowTrash().SetFussy("name", "email").
		SetTransformer(newAcmeUserResponse)
	if sortsByEABCredential(c) {
		core.WithoutSortOrder().GormScope(func(tx *gorm.DB) *gorm.DB {
			return tx.Order(clause.OrderByColumn{Column: clause.Column{Table: clause.CurrentTable, Name: "id"}, Desc: true})
		})
	}
	core.PagingList()
}

// sortsByEABCredential reports whether a list asks to be sorted by a stored
// EAB credential, by its field or by its column. The order of the rows would
// tell what the credential holds, so such a list keeps the default order.
func sortsByEABCredential(c *gin.Context) bool {
	sortBy := strings.TrimSpace(c.Query("sort_by"))
	if sortBy == "" {
		return false
	}
	names := append([]string{
		query.AcmeUser.EABKeyID.ColumnName().String(),
		query.AcmeUser.EABHMACKey.ColumnName().String(),
	}, eabCredentialFields...)
	for _, name := range names {
		if strings.EqualFold(sortBy, name) {
			return true
		}
	}
	return false
}

func DestroyAcmeUser(c *gin.Context) {
	cosy.Core[model.AcmeUser](c).AllowPermanentDelete().Destroy()
}

func RecoverAcmeUser(c *gin.Context) {
	cosy.Core[model.AcmeUser](c).Recover()
}

func RegisterAcmeUser(c *gin.Context) {
	id := cast.ToUint64(c.Param("id"))
	u := query.AcmeUser
	user, err := u.FirstByID(id)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	err = user.Register()
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	_, err = u.Where(u.ID.Eq(id)).Updates(user)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	c.JSON(http.StatusOK, newAcmeUserResponse(user))
}
