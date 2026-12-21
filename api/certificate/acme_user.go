package certificate

import (
	"net/http"

	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/spf13/cast"
	"github.com/uozi-tech/cosy"
)

type redactedAcmeUser struct {
	model.Model
	Name              string                 `json:"name"`
	Email             string                 `json:"email"`
	CADir             string                 `json:"ca_dir"`
	Registration      model.AcmeRegistration `json:"registration"`
	Proxy             string                 `json:"proxy"`
	RegisterOnStartup bool                   `json:"register_on_startup"`
}

func redactAcmeUser(user *model.AcmeUser) redactedAcmeUser {
	return redactedAcmeUser{
		Model:             user.Model,
		Name:              user.Name,
		Email:             user.Email,
		CADir:             user.CADir,
		Registration:      user.Registration,
		Proxy:             user.Proxy,
		RegisterOnStartup: user.RegisterOnStartup,
	}
}

func GetAcmeUser(c *gin.Context) {
	u := query.AcmeUser
	id := cast.ToUint64(c.Param("id"))
	user, err := u.FirstByID(id)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	if internalmcp.IsServiceTokenRequest(c) {
		c.JSON(http.StatusOK, redactAcmeUser(user))
		return
	}
	c.JSON(http.StatusOK, user)
}

func CreateAcmeUser(c *gin.Context) {
	cosy.Core[model.AcmeUser](c).SetValidRules(gin.H{
		"name":                "required",
		"email":               "required,email",
		"ca_dir":              "omitempty",
		"proxy":               "omitempty",
		"register_on_startup": "omitempty",
		"eab_key_id":          "omitempty",
		"eab_hmac_key":        "omitempty",
	}).BeforeExecuteHook(func(ctx *cosy.Ctx[model.AcmeUser]) {
		if ctx.Model.CADir == "" {
			ctx.Model.CADir = settings.CertSettings.GetCADir()
		}
		err := ctx.Model.Register()
		if err != nil {
			ctx.AbortWithError(err)
			return
		}
	}).Create()
}

func ModifyAcmeUser(c *gin.Context) {
	cosy.Core[model.AcmeUser](c).SetValidRules(gin.H{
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
	}).BeforeExecuteHook(func(ctx *cosy.Ctx[model.AcmeUser]) {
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
	}).Modify()
}

func GetAcmeUserList(c *gin.Context) {
	core := cosy.Core[model.AcmeUser](c).AllowTrash().SetFussy("name", "email")
	if internalmcp.IsServiceTokenRequest(c) {
		core.SetTransformer(redactAcmeUser)
	}
	core.PagingList()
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
	c.JSON(http.StatusOK, user)
}
