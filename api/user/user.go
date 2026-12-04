package user

import (
	"net/http"

	"github.com/0xJacky/Nginx-UI/internal/middleware"
	"github.com/0xJacky/Nginx-UI/internal/user"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/spf13/cast"
	"github.com/uozi-tech/cosy"
	"golang.org/x/crypto/bcrypt"
)

func encryptPassword(ctx *cosy.Ctx[model.User]) {
	if ctx.Payload["password"] == nil {
		delete(ctx.Payload, "password")
		return
	}
	pwd := ctx.Payload["password"].(string)
	if pwd != "" {
		pwdBytes, err := bcrypt.GenerateFromPassword([]byte(pwd), bcrypt.DefaultCost)
		if err != nil {
			ctx.AbortWithError(err)
			return
		}
		ctx.Model.Password = string(pwdBytes)
	} else {
		delete(ctx.Payload, "password")
	}
}

// revokeDeletedUserSessions deletes the auth tokens of a user after a soft or
// permanent delete succeeded, which also closes the user's open connections
// and keeps a later recover from reviving the old sessions. Cosy runs no
// executed hook for destroy, so this wraps the handler instead.
func revokeDeletedUserSessions(c *gin.Context) {
	c.Next()
	if c.IsAborted() || c.Writer.Status() != http.StatusNoContent {
		return
	}
	user.DeleteUserTokens(cast.ToUint64(c.Param("id")))
}

func InitManageUserRouter(g *gin.RouterGroup) {
	c := cosy.Api[model.User]("users")

	c.CreateHook(func(c *cosy.Ctx[model.User]) {
		c.BeforeDecodeHook(checkUserMFAPolicy)
		c.BeforeDecodeHook(encryptPassword)
	})

	c.ModifyHook(func(c *cosy.Ctx[model.User]) {
		c.BeforeDecodeHook(checkUserMFAPolicy)
		c.BeforeDecodeHook(func(ctx *cosy.Ctx[model.User]) {
			if settings.NodeSettings.Demo && ctx.ID == 1 {
				ctx.AbortWithError(user.ErrChangeInitUserPwdInDemo)
			}
		})
		c.BeforeDecodeHook(encryptPassword)
		c.ExecutedHook(func(ctx *cosy.Ctx[model.User]) {
			user.InvalidateUserCache(ctx.ID)

			if ctx.Payload["password"] != nil {
				user.DeleteUserTokens(ctx.ID)
				return
			}

			if status, ok := ctx.Payload["status"]; ok && !cast.ToBool(status) {
				user.DeleteUserTokens(ctx.ID)
			}
		})
	})

	c.DestroyHook(func(c *cosy.Ctx[model.User]) {
		c.BeforeExecuteHook(func(ctx *cosy.Ctx[model.User]) {
			if ctx.ID == 1 {
				ctx.AbortWithError(user.ErrCannotRemoveInitUser)
			}
		})
	})

	c.BeforeCreate(middleware.RequireInteractiveUser(), middleware.RequireSecureSession())
	c.BeforeModify(middleware.RequireInteractiveUser(), middleware.RequireSecureSession())
	c.BeforeDestroy(middleware.RequireInteractiveUser(), middleware.RequireSecureSession(), revokeDeletedUserSessions)
	c.BeforeRecover(middleware.RequireInteractiveUser(), middleware.RequireSecureSession())

	c.InitRouter(g)
	g.POST("/users/:id/mfa/reset", middleware.RequireInteractiveUser(), middleware.RequireSecureSession(), middleware.RejectInDemo(), ResetUserMFA)
}
