package router

import (
	"reflect"
	"runtime"
	"strings"

	"github.com/0xJacky/Nginx-UI/api/audit"
	"github.com/gin-gonic/gin"
)

// ginLoggerFuncPrefix names the handler that gin.Logger, LoggerWithWriter and
// LoggerWithConfig all return.
const ginLoggerFuncPrefix = "github.com/gin-gonic/gin.LoggerWithConfig."

// useRedactingAccessLogger replaces the request logger that cosy's router
// installs (gin.Logger, which prints the full query string) with
// audit.AccessLogger at the same position in the global middleware chain.
// Routes copy the chain when they are registered, so this must run before the
// first route is added. It reports whether a logger was replaced.
func useRedactingAccessLogger(r *gin.Engine) bool {
	for index, handler := range r.Handlers {
		if isGinLogger(handler) {
			r.Handlers[index] = audit.AccessLogger(nil)
			return true
		}
	}
	return false
}

func isGinLogger(handler gin.HandlerFunc) bool {
	fn := runtime.FuncForPC(reflect.ValueOf(handler).Pointer())
	return fn != nil && strings.HasPrefix(fn.Name(), ginLoggerFuncPrefix)
}
