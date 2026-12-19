package llm

import (
	"github.com/0xJacky/Nginx-UI/internal/middleware"
	"github.com/gin-gonic/gin"
)

func InitRouter(r *gin.RouterGroup) {
	// LLM Session endpoints. A conversation holds whatever the administrator
	// pasted into it, so a read-only service token does not read them.
	r.GET("llm_sessions", middleware.RequireWriteAccess(), GetLLMSessions)
	r.GET("llm_sessions/:session_id", middleware.RequireWriteAccess(), GetLLMSession)
	r.POST("llm_sessions", CreateLLMSession)
	r.PUT("llm_sessions/:session_id", UpdateLLMSession)
	r.DELETE("llm_sessions/:session_id", DeleteLLMSession)
	r.POST("llm_sessions/:session_id/duplicate", DuplicateLLMSession)

	// Compatibility endpoints for legacy file-based sessions
	r.GET("llm_messages", middleware.RequireWriteAccess(), GetLLMSessionByPath)
	r.POST("llm_messages", CreateOrUpdateLLMSessionByPath)
}

// InitLocalRouter for main node only (no proxy)
func InitLocalRouter(r *gin.RouterGroup) {
	// LLM endpoints that should only run on main node
	r.POST("llm", MakeChatCompletionRequest)
	r.GET("code_completion/enabled", GetCodeCompletionEnabledStatus)
	// List the models of the provider on the settings form. The request names
	// the endpoint the server contacts, so it needs the secure-session step-up
	// like the other connection tests. Demo answers it in-process.
	r.POST("llm/models", middleware.RequireSecureSession(), ListModels)
	// Models offered in the assistant, with their thinking levels
	r.GET("llm/chat_models", GetChatModels)
	r.PUT("llm/chat_models", middleware.RequireSecureSession(), middleware.RejectInDemo(), SaveChatModels)
	// Generate title from messages - uses local LLM config
	r.POST("generate_title", GenerateTitle)
}

// InitLocalWebSocketRouter registers main-node-only WebSocket endpoints.
//
// It must be mounted on a group using AuthRequiredWS, because a browser cannot
// send an Authorization header during a WebSocket handshake and therefore
// authenticates with the `token` query parameter.
func InitLocalWebSocketRouter(r *gin.RouterGroup) {
	// The handler keys in-flight requests by user, which a service token
	// lacks. Node principals act as the initial administrator and keep access.
	r.GET("code_completion", middleware.RequireInteractiveUserOrProxy(), CodeCompletion)
}
