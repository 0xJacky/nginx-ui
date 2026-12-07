package migrate

import (
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"
)

// AddAutoCertDisabledByToCerts adds the column that records who switched the
// automatic renewal of a certificate off.
//
// Existing rows keep NULL, which reads as switched off by the user. Nothing
// stored before the column tells who switched a renewal off: the ingress
// controller and an import left the same row behind as the user's switch.
// So no row is filled in, and a renewal Nginx UI switched off itself before
// the column existed stays reported like one the user switched off.
var AddAutoCertDisabledByToCerts = &gormigrate.Migration{
	ID: "20261207000001",
	Migrate: func(tx *gorm.DB) error {
		if tx.Migrator().HasColumn(&model.Cert{}, "AutoCertDisabledBy") {
			return nil
		}
		return tx.Migrator().AddColumn(&model.Cert{}, "AutoCertDisabledBy")
	},
}
