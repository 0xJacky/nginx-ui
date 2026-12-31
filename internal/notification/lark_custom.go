package notification

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/0xJacky/Nginx-UI/model"
	"github.com/go-lark/lark"
	"github.com/uozi-tech/cosy/map2struct"
)

// @external_notifier(Lark Custom)
type LarkCustom struct {
	Domain    string `json:"domain" title:"Domain"`
	AppID     string `json:"app_id" title:"App ID"`
	AppSecret string `json:"app_secret" title:"App Secret"`
	OpenID    string `json:"open_id" title:"Open ID"`
	UserID    string `json:"user_id" title:"User ID"`
	UnionID   string `json:"union_id" title:"Union ID"`
	Email     string `json:"email" title:"Email"`
	ChatID    string `json:"chat_id" title:"Chat ID"`
}

func init() {
	RegisterExternalNotifier("lark_custom", func(ctx context.Context, n *model.ExternalNotify, msg *ExternalMessage) error {
		larkCustomConfig := &LarkCustom{}
		err := map2struct.WeakDecode(n.Config, larkCustomConfig)
		if err != nil {
			return err
		}
		if larkCustomConfig.AppID == "" || larkCustomConfig.AppSecret == "" {
			return ErrInvalidNotifierConfig
		}

		return sendLarkCustomApp(ctx, larkCustomConfig, msg.GetTitle(n.Language), msg.GetContent(n.Language))
	})
}

// sendLarkCustomApp sends a message to every receiver like the notify library
// does. That library gives no access to the client below it, which writes the
// error of a failed request to the standard error output. The error can repeat
// the request, which holds the app secret.
func sendLarkCustomApp(ctx context.Context, config *LarkCustom, title, content string) error {
	bot := lark.NewChatBot(config.AppID, config.AppSecret)
	bot.Logger().SetOutput(io.Discard)
	bot.SetDomain(lark.DomainLark)
	bot.SetClient(&http.Client{Timeout: 10 * time.Second})
	// Without a token the message is refused, and that error is reported. The
	// bot serves one message, so the token needs no renewal in the background.
	_, _ = bot.GetTenantAccessTokenInternal(true)

	send := func(bind func(*lark.MsgBuffer)) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		message := lark.NewMsgBuffer(lark.MsgPost).Post(lark.NewPostBuilder().Title(title).TextTag(content, 1, false).Render())
		bind(message)
		res, err := bot.PostMessage(message.Build())
		if err != nil {
			return fmt.Errorf("send message: %w", err)
		}
		if res.Code != 0 {
			return fmt.Errorf("send failed with error code %d, please see "+
				"https://open.larksuite.com/document/ukTMukTMukTM/ugjM14COyUjL4ITN for details", res.Code)
		}
		return nil
	}

	receivers := []func(*lark.MsgBuffer){
		func(message *lark.MsgBuffer) { message.BindOpenID(config.OpenID) },
		func(message *lark.MsgBuffer) { message.BindUserID(config.UserID) },
		func(message *lark.MsgBuffer) { message.BindUnionID(config.UnionID) },
		func(message *lark.MsgBuffer) { message.BindEmail(config.Email) },
		func(message *lark.MsgBuffer) { message.BindChatID(config.ChatID) },
	}
	if config.Domain != "" {
		receivers = append(receivers, func(*lark.MsgBuffer) { bot.SetDomain(config.Domain) })
	}
	for _, bind := range receivers {
		if err := send(bind); err != nil {
			return err
		}
	}
	return nil
}
