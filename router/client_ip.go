package router

import (
	"slices"
	"strings"

	"github.com/0xJacky/Nginx-UI/internal/helper"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	cSettings "github.com/uozi-tech/cosy/settings"
)

var bundledNginxTrustedProxies = []string{"127.0.0.1", "::1"}

// trustedProxiesForCurrentTopology returns the proxies of [auth] TrustedProxies
// and of cosy's [server] TrustedProxies, which the hint that cosy logs about an
// untrusted forwarding header names.
func trustedProxiesForCurrentTopology() []string {
	var trustedProxies []string
	for _, proxy := range slices.Concat(settings.AuthSettings.TrustedProxies, cSettings.ServerSettings.TrustedProxies) {
		// A comma separated environment variable can leave blanks.
		if proxy = strings.TrimSpace(proxy); proxy != "" {
			trustedProxies = append(trustedProxies, proxy)
		}
	}
	if !helper.ShouldManageBundledNginx() {
		return trustedProxies
	}

	for _, trustedProxy := range bundledNginxTrustedProxies {
		if !slices.Contains(trustedProxies, trustedProxy) {
			trustedProxies = append(trustedProxies, trustedProxy)
		}
	}

	return trustedProxies
}

func configureTrustedProxies(engine *gin.Engine) error {
	return engine.SetTrustedProxies(trustedProxiesForCurrentTopology())
}
