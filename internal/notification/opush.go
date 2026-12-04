package notification

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/0xJacky/Nginx-UI/model"
	"github.com/uozi-tech/cosy/map2struct"
)

// @external_notifier(Opush)
type Opush struct {
	PushURL string `json:"push_url" title:"Push URL"`
	Group   string `json:"group" title:"Group"`
}

type opushMessage struct {
	Title string `json:"title,omitempty"`
	Body  string `json:"body"`
	Level string `json:"level"`
	Group string `json:"group,omitempty"`
	URL   string `json:"url,omitempty"`
}

type opushResponse struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// opushLevel lets errors break through Focus and keeps the rest quiet
func opushLevel(notificationType string) string {
	if notificationType == "error" {
		return "timeSensitive"
	}
	return "active"
}

// validateOpushPushURL accepts the push URL of a device (https://opu.sh/<push-key>),
// a team channel (https://opu.sh/c/<channel-key>) or a self-hosted Opush server
func validateOpushPushURL(pushURL string) error {
	parsed, err := url.Parse(pushURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" ||
		parsed.RawQuery != "" || parsed.Fragment != "" || strings.Trim(parsed.Path, "/") == "" {
		return ErrInvalidNotifierConfig
	}
	return nil
}

func init() {
	RegisterExternalNotifier("opush", func(ctx context.Context, n *model.ExternalNotify, msg *ExternalMessage) error {
		opushConfig := &Opush{}
		err := map2struct.WeakDecode(n.Config, opushConfig)
		if err != nil {
			return err
		}
		opushConfig.PushURL = strings.TrimSpace(opushConfig.PushURL)
		if err := validateOpushPushURL(opushConfig.PushURL); err != nil {
			return err
		}

		message := opushMessage{
			Title: msg.GetTitle(n.Language),
			Body:  msg.GetContent(n.Language),
			Level: opushLevel(msg.GetType()),
			Group: strings.TrimSpace(opushConfig.Group),
		}
		// Only an absolute link can be opened from a phone
		if goTo := msg.GetGoToURL(); strings.HasPrefix(goTo, "http://") || strings.HasPrefix(goTo, "https://") {
			message.URL = goTo
		}

		payload, err := json.Marshal(message)
		if err != nil {
			return err
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodPost, opushConfig.PushURL, bytes.NewBuffer(payload))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", "Nginx-UI")

		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			// The push URL is a credential; keep it out of the error
			var urlErr *url.Error
			if errors.As(err, &urlErr) {
				return fmt.Errorf("opush request failed: %w", urlErr.Err)
			}
			return err
		}
		defer resp.Body.Close()

		body, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
		var result opushResponse
		_ = json.Unmarshal(body, &result)

		if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
			if result.Message != "" {
				return fmt.Errorf("opush returned status code %d: %s", resp.StatusCode, result.Message)
			}
			return fmt.Errorf("opush returned status code: %d", resp.StatusCode)
		}
		// Opush repeats the status in its JSON response
		if result.Code != 0 && result.Code != http.StatusOK {
			return fmt.Errorf("opush returned code %d: %s", result.Code, result.Message)
		}

		return nil
	})
}
