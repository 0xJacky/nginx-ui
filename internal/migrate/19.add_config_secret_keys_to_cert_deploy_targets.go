package migrate

import (
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"
)

// AddConfigSecretKeysToCertDeployTargets adds the column that records which
// stored configuration keys were secret, or of unknown sensitivity, when the
// values of a deploy target were last saved.
//
// Existing rows keep an empty value, which reads as "no save recorded the
// keys": every non-empty stored value is then unknown and masked on reads. No
// row is filled in from the current form, because a field may have been secret
// when the values were saved and stopped being secret since.
var AddConfigSecretKeysToCertDeployTargets = &gormigrate.Migration{
	ID: "20261215000001",
	Migrate: func(tx *gorm.DB) error {
		if tx.Migrator().HasColumn(&model.CertDeployTarget{}, "ConfigSecretKeys") {
			return nil
		}
		return tx.Migrator().AddColumn(&model.CertDeployTarget{}, "ConfigSecretKeys")
	},
}
