package plugin

import (
	"net/http"

	"github.com/0xJacky/Nginx-UI/api"
	plugin "github.com/0xJacky/Nginx-UI/internal/plugin"
	"github.com/gin-gonic/gin"
	"github.com/uozi-tech/cosy"
)

// GetMarketplaceConsent reports how this node answers the marketplace
// disclosure: whether marketplace requests are sent, and whether an
// administrator still has to answer or dismiss the notice. Every
// authenticated caller may read it; it holds no secret.
func GetMarketplaceConsent(c *gin.Context) {
	c.JSON(http.StatusOK, plugin.GetManager().GetConsentStatus())
}

// SaveMarketplaceConsent records the answer of an administrator to the
// marketplace disclosure: "accept" allows the requests and turns the
// marketplace on, "decline" turns it off. It is the only route that allows or
// declines the requests: the settings save leaves the marketplace switch
// alone, and dismissing the notice changes neither. The route
// keeps service tokens out and asks for the step-up of a secure session.
func SaveMarketplaceConsent(c *gin.Context) {
	var body struct {
		Decision string `json:"decision"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	if body.Decision != plugin.ConsentDecisionAccept && body.Decision != plugin.ConsentDecisionDecline {
		c.AbortWithStatusJSON(http.StatusBadRequest, plugin.ErrConsentDecisionInvalid)
		return
	}
	recordConsent(c, body.Decision)
}

// AcknowledgeMarketplaceNotice dismisses the one-time notice an installation
// from before the disclosure shows. It changes no behaviour, so it does not
// ask for a step-up, but it stays with administrators: a service token must
// not hide the notice from them.
func AcknowledgeMarketplaceNotice(c *gin.Context) {
	recordConsent(c, plugin.ConsentDecisionAcknowledge)
}

func recordConsent(c *gin.Context, decision string) {
	status, err := plugin.GetManager().RecordConsent(decision)
	if err != nil {
		api.SettingsSaveError(c, err)
		return
	}
	c.JSON(http.StatusOK, status)
}
