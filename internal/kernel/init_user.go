package kernel

import (
	"context"

	"github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/uozi-tech/cosy"
	"github.com/uozi-tech/cosy/logger"
	"gorm.io/gorm"
)

func InitUser(ctx context.Context) {
	db := cosy.UseDB(ctx)
	user := &model.User{}
	db.Unscoped().Where("id = ?", 1).Find(user)

	// if user is not found, create a new user
	if user.ID == 0 {
		db.Create(&model.User{
			Model: model.Model{
				ID: 1,
			},
			Name: "admin",
		})
		return
	}

	// if user is found, check if the user is deleted
	// if the user is deleted, restore the user
	if user.DeletedAt == nil {
		return
	}
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Unscoped().Model(&model.User{}).Where("id = ?", 1).Update("deleted_at", nil).Error; err != nil {
			return err
		}
		// The service tokens the user created ended with the account, so
		// restoring it must not bring them back.
		return mcp.RevokeServiceTokensByCreator(tx, 1)
	})
	if err != nil {
		logger.Error("Failed to restore the initial user:", err)
	}
}
