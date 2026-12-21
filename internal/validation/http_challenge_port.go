package validation

import (
	"github.com/0xJacky/Nginx-UI/settings"
	val "github.com/go-playground/validator/v10"
)

// httpChallengePort accepts the values settings.NormalizeHTTPChallengePort
// does: a TCP port, or an empty value for the default.
func httpChallengePort(fl val.FieldLevel) bool {
	_, ok := settings.NormalizeHTTPChallengePort(fl.Field().String())
	return ok
}
