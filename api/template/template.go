package template

import (
	"net/http"

	"github.com/0xJacky/Nginx-UI/api"
	"github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/0xJacky/Nginx-UI/internal/middleware"
	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/internal/snippet"
	"github.com/0xJacky/Nginx-UI/internal/template"
	"github.com/gin-gonic/gin"

	"github.com/uozi-tech/cosy"
)

// defaultSiteConfig is the server a new site starts from.
func defaultSiteConfig() *nginx.NgxConfig {
	directives := nginx.ListenDirectives("80")
	directives = append(directives,
		&nginx.NgxDirective{Directive: "server_name"},
		&nginx.NgxDirective{Directive: "root"},
		&nginx.NgxDirective{Directive: "index"},
	)

	return &nginx.NgxConfig{
		Servers: []*nginx.NgxServer{
			{
				Directives: directives,
				Locations:  []*nginx.NgxLocation{},
			},
		},
	}
}

func GetDefaultSiteTemplate(c *gin.Context) {
	ngxConfig := defaultSiteConfig()

	content, err := ngxConfig.BuildConfig()
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message":   "ok",
		"template":  content,
		"tokenized": ngxConfig,
	})
}

// GetListenDefaults returns the params of the listen directives generated
// servers use, so the site editor builds HTTPS servers the same way the
// backend does.
func GetListenDefaults(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"http":  nginx.ListenParams("80"),
		"https": nginx.ListenParams("443", "ssl"),
	})
}

func GetTemplateConfList(c *gin.Context) {
	configList, err := template.GetTemplateList("conf")

	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"data": configList,
	})
}

// GetTemplateBlockList lists the built-in block templates followed by the
// snippets of the user. A snippet the caller may not read is listed
// under its file name, without the details from its header.
func GetTemplateBlockList(c *gin.Context) {
	configList, err := template.GetTemplateList("block")
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	guard := config.CallerReadGuard(middleware.WithholdSecretFiles(c), middleware.WithholdDataFiles(c))
	configList = append(configList, snippet.TemplateInfo(guard)...)

	c.JSON(http.StatusOK, gin.H{
		"data": configList,
	})
}

// GetTemplateBlock renders a block template: a built-in one, with the
// origin query parameter set to custom a snippet of the user, or with the
// plugin_id query parameter one of an enabled plugin.
func GetTemplateBlock(c *gin.Context) {
	type resp struct {
		template.ConfigInfoItem
		template.ConfigDetail
	}
	var bindData map[string]template.Variable
	_ = c.ShouldBindJSON(&bindData)
	name := c.Param("name")
	pluginID := c.Query("plugin_id")
	// A snippet is a file of the nginx configuration directory, so it follows
	// the secret file rule of GET /api/config.
	guard := config.CallerReadGuard(middleware.WithholdSecretFiles(c), middleware.WithholdDataFiles(c))

	var info template.ConfigInfoItem
	switch {
	case c.Query("origin") == template.OriginCustom:
		s, err := snippet.Get(name, guard)
		if api.RespondSecretFileRefusal(c, err) {
			return
		}
		if err != nil {
			cosy.ErrHandler(c, err)
			return
		}
		info = template.ConfigInfoItem{
			Name: s.Name, NameI18n: s.NameI18n, Description: s.Description, Author: s.Author,
			Filename: s.File, Variables: s.Variables, Origin: template.OriginCustom,
		}
	case pluginID != "":
		var err error
		if info, err = template.GetPluginTemplateInfo(pluginID, "block", name); err != nil {
			cosy.ErrHandler(c, err)
			return
		}
	default:
		info = template.GetTemplateInfo("block", name)
	}

	if bindData == nil {
		bindData = info.Variables
	}

	var (
		detail template.ConfigDetail
		err    error
	)
	switch info.Origin {
	case template.OriginCustom:
		detail, err = snippet.Render(name, bindData, guard)
	case template.OriginPlugin:
		detail, err = template.ParsePluginTemplate(pluginID, "block", name, bindData)
	default:
		detail, err = template.ParseTemplate("block", name, bindData)
	}
	if api.RespondSecretFileRefusal(c, err) {
		return
	}
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	info.Variables = bindData
	c.JSON(http.StatusOK, resp{
		info,
		detail,
	})
}
