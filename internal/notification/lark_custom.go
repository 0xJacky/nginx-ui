package notification

import (
	"context"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/0xJacky/Nginx-UI/model"
	"github.com/go-lark/lark/v2"
	"github.com/uozi-tech/cosy"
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
type larkHTTPClient struct {
	*http.Client
	// status is the HTTP status of the last answer. The Lark client ignores it.
	status int
}

func (c *larkHTTPClient) Do(ctx context.Context, request *http.Request) (*http.Response, error) {
	c.status = 0
	response, err := c.Client.Do(request.WithContext(ctx))
	if err == nil {
		c.status = response.StatusCode
	}
	return response, err
}

// larkHostName matches the host of a service. An IPv6 address is checked on its
// own.
var larkHostName = regexp.MustCompile(`^(?:[A-Za-z0-9_](?:[A-Za-z0-9_-]*[A-Za-z0-9_])?\.)*[A-Za-z0-9_](?:[A-Za-z0-9_-]*[A-Za-z0-9_])?\.?$`)

// larkServiceURL returns the base address of the API for the domain a user
// entered, such as "https://open.feishu.cn/". The app secret is sent there, so
// a value that leaves any doubt about the host is refused.
func larkServiceURL(domain string) (string, error) {
	domain = strings.TrimSpace(domain)
	if domain == "" {
		return lark.DomainLark, nil
	}
	invalid := cosy.WrapErrorWithParams(ErrInvalidNotifierField, "domain", hintLarkDomain)

	address := domain
	if !strings.Contains(domain, "://") {
		if !strings.ContainsAny(domain, ".:") {
			// A word like "feishu" names the service, not a host.
			return "", invalid
		}
		address = "https://" + domain
	}
	if strings.ContainsAny(address, `@?#\`) || strings.ContainsFunc(address, func(r rune) bool {
		return unicode.IsSpace(r) || !unicode.IsPrint(r)
	}) {
		return "", invalid
	}
	parsed, err := url.Parse(address)
	if err != nil || parsed.Scheme != "http" && parsed.Scheme != "https" || strings.HasSuffix(parsed.Host, ":") {
		return "", invalid
	}
	host, port := parsed.Hostname(), parsed.Port()
	if ip, err := netip.ParseAddr(host); err != nil && !larkHostName.MatchString(host) || ip.Zone() != "" {
		return "", invalid
	}
	if number, err := strconv.ParseUint(port, 10, 16); port != "" && (err != nil || number == 0) {
		return "", invalid
	}
	return parsed.Scheme + "://" + parsed.Host + strings.TrimRight(parsed.EscapedPath(), "/"), nil
}

// larkReceivers returns how a message is bound to each receiver that is set, in
// the order of the form.
func larkReceivers(config *LarkCustom) []func(*lark.MsgBuffer) {
	var receivers []func(*lark.MsgBuffer)
	for _, receiver := range []struct {
		id   string
		bind func(*lark.MsgBuffer, string) *lark.MsgBuffer
	}{
		{config.OpenID, (*lark.MsgBuffer).BindOpenID},
		{config.UserID, (*lark.MsgBuffer).BindUserID},
		{config.UnionID, (*lark.MsgBuffer).BindUnionID},
		{config.Email, (*lark.MsgBuffer).BindEmail},
		{config.ChatID, (*lark.MsgBuffer).BindChatID},
	} {
		if id := strings.TrimSpace(receiver.id); id != "" {
			receivers = append(receivers, func(message *lark.MsgBuffer) { receiver.bind(message, id) })
		}
	}
	return receivers
}

// larkAnswerError is larkError for a service whose address the user entered. A
// proxy in front of it can refuse a request without the code of Lark.
func larkAnswerError(record *model.ExternalNotify, status, code int, err error) error {
	if code == 0 && status >= http.StatusBadRequest {
		return &redactedError{text: fmt.Sprintf("send message: the service answered with status code %d", status)}
	}
	return larkError(record, "send message", code, err)
}

// sendLarkCustomApp sends a message to every receiver that is set, and stops at
// the first one that fails. The notify library gives no access to the client
// below it, which writes the error of a failed request to the standard error
// output. The error can repeat the request, which holds the app secret.
func sendLarkCustomApp(
	ctx context.Context,
	record *model.ExternalNotify,
	config *LarkCustom,
	title, content string,
) error {
	service, err := larkServiceURL(config.Domain)
	if err != nil {
		return err
	}
	receivers := larkReceivers(config)
	if len(receivers) == 0 {
		return ErrLarkReceiverMissing
	}

	bot := lark.NewChatBot(config.AppID, config.AppSecret)
	bot.Logger().SetOutput(io.Discard)
	bot.SetDomain(service)
	client := &larkHTTPClient{Client: &http.Client{Timeout: 10 * time.Second}}
	bot.SetClient(client)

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
	if err := larkAnswerError(record, client.status, code, err); err != nil {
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
		return larkAnswerError(record, client.status, code, err)
	}

	for _, bind := range receivers {
		if err := send(bind); err != nil {
			return err
		}
	}
	return nil
}
