package notification

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/0xJacky/Nginx-UI/model"
	"github.com/uozi-tech/cosy"
	"github.com/uozi-tech/cosy/map2struct"
)

const (
	telegramAPIBaseURL    = "https://api.telegram.org"
	telegramParseModeHTML = "HTML"
	telegramHTTPTimeout   = 30 * time.Second
	telegramMaxRespBytes  = 64 * 1024
)

// @external_notifier(Telegram)
type Telegram struct {
	BotToken        string `json:"bot_token" title:"Bot Token"`
	ChatID          string `json:"chat_id" title:"Chat ID"`
	MessageThreadID string `json:"message_thread_id" title:"Message Thread ID"`
	HTTPProxy       string `json:"http_proxy" title:"HTTP Proxy"`
}

var newTelegramHTTPClient = defaultTelegramHTTPClient

func defaultTelegramHTTPClient(httpProxy string) (*http.Client, error) {
	client := &http.Client{Timeout: telegramHTTPTimeout}
	if httpProxy != "" {
		proxyURL, err := url.Parse(httpProxy)
		if err != nil {
			// Both the message and the reason of a parse error can quote the
			// proxy password, so neither is passed on.
			return nil, cosy.WrapErrorWithParams(ErrInvalidNotifierField, "http_proxy",
				"not a valid URL like http://host:port, special characters in a user name or password must be percent-encoded")
		}
		client.Transport = &http.Transport{
			Proxy: http.ProxyURL(proxyURL),
			// The transport serves a single message, so nothing could reuse
			// the connection and it would stay open.
			DisableKeepAlives: true,
		}
	}
	return client, nil
}

type redactedTelegramError struct {
	msg string
	err error
}

func (e *redactedTelegramError) Error() string { return e.msg }
func (e *redactedTelegramError) Unwrap() error { return e.err }

func redactTelegramToken(s, token string) string {
	if token == "" {
		return s
	}
	escaped := url.PathEscape(token)
	if escaped != "" && escaped != token {
		s = strings.ReplaceAll(s, escaped, "[REDACTED]")
	}
	return strings.ReplaceAll(s, token, "[REDACTED]")
}

func sanitizeTelegramError(err error, token string) error {
	if err == nil {
		return nil
	}
	if urlErr, ok := errors.AsType[*url.Error](err); ok {
		sanitized := &url.Error{
			Op:  urlErr.Op,
			URL: redactTelegramToken(urlErr.URL, token),
			Err: urlErr.Err,
		}
		if msg := redactTelegramToken(sanitized.Error(), token); msg != sanitized.Error() {
			return &redactedTelegramError{msg: msg, err: urlErr.Err}
		}
		return sanitized
	}
	if msg := redactTelegramToken(err.Error(), token); msg != err.Error() {
		return &redactedTelegramError{msg: msg, err: err}
	}
	return err
}

func init() {
	RegisterExternalNotifier("telegram", func(ctx context.Context, n *model.ExternalNotify, msg *ExternalMessage) error {
		telegramConfig := &Telegram{}
		err := map2struct.WeakDecode(n.Config, telegramConfig)
		if err != nil {
			return err
		}
		if telegramConfig.BotToken == "" || telegramConfig.ChatID == "" {
			return ErrInvalidNotifierConfig
		}

		client, err := newTelegramHTTPClient(telegramConfig.HTTPProxy)
		if err != nil {
			return err
		}

		// ChatID must be an integer for telegram service.
		chatIDInt, err := strconv.ParseInt(telegramConfig.ChatID, 10, 64)
		if err != nil {
			return cosy.WrapErrorWithParams(ErrInvalidNotifierField, "chat_id", "must be a number")
		}

		// Check if chatIDInt is 0, which might indicate an empty or invalid input was parsed.
		if chatIDInt == 0 {
			return ErrTelegramChatIDZero
		}

		var messageThreadID int64
		if telegramConfig.MessageThreadID != "" {
			messageThreadID, err = strconv.ParseInt(
				telegramConfig.MessageThreadID, 10, 64,
			)
			if err != nil || messageThreadID <= 0 {
				return cosy.WrapErrorWithParams(ErrInvalidNotifierField, "message_thread_id", "must be a positive number")
			}
		}

		// In HTML mode Telegram rejects the whole message if it contains a
		// stray "<".
		text := html.EscapeString(msg.GetTitle(n.Language) + "\n" + msg.GetContent(n.Language))
		params := url.Values{
			"chat_id":    {strconv.FormatInt(chatIDInt, 10)},
			"text":       {text},
			"parse_mode": {telegramParseModeHTML},
		}
		if messageThreadID > 0 {
			params.Set("message_thread_id", strconv.FormatInt(messageThreadID, 10))
		}

		endpoint := telegramAPIBaseURL + "/bot" + url.PathEscape(telegramConfig.BotToken) + "/sendMessage"
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(params.Encode()))
		if err != nil {
			return fmt.Errorf("send message to chat %d: %w", chatIDInt, sanitizeTelegramError(err, telegramConfig.BotToken))
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

		resp, err := client.Do(req)
		if err != nil {
			return fmt.Errorf("send message to chat %d: %w", chatIDInt, sanitizeTelegramError(err, telegramConfig.BotToken))
		}
		defer resp.Body.Close()

		body, err := io.ReadAll(io.LimitReader(resp.Body, telegramMaxRespBytes))
		if err != nil {
			return fmt.Errorf("send message to chat %d: read response: %w", chatIDInt, sanitizeTelegramError(err, telegramConfig.BotToken))
		}

		var apiResp struct {
			OK          bool   `json:"ok"`
			ErrorCode   int    `json:"error_code"`
			Description string `json:"description"`
		}
		if err := json.Unmarshal(body, &apiResp); err != nil {
			if resp.StatusCode >= http.StatusBadRequest {
				return fmt.Errorf("send message to chat %d: telegram API error (%d): %s",
					chatIDInt, resp.StatusCode, http.StatusText(resp.StatusCode))
			}
			return fmt.Errorf("send message to chat %d: decode telegram API response: %w", chatIDInt, err)
		}
		if !apiResp.OK || resp.StatusCode >= http.StatusBadRequest {
			code := apiResp.ErrorCode
			if code == 0 {
				code = resp.StatusCode
			}
			desc := redactTelegramToken(apiResp.Description, telegramConfig.BotToken)
			if desc == "" {
				desc = http.StatusText(resp.StatusCode)
			}
			return fmt.Errorf("send message to chat %d: telegram API error (%d): %s", chatIDInt, code, desc)
		}

		return nil
	})
}
