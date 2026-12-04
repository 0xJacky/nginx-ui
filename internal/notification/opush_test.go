package notification

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/pofile"
)

func TestValidateOpushPushURL(t *testing.T) {
	valid := []string{
		"https://opu.sh/AbCdEfGhIjKlMnOpQrStUv",
		"https://opu.sh/c/CcCcCcCcCcCcCcCcCcCc42",
		"http://opush.internal:8080/api/AbCdEfGhIjKlMnOpQrStUv",
	}
	for _, pushURL := range valid {
		if err := validateOpushPushURL(pushURL); err != nil {
			t.Errorf("validateOpushPushURL(%q) error = %v, want nil", pushURL, err)
		}
	}

	invalid := []string{
		"",
		"AbCdEfGhIjKlMnOpQrStUv",
		"ftp://opu.sh/AbCdEfGhIjKlMnOpQrStUv",
		"https://opu.sh",
		"https://opu.sh/",
		"https://opu.sh/AbCdEfGhIjKlMnOpQrStUv?level=critical",
		"https://opu.sh/AbCdEfGhIjKlMnOpQrStUv#key",
	}
	for _, pushURL := range invalid {
		if err := validateOpushPushURL(pushURL); !errors.Is(err, ErrInvalidNotifierConfig) {
			t.Errorf("validateOpushPushURL(%q) error = %v, want ErrInvalidNotifierConfig", pushURL, err)
		}
	}
}

func TestOpushNotifierSendsPushPayload(t *testing.T) {
	withTranslationDict(t, map[string]pofile.Dict{
		"en": {},
	})

	var requestPath string
	var payload opushMessage

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestPath = r.URL.Path
		if r.Method != http.MethodPost {
			t.Fatalf("method = %s, want %s", r.Method, http.MethodPost)
		}
		if got := r.Header.Get("Content-Type"); got != "application/json" {
			t.Fatalf("Content-Type = %q, want application/json", got)
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatalf("Decode() error = %v", err)
		}
		_, _ = w.Write([]byte(`{"code":200,"message":"success"}`))
	}))
	defer server.Close()

	msg := &ExternalMessage{
		Notification: &model.Notification{
			Type:    model.NotificationError,
			Title:   "Certificate renewal failed",
			Content: "example.com",
			URL:     "https://nginx-ui.example.com/certificates",
		},
	}

	err := msg.SendWithConfig("opush", "en", map[string]string{
		"push_url": server.URL + "/AbCdEfGhIjKlMnOpQrStUv",
		"group":    " nginx-ui ",
	})
	if err != nil {
		t.Fatalf("SendWithConfig() error = %v", err)
	}

	if requestPath != "/AbCdEfGhIjKlMnOpQrStUv" {
		t.Fatalf("request path = %q, want /AbCdEfGhIjKlMnOpQrStUv", requestPath)
	}
	want := opushMessage{
		Title: "Certificate renewal failed",
		Body:  "example.com",
		Level: "timeSensitive",
		Group: "nginx-ui",
		URL:   "https://nginx-ui.example.com/certificates",
	}
	if payload != want {
		t.Fatalf("payload = %#v, want %#v", payload, want)
	}
}

func TestOpushNotifierLevelAndRelativeURL(t *testing.T) {
	withTranslationDict(t, map[string]pofile.Dict{
		"en": {},
	})

	var payload opushMessage
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		payload = opushMessage{}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatalf("Decode() error = %v", err)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	for _, notificationType := range []model.NotificationType{model.NotificationWarning, model.NotificationInfo, model.NotificationSuccess} {
		msg := &ExternalMessage{
			Notification: &model.Notification{
				Type:  notificationType,
				Title: "Reload Nginx",
				URL:   "/nginx",
			},
		}
		if err := msg.SendWithConfig("opush", "en", map[string]string{"push_url": server.URL + "/key"}); err != nil {
			t.Fatalf("SendWithConfig() error = %v", err)
		}
		if payload.Level != "active" {
			t.Errorf("level = %q, want active", payload.Level)
		}
		if payload.URL != "" || payload.Group != "" {
			t.Errorf("payload = %#v, want no url or group", payload)
		}
	}
}

func TestOpushNotifierReportsErrors(t *testing.T) {
	withTranslationDict(t, map[string]pofile.Dict{
		"en": {},
	})

	scenarios := []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{name: "http-error", status: http.StatusBadRequest, body: `{"code":400,"message":"device key not found"}`, want: "status code 400: device key not found"},
		{name: "http-error-without-json", status: http.StatusBadGateway, body: "bad gateway", want: "status code: 502"},
		{name: "error-in-json", status: http.StatusOK, body: `{"code":429,"message":"too many pushes"}`, want: "code 429: too many pushes"},
	}
	for _, scenario := range scenarios {
		t.Run(scenario.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(scenario.status)
				_, _ = w.Write([]byte(scenario.body))
			}))
			defer server.Close()

			msg := &ExternalMessage{Notification: &model.Notification{Title: "Test"}}
			err := msg.SendWithConfig("opush", "en", map[string]string{"push_url": server.URL + "/key"})
			if err == nil || !strings.Contains(err.Error(), scenario.want) {
				t.Fatalf("SendWithConfig() error = %v, want %q", err, scenario.want)
			}
		})
	}
}

func TestOpushNotifierKeepsPushURLOutOfErrors(t *testing.T) {
	withTranslationDict(t, map[string]pofile.Dict{
		"en": {},
	})

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	pushURL := server.URL + "/AbCdEfGhIjKlMnOpQrStUv"
	server.Close()

	msg := &ExternalMessage{Notification: &model.Notification{Title: "Test"}}
	err := msg.SendWithConfig("opush", "en", map[string]string{"push_url": pushURL})
	if err == nil {
		t.Fatal("SendWithConfig() error = nil, want a connection error")
	}
	if strings.Contains(err.Error(), "AbCdEfGhIjKlMnOpQrStUv") {
		t.Fatalf("error %q contains the push key", err.Error())
	}
}

func TestOpushNotifierRejectsMissingPushURL(t *testing.T) {
	msg := &ExternalMessage{Notification: &model.Notification{Title: "Test"}}
	err := msg.SendWithConfig("opush", "en", map[string]string{"group": "nginx-ui"})
	if !errors.Is(err, ErrInvalidNotifierConfig) {
		t.Fatalf("SendWithConfig() error = %v, want ErrInvalidNotifierConfig", err)
	}
}
