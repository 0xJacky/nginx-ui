package notification

import (
	"context"
	"fmt"
	"io"

	"github.com/0xJacky/Nginx-UI/model"
	"github.com/go-lark/lark"
	"github.com/uozi-tech/cosy/map2struct"
)

// @external_notifier(Lark)
type Lark struct {
	WebhookURL string `json:"webhook_url" title:"Webhook URL"`
}

func init() {
	RegisterExternalNotifier("lark", func(ctx context.Context, n *model.ExternalNotify, msg *ExternalMessage) error {
		larkConfig := &Lark{}
		err := map2struct.WeakDecode(n.Config, larkConfig)
		if err != nil {
			return err
		}
		if larkConfig.WebhookURL == "" {
			return ErrInvalidNotifierConfig
		}

		return sendLarkWebhook(larkConfig.WebhookURL, msg.GetTitle(n.Language), msg.GetContent(n.Language))
	})
}

// sendLarkWebhook posts a message like the notify library does. That library
// gives no access to the client below it, which writes the webhook URL, a
// credential, to the standard error output whenever a request fails.
func sendLarkWebhook(webhookURL, title, content string) error {
	bot := lark.NewNotificationBot(webhookURL)
	bot.Logger().SetOutput(io.Discard)

	post := lark.NewPostBuilder().Title(title).TextTag(content, 1, false).Render()
	res, err := bot.PostNotificationV2(lark.NewMsgBuffer(lark.MsgPost).Post(post).Build())
	if err != nil {
		return fmt.Errorf("post webhook message: %w", err)
	}
	if res.Code != 0 {
		return fmt.Errorf("send failed with error code %d, please see "+
			"https://open.larksuite.com/document/ukTMukTMukTM/ugjM14COyUjL4ITN for details", res.Code)
	}
	return nil
}
