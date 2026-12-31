package notification

import (
	"context"
	"io"
	"maps"
	"net/http"
	"time"

	"github.com/0xJacky/Nginx-UI/model"
	"github.com/go-lark/lark/v2"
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

		return sendLarkCustomApp(ctx, n, larkCustomConfig, msg.GetTitle(n.Language), msg.GetContent(n.Language))
	})
}

// larkHTTPClient is an HTTP client in the form the Lark client asks for.
type larkHTTPClient struct{ *http.Client }

func (c larkHTTPClient) Do(ctx context.Context, request *http.Request) (*http.Response, error) {
	return c.Client.Do(request.WithContext(ctx))
}

// sendLarkCustomApp sends a message to every receiver like the notify library
// does. That library gives no access to the client below it, which writes the
// error of a failed request to the standard error output. The error can repeat
// the request, which holds the app secret.
func sendLarkCustomApp(
	ctx context.Context,
	record *model.ExternalNotify,
	config *LarkCustom,
	title, content string,
) error {
	bot := lark.NewChatBot(config.AppID, config.AppSecret)
	bot.Logger().SetOutput(io.Discard)
	bot.SetDomain(lark.DomainLark)
	bot.SetClient(larkHTTPClient{&http.Client{Timeout: 10 * time.Second}})

	if err := ctx.Err(); err != nil {
		return err
	}
	// The bot serves one message, so its token is stored without an end and is
	// never renewed, which would send the app secret again.
	bot.SetAutoRenew(false)
	token, err := bot.GetTenantAccessTokenInternal(ctx)
	code := 0
	if token != nil {
		code = token.Code
	}
	if err := larkError(record, "send message", code, err); err != nil {
		return err
	}
	// An error of a message can repeat the token, which is a credential as well.
	record = &model.ExternalNotify{Type: record.Type, Config: maps.Clone(record.Config)}
	record.Config["tenant_access_token"] = token.TenantAccessToken
	bot.SetTenantAccessToken(lark.TenantAccessToken{TenantAccessToken: token.TenantAccessToken})

	send := func(bind func(*lark.MsgBuffer)) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		message := lark.NewMsgBuffer(lark.MsgPost).Post(lark.NewPostBuilder().Title(title).TextTag(content, 1, false).Render())
		bind(message)
		res, err := bot.PostMessage(ctx, message.Build())
		code := 0
		if res != nil {
			code = res.Code
		}
		return larkError(record, "send message", code, err)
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
