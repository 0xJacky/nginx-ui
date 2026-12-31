package notification

import (
	"context"
	"fmt"
	"io"

	"github.com/0xJacky/Nginx-UI/model"
	"github.com/go-lark/lark/v2"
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

		return sendLarkWebhook(ctx, n, larkConfig.WebhookURL, msg.GetTitle(n.Language), msg.GetContent(n.Language))
	})
}

// larkError returns the error of a request to Lark, given the code of the
// answer and the error of the client. The client reports a refusal by the
// service as an error too, but that one quotes the address of the request, so
// the code goes first. The address is the credential of a webhook, and the
// error of a test message is logged and shown as it is, so its text must hold
// no credentials.
func larkError(record *model.ExternalNotify, action string, code int, err error) error {
	if code != 0 {
		return fmt.Errorf("send failed with error code %d, please see "+
			"https://open.larksuite.com/document/ukTMukTMukTM/ugjM14COyUjL4ITN for details", code)
	}
	if err != nil {
		return fmt.Errorf("%s: %s", action,
			redactFailure(record, err.Error(), "the reason is hidden because it may contain a credential"))
	}
	return nil
}

// sendLarkWebhook posts a message like the notify library does. That library
// gives no access to the client below it, which writes the webhook URL, a
// credential, to the standard error output whenever a request fails.
func sendLarkWebhook(ctx context.Context, record *model.ExternalNotify, webhookURL, title, content string) error {
	bot := lark.NewNotificationBot(webhookURL)
	bot.Logger().SetOutput(io.Discard)

	post := lark.NewPostBuilder().Title(title).TextTag(content, 1, false).Render()
	res, err := bot.PostNotification(ctx, lark.NewMsgBuffer(lark.MsgPost).Post(post).Build())
	code := 0
	if res != nil {
		code = res.Code
	}
	return larkError(record, "post webhook message", code, err)
}
