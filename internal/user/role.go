package user

import (
	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/model"
	"gorm.io/gorm"
)

// EnsureAdminRemains fails when no enabled administrator is left. Run it in the
// transaction of a change that takes one away, after the write: the write
// holds the database lock, so of two such changes the later one sees the
// result of the earlier.
func EnsureAdminRemains(tx *gorm.DB) error {
	var admins int64
	err := tx.Session(&gorm.Session{NewDB: true}).Model(&model.User{}).
		Where("role = ? AND status = ?", model.UserRoleAdmin, true).Count(&admins).Error
	if err != nil {
		return err
	}
	if admins == 0 {
		return ErrLastAdmin
	}
	return nil
}

// SetRole changes the role of a user inside tx. The new role applies to open
// sessions with their next request, since every request reads the user. Open
// WebSockets are authorized only once, so close them with
// CloseMFAConnections after the commit.
func SetRole(tx *gorm.DB, u *model.User, role string) error {
	if u.Role == role {
		return nil
	}
	tx = tx.Session(&gorm.Session{NewDB: true})
	if err := tx.Model(&model.User{}).Where("id = ?", u.ID).Update("role", role).Error; err != nil {
		return err
	}
	if role != model.UserRoleAdmin {
		if err := internalmcp.RevokeWriteServiceTokensByCreator(tx, u.ID); err != nil {
			return err
		}
		if u.IsAdmin() && u.Status {
			if err := EnsureAdminRemains(tx); err != nil {
				return err
			}
		}
	}
	u.Role = role
	return nil
}
