package validation

import (
	"github.com/0xJacky/Nginx-UI/settings"
	val "github.com/go-playground/validator/v10"
)

// maintenanceHost accepts the values settings.NormalizeMaintenanceHost does.
func maintenanceHost(fl val.FieldLevel) bool {
	_, ok := settings.NormalizeMaintenanceHost(fl.Field().String())
	return ok
}
