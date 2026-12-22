package basic_auth

import (
	"net/http"

	internalauth "github.com/0xJacky/Nginx-UI/internal/basic_auth"
	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/gin-gonic/gin"
	"github.com/uozi-tech/cosy"
)

// editorPayload carries the editor content: the file text in advanced mode,
// the structured configuration in basic mode.
type editorPayload struct {
	Content *string               `json:"content" binding:"omitempty,notrim"`
	Config  *nginx.NgxConfig      `json:"config"`
	Changes []internalauth.Change `json:"changes"`
}

func (p *editorPayload) state() ([]internalauth.ServerState, error) {
	switch {
	case p.Config != nil:
		return internalauth.StateOf(p.Config)
	case p.Content != nil:
		return internalauth.State(*p.Content)
	default:
		return []internalauth.ServerState{}, nil
	}
}

func (p *editorPayload) apply() error {
	var slugs []string
	for _, change := range p.Changes {
		if change.Mode == internalauth.ModeFile {
			slugs = append(slugs, change.Slug)
		}
	}
	if err := internalauth.SlugsExist(slugs); err != nil {
		return err
	}
	if p.Config != nil {
		return internalauth.ApplyTo(p.Config, p.Changes)
	}
	if p.Content == nil {
		return nil
	}
	content, err := internalauth.Apply(*p.Content, p.Changes)
	if err != nil {
		return err
	}
	p.Content = &content
	return nil
}

// GetState reports which password files the servers and locations of the
// editor content use.
func GetState(c *gin.Context) {
	var json editorPayload
	if !cosy.BindAndValid(c, &json) {
		return
	}
	servers, err := json.state()
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"servers": servers})
}

// Apply rewrites the auth directives of the editor content and returns the
// new content together with its state.
func Apply(c *gin.Context) {
	var json editorPayload
	if !cosy.BindAndValid(c, &json) {
		return
	}
	if err := json.apply(); err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	servers, err := json.state()
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	response := gin.H{"servers": servers}
	if json.Config != nil {
		response["config"] = json.Config
	} else if json.Content != nil {
		response["content"] = *json.Content
	}
	c.JSON(http.StatusOK, response)
}
