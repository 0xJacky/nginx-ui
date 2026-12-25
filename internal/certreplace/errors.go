package certreplace

import (
	"net/http"

	"github.com/uozi-tech/cosy"
)

var (
	e                 = cosy.NewErrorScope("cert_replace")
	ErrNothingChosen  = cosy.WithHTTPStatus(e.New(40001, "select at least one certificate to replace"), http.StatusBadRequest)
	ErrInvalidTarget  = cosy.WithHTTPStatus(e.New(40002, "invalid or repeated site or stream: {0}"), http.StatusBadRequest)
	ErrPairNotAllowed = cosy.WithHTTPStatus(e.New(40003, "a selected certificate of {0} cannot be replaced"), http.StatusBadRequest)
	ErrTwoPairsInOne  = cosy.WithHTTPStatus(e.New(40004, "select only one certificate per server block in {0}"), http.StatusBadRequest)
	ErrTargetsChanged = cosy.WithHTTPStatus(e.New(40901, "nothing was changed, because these changed since the preview: {0}; check them again"), http.StatusConflict)
	ErrNamesUncovered = cosy.WithHTTPStatus(e.New(40902, "nothing was changed: the certificate is not confirmed for these server names: {0}"), http.StatusConflict)
	ErrCertDelegated  = cosy.WithHTTPStatus(e.New(42201, "the certificate was issued for another node and cannot be used here"), http.StatusUnprocessableEntity)
	ErrCertUnusable   = cosy.WithHTTPStatus(e.New(42202, "the certificate cannot be used: {0}"), http.StatusUnprocessableEntity)
	ErrCertNotValid   = cosy.WithHTTPStatus(e.New(42203, "the certificate is expired or not valid yet"), http.StatusUnprocessableEntity)
	ErrConfigRejected = cosy.WithHTTPStatus(e.New(42204, "nothing was changed: the configuration of {0} was rejected: {1}"), http.StatusUnprocessableEntity)
	ErrBackupFailed   = e.New(50001, "nothing was changed: backing up {0} failed: {1}")
	ErrWriteFailed    = e.New(50002, "writing {0} failed, every file was restored: {1}")
	ErrTestFailed     = e.New(50003, "the Nginx configuration test failed, every file was restored: {0}")
	ErrReloadFailed   = e.New(50004, "the Nginx reload failed, every file was restored: {0}")
	ErrRollbackFailed = e.New(50005, "the change failed and not everything could be restored, check the configuration: {0}")
)
