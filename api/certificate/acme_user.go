package certificate

import (
	"net/http"
	"slices"
	"strings"

	"github.com/0xJacky/Nginx-UI/api"
	"github.com/0xJacky/Nginx-UI/api/audit"
	"github.com/0xJacky/Nginx-UI/internal/cert"
	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/internal/middleware"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/spf13/cast"
	"github.com/uozi-tech/cosy"
)

// eabCredentialFields are the request and response fields of the EAB
// credentials of an ACME user.
var eabCredentialFields = []string{"eab_key_id", "eab_hmac_key"}

// acmeAccountFields are the CA directory of an ACME user and what belongs to
// that CA: the account with its key, and the EAB credentials. A change of one
// saves them all, so two requests at the same time
// cannot combine the CA of one with the credentials of the other.
var acmeAccountFields = []string{"CADir", "Key", "Registration", "EABKeyID", "EABHMACKey"}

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

// acmeUserResponseFor is newAcmeUserResponse for the caller of c. A read-only
// caller does not get the credentials the proxy or the CA address can hold.
func acmeUserResponseFor(c *gin.Context) func(user *model.AcmeUser) model.AcmeUser {
	if !internalmcp.IsReadOnlyServiceTokenRequest(c) {
		return newAcmeUserResponse
	}
	return func(user *model.AcmeUser) model.AcmeUser {
		response := newAcmeUserResponse(user)
		response.Proxy = internalmcp.RedactAddress(response.Proxy)
		response.CADir = internalmcp.RedactAddress(response.CADir)
		return response
	}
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

// dropUnchangedCADirectory drops the stored CA directory the edit form sends
// back with every change: it is nothing to save, and neither is what belongs
// to it. A request that holds nothing else keeps it, since a request without
// any field is refused.
func dropUnchangedCADirectory(ctx *cosy.Ctx[model.AcmeUser]) {
	caDir, posted := ctx.Payload["ca_dir"]
	if posted && (caDir == nil || caDir == ctx.OriginModel.CADir) && len(ctx.Payload) > 1 {
		delete(ctx.Payload, "ca_dir")
	}
}

func isKeptEABCredential(value string) bool {
	value = strings.TrimSpace(value)
	return value == "" || value == settings.RedactedSensitiveValue
}

// sameAcmeUserInput tells whether two states of a user hold the same input,
// apart from the account the CA returned for it.
func sameAcmeUserInput(a, b *model.AcmeUser) bool {
	return a.Name == b.Name && a.Email == b.Email && a.CADir == b.CADir &&
		a.Proxy == b.Proxy && a.RegisterOnStartup == b.RegisterOnStartup &&
		a.EABKeyID == b.EABKeyID && a.EABHMACKey == b.EABHMACKey
}

func postsAny(payload map[string]any, fields ...string) bool {
	return slices.ContainsFunc(fields, func(field string) bool {
		_, posted := payload[field]
		return posted
	})
}

// requireEABCredentialsForNewCA refuses to keep the stored EAB credentials of
// an ACME user whose CA directory changes to another CA. They belong to the
// stored CA, so registering at another one takes both credentials from the
// request, or two empty values, which clear them. submitted is what the
// request held before keepStoredEABCredentials, and editsCADir tells whether
// it held another text for the CA directory: clearing them along with such an
// edit works even when the new text turns out to name the stored CA.
func requireEABCredentialsForNewCA(ctx *cosy.Ctx[model.AcmeUser], submitted map[string]any, editsCADir bool) error {
	stored := &ctx.OriginModel
	if stored.EABKeyID == "" && stored.EABHMACKey == "" {
		return nil
	}
	keyID, hasKeyID := submitted["eab_key_id"].(string)
	hmacKey, hasHMACKey := submitted["eab_hmac_key"].(string)
	keyID, hmacKey = strings.TrimSpace(keyID), strings.TrimSpace(hmacKey)
	clears := hasKeyID && hasHMACKey && keyID == "" && hmacKey == ""
	// A posted directory arrives without the blanks around it.
	if cert.SameCADirectory(strings.TrimSpace(stored.CADir), ctx.Model.CADir) && !(clears && editsCADir) {
		return nil
	}
	if !hasKeyID || !hasHMACKey ||
		keyID == settings.RedactedSensitiveValue || hmacKey == settings.RedactedSensitiveValue ||
		(keyID == "") != (hmacKey == "") {
		return cert.ErrEABCredentialsRequired
	}
	ctx.Model.EABKeyID, ctx.Model.EABHMACKey = keyID, hmacKey
	return nil
}

// validNewCADirectory applies the rule of the CA directory in the settings to
// a changed one. An unchanged one is left alone: it may have been stored
// before it was checked, and the edit form sends it back with every change.
func validNewCADirectory(ctx *cosy.Ctx[model.AcmeUser]) bool {
	if ctx.Model.CADir == "" || ctx.Model.CADir == ctx.OriginModel.CADir ||
		cosy.GetValidator().Var(ctx.Model.CADir, "url") == nil {
		return true
	}
	ctx.JSON(http.StatusNotAcceptable, cosy.NewValidateError(gin.H{"ca_dir": "url"}))
	ctx.Abort()
	return false
}

func GetAcmeUser(c *gin.Context) {
	u := query.AcmeUser
	id := cast.ToUint64(c.Param("id"))
	user, err := u.FirstByID(id)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	c.JSON(http.StatusOK, acmeUserResponseFor(c)(user))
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
		"ca_dir":              "omitempty,url",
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
	submittedEAB := make(map[string]any, len(eabCredentialFields))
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
		for _, field := range eabCredentialFields {
			submittedEAB[field] = ctx.Payload[field]
		}
	}, keepStoredEABCredentials, dropUnchangedCADirectory).BeforeExecuteHook(func(ctx *cosy.Ctx[model.AcmeUser]) {
		if !validNewCADirectory(ctx) {
			return
		}
		editsCADir := ctx.Model.CADir != ctx.OriginModel.CADir
		if ctx.Model.CADir == "" {
			ctx.Model.CADir = settings.CertSettings.GetCADir()
		}
		if err := requireEABCredentialsForNewCA(ctx, submittedEAB, editsCADir); err != nil {
			if editsCADir || ctx.OriginModel.Email != ctx.Model.Email || postsAny(ctx.Payload, eabCredentialFields...) {
				ctx.AbortWithError(err)
				return
			}
			// A user stored without a CA directory, and a request that has
			// nothing to do with it: leave the user without one.
			ctx.Model.CADir = ctx.OriginModel.CADir
		}

		registers := ctx.OriginModel.Email != ctx.Model.Email ||
			ctx.OriginModel.CADir != ctx.Model.CADir
		if registers {
			err := ctx.Model.Register()
			if err != nil {
				ctx.AbortWithError(err)
				return
			}
			// The CA may have taken a while to answer: do not undo what was
			// saved in the meantime.
			current, err := query.AcmeUser.FirstByID(ctx.OriginModel.ID)
			if err != nil {
				ctx.AbortWithError(err)
				return
			}
			if !sameAcmeUserInput(current, &ctx.OriginModel) {
				ctx.AbortWithError(cert.ErrACMEUserChanged)
				return
			}
		}
		// Only the posted fields are saved otherwise.
		if registers || postsAny(ctx.Payload, "ca_dir", "eab_key_id", "eab_hmac_key") {
			ctx.AddSelectedFields(acmeAccountFields...)
		}
	}).SetNextHandler(respondWithAcmeUser(core)).Modify()
}

func GetAcmeUserList(c *gin.Context) {
	core := cosy.Core[model.AcmeUser](c).AllowTrash().SetFussy("name", "email").
		SetTransformer(acmeUserResponseFor(c))
	api.SortableColumns(core, "name", "email", "ca_dir", "created_at", "updated_at").PagingList()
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
	// Store only the new account, and only while the user still has the email
	// and CA directory it was registered with, as on startup.
	info, err := u.Where(u.ID.Eq(id), u.Email.Eq(user.Email), u.CADir.Eq(user.CADir)).
		Select(u.Key, u.Registration).
		Updates(user)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	if info.RowsAffected == 0 {
		cosy.ErrHandler(c, cert.ErrACMEUserChanged)
		return
	}
	c.JSON(http.StatusOK, newAcmeUserResponse(user))
}
