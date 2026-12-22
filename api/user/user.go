package user

import (
	"net/http"

	"github.com/0xJacky/Nginx-UI/api"
	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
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
// and keeps a later recover from reviving the old sessions. The delete runs in
// a transaction that is still open in an executed hook, and the auth tokens are
// deleted through another connection, so this waits for the commit.
func revokeDeletedUserSessions(c *gin.Context) {
	c.Next()
	if c.IsAborted() || c.Writer.Status() != http.StatusNoContent {
		return
	}
	user.DeleteUserTokens(cast.ToUint64(c.Param("id")))
}

// revokeUserSessionsKey marks a modify request whose change ends the user's
// sessions.
const revokeUserSessionsKey = "revoke_user_sessions"

// revokeModifiedUserSessions deletes the auth tokens of a user after a modify
// that asked for it succeeded. A change that disables or enables the user
// runs in a transaction that is still open in the executed hook, and the auth
// tokens are deleted through another connection, so this waits for the
// commit. The cached user is dropped again for the same reason: a read before
// the commit may have cached the old row.
func revokeModifiedUserSessions(c *gin.Context) {
	c.Next()
	if c.IsAborted() || c.Writer.Status() != http.StatusOK {
		return
	}
	userID := cast.ToUint64(c.Param("id"))
	user.InvalidateUserCache(userID)
	if c.GetBool(revokeUserSessionsKey) {
		user.DeleteUserTokens(userID)
	}
}

// changesUserAccess reports whether a modify disables the user or enables a
// disabled one. Saving an enabled user as enabled, which the user form does
// on every edit, is not such a change.
func changesUserAccess(ctx *cosy.Ctx[model.User]) bool {
	status, ok := ctx.Payload["status"]
	if !ok {
		return false
	}
	return !cast.ToBool(status) || !ctx.OriginModel.Status
}

// revokeCreatedServiceTokens revokes the service tokens a user created, in
// one transaction with the change that disables, deletes, enables or recovers
// the user. A service token carries the authority of the administrator who
// issued it, so it ends with that account, and it stays revoked when the
// account becomes active again. The transaction starts here, right before
// the write, and cosy commits it after the change, so nothing in between
// writes through another connection.
func revokeCreatedServiceTokens(ctx *cosy.Ctx[model.User]) {
	ctx.WithTransaction()
	if err := internalmcp.RevokeServiceTokensByCreator(ctx.Tx, ctx.ID); err != nil {
		ctx.AbortWithError(err)
	}
}

func InitManageUserRouter(g *gin.RouterGroup) {
	c := cosy.Api[model.User]("users")
	c.AllowTrash().AllowPermanentDelete()
	c.GetListHook(func(ctx *cosy.Ctx[model.User]) {
		api.SortableColumns(ctx, "name", "created_at", "updated_at")
	})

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
		c.BeforeExecuteHook(func(ctx *cosy.Ctx[model.User]) {
			if changesUserAccess(ctx) {
				revokeCreatedServiceTokens(ctx)
			}
		})
		c.ExecutedHook(func(ctx *cosy.Ctx[model.User]) {
			user.InvalidateUserCache(ctx.ID)

			if ctx.Payload["password"] != nil {
				ctx.Set(revokeUserSessionsKey, true)
				return
			}

			if status, ok := ctx.Payload["status"]; ok && !cast.ToBool(status) {
				ctx.Set(revokeUserSessionsKey, true)
			}
		})
	})

	c.DestroyHook(func(c *cosy.Ctx[model.User]) {
		c.BeforeExecuteHook(func(ctx *cosy.Ctx[model.User]) {
			if ctx.ID == 1 {
				ctx.AbortWithError(user.ErrCannotRemoveInitUser)
				return
			}
			revokeCreatedServiceTokens(ctx)
		})
	})

	c.RecoverHook(func(c *cosy.Ctx[model.User]) {
		c.BeforeExecuteHook(func(ctx *cosy.Ctx[model.User]) {
			// Recovering a user that is not deleted changes nothing.
			if ctx.Model.DeletedAt != nil && ctx.Model.DeletedAt.Valid {
				revokeCreatedServiceTokens(ctx)
			}
		})
	})

	c.BeforeCreate(middleware.RequireInteractiveUser(), middleware.RequireSecureSession())
	c.BeforeModify(middleware.RequireInteractiveUser(), middleware.RequireSecureSession(), revokeModifiedUserSessions)
	c.BeforeDestroy(middleware.RequireInteractiveUser(), middleware.RequireSecureSession(), revokeDeletedUserSessions)
	c.BeforeRecover(middleware.RequireInteractiveUser(), middleware.RequireSecureSession())

	c.InitRouter(g)
	g.POST("/users/:id/mfa/reset", middleware.RequireInteractiveUser(), middleware.RequireSecureSession(), middleware.RejectInDemo(), ResetUserMFA)
}
