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

// closeUserConnectionsKey marks a modify request that changed the user's role.
const closeUserConnectionsKey = "close_user_connections"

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
	} else if c.GetBool(closeUserConnectionsKey) {
		// The sessions stay and every request reads the new role. An open
		// WebSocket was authorized with the old one and has to reconnect.
		user.CloseMFAConnections(userID)
	}
}

// dropEmptyRole treats an empty role as one that was not sent, so it neither
// overrides the default of a new user nor clears a stored role.
func dropEmptyRole(ctx *cosy.Ctx[model.User]) {
	if cast.ToString(ctx.Payload["role"]) == "" {
		delete(ctx.Payload, "role")
	}
}

// changesUserRole reports whether a modify sets another role than the stored.
func changesUserRole(ctx *cosy.Ctx[model.User]) bool {
	role, ok := ctx.Payload["role"]
	return ok && cast.ToString(role) != ctx.OriginModel.Role
}

// removesAdmin reports whether a modify can leave the instance without an
// enabled administrator. It looks at the change alone: the stored user was
// read before the transaction and may have changed since.
func removesAdmin(ctx *cosy.Ctx[model.User]) bool {
	role, hasRole := ctx.Payload["role"]
	status, hasStatus := ctx.Payload["status"]
	return hasRole && cast.ToString(role) != model.UserRoleAdmin ||
		hasStatus && !cast.ToBool(status)
}

// ensureAdminRemains rolls the change back when no enabled administrator is
// left. The transaction of the change has to be open.
func ensureAdminRemains(ctx *cosy.Ctx[model.User]) {
	if err := user.EnsureAdminRemains(ctx.Tx); err != nil {
		ctx.AbortWithError(err)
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
		c.BeforeDecodeHook(dropEmptyRole)
		c.BeforeDecodeHook(checkUserMFAPolicy)
		c.BeforeDecodeHook(encryptPassword)
	})

	c.ModifyHook(func(c *cosy.Ctx[model.User]) {
		c.BeforeDecodeHook(dropEmptyRole)
		c.BeforeDecodeHook(checkUserMFAPolicy)
		c.BeforeDecodeHook(func(ctx *cosy.Ctx[model.User]) {
			if settings.NodeSettings.Demo && ctx.ID == 1 {
				ctx.AbortWithError(user.ErrChangeInitUserPwdInDemo)
			}
		})
		c.BeforeDecodeHook(encryptPassword)
		c.BeforeExecuteHook(func(ctx *cosy.Ctx[model.User]) {
			if removesAdmin(ctx) {
				ctx.WithTransaction()
			}
			if changesUserAccess(ctx) {
				revokeCreatedServiceTokens(ctx)
			}
		})
		c.ExecutedHook(func(ctx *cosy.Ctx[model.User]) {
			if removesAdmin(ctx) {
				ensureAdminRemains(ctx)
			}
			if ctx.IsAborted() {
				return
			}
			if role, ok := ctx.Payload["role"]; ok {
				ctx.Set(closeUserConnectionsKey, changesUserRole(ctx))
				if cast.ToString(role) != model.UserRoleAdmin {
					if err := internalmcp.RevokeWriteServiceTokensByCreator(ctx.Tx, ctx.ID); err != nil {
						ctx.AbortWithError(err)
					}
				}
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
		c.ExecutedHook(ensureAdminRemains)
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
