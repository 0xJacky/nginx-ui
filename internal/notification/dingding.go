package notification

import (
	"context"
	"fmt"

	"github.com/0xJacky/Nginx-UI/model"
	"github.com/blinkbean/dingtalk"
	"github.com/nikoksr/notify/service/dingding"
	"github.com/uozi-tech/cosy/map2struct"
)

// @external_notifier(Dingding)
type Dingding struct {
	AccessToken string `json:"access_token" title:"Access Token"`
	Secret      string `json:"secret" title:"Secret (Optional)"`
}

func init() {
	RegisterExternalNotifier("dingding", func(ctx context.Context, n *model.ExternalNotify, msg *ExternalMessage) error {
		dingdingConfig := &Dingding{}
		err := map2struct.WeakDecode(n.Config, dingdingConfig)
		if err != nil {
			return err
		}
		if dingdingConfig.AccessToken == "" {
			return ErrInvalidNotifierConfig
		}

		if dingdingConfig.Secret == "" {
			return sendUnsignedDingding(ctx, dingdingConfig.AccessToken, msg.GetTitle(n.Language)+"\n"+msg.GetContent(n.Language))
		}

		// Initialize Dingding service
		dingdingService := dingding.New(&dingding.Config{
			Token:  dingdingConfig.AccessToken,
			Secret: dingdingConfig.Secret,
		})
		return dingdingService.Send(ctx, msg.GetTitle(n.Language), msg.GetContent(n.Language))
	})
}

// sendUnsignedDingding sends a text to a robot that has no signature. The
// Dingding service always signs, and its library panics without a secret.
func sendUnsignedDingding(ctx context.Context, accessToken, text string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := dingtalk.InitDingTalk([]string{accessToken}, "").SendTextMessage(text); err != nil {
		return fmt.Errorf("send message: %w", err)
	}
	return nil
}
