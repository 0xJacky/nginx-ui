package notification

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/0xJacky/Nginx-UI/model"
)

type telegramRoundTripFunc func(*http.Request) (*http.Response, error)

func (f telegramRoundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

func TestTelegramNotifierSendsMessageToConfiguredTopic(t *testing.T) {
	originalFactory := newTelegramHTTPClient
	t.Cleanup(func() { newTelegramHTTPClient = originalFactory })

	var (
		sentForm        url.Values
		sentURL         string
		sentMethod      string
		sentContentType string
	)
	newTelegramHTTPClient = func(_ string) (*http.Client, error) {
		return &http.Client{Transport: telegramRoundTripFunc(
			func(request *http.Request) (*http.Response, error) {
				sentURL = request.URL.String()
				sentMethod = request.Method
				sentContentType = request.Header.Get("Content-Type")
				if err := request.ParseForm(); err != nil {
					t.Fatalf("ParseForm() error = %v", err)
				}
				sentForm = request.PostForm
				return &http.Response{
					StatusCode: http.StatusOK,
					Body: io.NopCloser(strings.NewReader(
						`{"ok":true,"result":{}}`,
					)),
					Header: make(http.Header),
				}, nil
			},
		)}, nil
	}

	message := &ExternalMessage{Notification: &model.Notification{
		Title:   "Sync Config Success",
		Content: "Configuration synchronized",
	}}
	err := message.SendWithConfigContext(context.Background(), "telegram", "en", map[string]string{
		"bot_token":         "123456:test-token",
		"chat_id":           "-1001234567890",
		"message_thread_id": "42",
	})
	if err != nil {
		t.Fatalf("SendWithConfigContext() error = %v", err)
	}

	if sentMethod != http.MethodPost {
		t.Fatalf("method = %q, want POST", sentMethod)
	}
	if sentContentType != "application/x-www-form-urlencoded" {
		t.Fatalf("Content-Type = %q", sentContentType)
	}
	wantURL := "https://api.telegram.org/bot123456:test-token/sendMessage"
	if sentURL != wantURL {
		t.Fatalf("URL = %q, want %q", sentURL, wantURL)
	}
	if got := sentForm.Get("chat_id"); got != "-1001234567890" {
		t.Fatalf("chat_id = %q", got)
	}
	if got := sentForm.Get("message_thread_id"); got != "42" {
		t.Fatalf("message_thread_id = %q", got)
	}
	if got := sentForm.Get("parse_mode"); got != telegramParseModeHTML {
		t.Fatalf("parse_mode = %q", got)
	}
	if got := sentForm.Get("text"); got != "Sync Config Success\nConfiguration synchronized" {
		t.Fatalf("text = %q", got)
	}
}

func TestTelegramNotifierEscapesHTMLInText(t *testing.T) {
	originalFactory := newTelegramHTTPClient
	t.Cleanup(func() { newTelegramHTTPClient = originalFactory })

	var sentText string
	newTelegramHTTPClient = func(_ string) (*http.Client, error) {
		return &http.Client{Transport: telegramRoundTripFunc(
			func(request *http.Request) (*http.Response, error) {
				if err := request.ParseForm(); err != nil {
					t.Fatalf("ParseForm() error = %v", err)
				}
				sentText = request.PostForm.Get("text")
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(strings.NewReader(`{"ok":true,"result":{}}`)),
					Header:     make(http.Header),
				}, nil
			},
		)}, nil
	}

	message := &ExternalMessage{Notification: &model.Notification{
		Title:   "Sync Certificate & Key Error",
		Content: "invalid character '<' looking for beginning of value",
	}}
	err := message.SendWithConfigContext(context.Background(), "telegram", "en", map[string]string{
		"bot_token": "123456:test-token",
		"chat_id":   "-1001234567890",
	})
	if err != nil {
		t.Fatalf("SendWithConfigContext() error = %v", err)
	}

	want := "Sync Certificate &amp; Key Error\ninvalid character &#39;&lt;&#39; looking for beginning of value"
	if sentText != want {
		t.Fatalf("text = %q, want %q", sentText, want)
	}
}

func TestTelegramNotifierRejectsInvalidMessageThreadID(t *testing.T) {
	message := &ExternalMessage{Notification: &model.Notification{}}
	err := message.SendWithConfig("telegram", "en", map[string]string{
		"bot_token":         "test-token",
		"chat_id":           "-1001234567890",
		"message_thread_id": "not-a-number",
	})
	if err == nil || !strings.Contains(err.Error(), "Message Thread ID") {
		t.Fatalf("error = %v", err)
	}
}

func TestTelegramNotifierReturnsAPIError(t *testing.T) {
	originalFactory := newTelegramHTTPClient
	t.Cleanup(func() { newTelegramHTTPClient = originalFactory })

	const secretToken = "999999:super-secret-bot-token"
	newTelegramHTTPClient = func(_ string) (*http.Client, error) {
		return &http.Client{Transport: telegramRoundTripFunc(
			func(_ *http.Request) (*http.Response, error) {
				return &http.Response{
					StatusCode: http.StatusBadRequest,
					Body: io.NopCloser(strings.NewReader(
						`{"ok":false,"error_code":400,"description":"Bad Request: chat not found"}`,
					)),
					Header: make(http.Header),
				}, nil
			},
		)}, nil
	}

	message := &ExternalMessage{Notification: &model.Notification{
		Title:   "Alert",
		Content: "Disk full",
	}}
	err := message.SendWithConfigContext(context.Background(), "telegram", "en", map[string]string{
		"bot_token": secretToken,
		"chat_id":   "-1001234567890",
	})
	if err == nil {
		t.Fatal("expected error from Telegram API failure")
	}
	if !strings.Contains(err.Error(), "telegram API error (400): Bad Request: chat not found") {
		t.Fatalf("unexpected error message: %v", err)
	}
	if strings.Contains(err.Error(), secretToken) {
		t.Fatalf("error leaked bot token: %v", err)
	}
}

func TestTelegramNotifierRedactsBotTokenOnTransportError(t *testing.T) {
	originalFactory := newTelegramHTTPClient
	t.Cleanup(func() { newTelegramHTTPClient = originalFactory })

	const secretToken = "987654:AABBccDDeeFF-secret/token"
	transportErr := errors.New("dial tcp: connection refused")
	newTelegramHTTPClient = func(_ string) (*http.Client, error) {
		return &http.Client{Transport: telegramRoundTripFunc(
			func(_ *http.Request) (*http.Response, error) {
				return nil, transportErr
			},
		)}, nil
	}

	message := &ExternalMessage{Notification: &model.Notification{
		Title:   "Alert",
		Content: "Test",
	}}
	err := message.SendWithConfigContext(context.Background(), "telegram", "en", map[string]string{
		"bot_token": secretToken,
		"chat_id":   "-1001234567890",
	})
	if err == nil {
		t.Fatal("expected transport error")
	}
	if !errors.Is(err, transportErr) {
		t.Fatalf("expected error to wrap transportErr, got %v", err)
	}
	if strings.Contains(err.Error(), secretToken) || strings.Contains(err.Error(), url.PathEscape(secretToken)) {
		t.Fatalf("transport error leaked bot token: %v", err)
	}
	if !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("expected redacted placeholder in error: %v", err)
	}
}
