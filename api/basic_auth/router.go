package basic_auth

import (
	"github.com/0xJacky/Nginx-UI/internal/middleware"
	"github.com/gin-gonic/gin"
)

// InitRouter registers the endpoints of the managed password files.
func InitRouter(r *gin.RouterGroup) {
	r.GET("basic_auth_files", GetFiles)
	r.GET("basic_auth_files/:id", GetFile)

	// Reading and rewriting the directives only transforms the content the
	// editor sends; nothing is written to disk.
	r.POST("basic_auth/state", GetState)
	r.POST("basic_auth/apply", Apply)

	o := r.Group("", middleware.RequireSecureSession())
	{
		o.POST("basic_auth_files", CreateFile)
		o.POST("basic_auth_files/:id", ModifyFile)
		o.DELETE("basic_auth_files/:id", DeleteFile)
		o.POST("basic_auth_files/:id/users", AddUser)
		o.PUT("basic_auth_files/:id/users/:username", SetPassword)
		o.DELETE("basic_auth_files/:id/users/:username", DeleteUser)
	}
}
