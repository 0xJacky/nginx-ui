package notification

import (
	"testing"

	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/pofile"
)

func withTranslationDict(t *testing.T, dict map[string]pofile.Dict) {
	t.Helper()

	original := catalogFor
	catalogFor = func(lang string) pofile.Dict {
		if catalog, ok := dict[lang]; ok {
			return catalog
		}
		return dict["en"]
	}
	t.Cleanup(func() { catalogFor = original })
}

func TestExternalMessageGetContentTranslatesAndInterpolates(t *testing.T) {
	withTranslationDict(t, map[string]pofile.Dict{
		"zh_CN": {
			"Certificate %{name} renewed successfully": "CERT %{name} OK",
		},
		"en": {},
	})

	msg := &ExternalMessage{
		Notification: &model.Notification{
			Content: "Certificate %{name} renewed successfully",
			Details: map[string]any{
				"name": "example.com",
			},
		},
	}

	got := msg.GetContent("zh_CN")
	want := "CERT example.com OK"
	if got != want {
		t.Fatalf("GetContent() = %q, want %q", got, want)
	}
}

func TestExternalMessageGetContentInterpolatesMissingTranslationKey(t *testing.T) {
	withTranslationDict(t, map[string]pofile.Dict{
		"en": {},
	})

	msg := &ExternalMessage{
		Notification: &model.Notification{
			Content: "Certificate %{name} renewal failed: %{error}",
			Details: map[string]any{
				"name":  "example.com",
				"error": "timeout",
			},
		},
	}

	got := msg.GetContent("en")
	want := "Certificate example.com renewal failed: timeout"
	if got != want {
		t.Fatalf("GetContent() = %q, want %q", got, want)
	}
}

func TestExternalMessageGetTemplateDataIncludesTypeAndGoToURL(t *testing.T) {
	withTranslationDict(t, map[string]pofile.Dict{
		"zh_CN": {
			"Error": "Error CN",
		},
		"en": {},
	})

	msg := &ExternalMessage{
		Notification: &model.Notification{
			Type:    model.NotificationError,
			Title:   "External Notification Test",
			Content: "This is a test message",
			URL:     "#/notifications",
		},
	}

	data := msg.GetTemplateData("zh_CN")
	if data.NotificationType != "error" {
		t.Fatalf("NotificationType = %q, want error", data.NotificationType)
	}
	if data.NotificationTypeI18n != "Error" {
		t.Fatalf("NotificationTypeI18n = %q, want Error", data.NotificationTypeI18n)
	}
	if data.NotificationTypeLabel != "Error CN" {
		t.Fatalf("NotificationTypeLabel = %q, want Error CN", data.NotificationTypeLabel)
	}
	if data.GoToURL != "#/notifications" {
		t.Fatalf("GoToURL = %q, want #/notifications", data.GoToURL)
	}
}

func TestExternalMessageMatchesLevel(t *testing.T) {
	for _, record := range []*model.ExternalNotify{{}, {Levels: []string{"warning", "error"}}, {Levels: []string{}}} {
		for _, level := range []model.NotificationType{model.NotificationInfo, model.NotificationSuccess, model.NotificationWarning, model.NotificationError} {
			msg := ExternalMessage{Notification: &model.Notification{Type: level}}
			want := record.Levels == nil || len(record.Levels) > 0 && (level == model.NotificationWarning || level == model.NotificationError)
			if got := msg.matchesLevel(record); got != want {
				t.Errorf("levels %#v, message %s: got %v, want %v", record.Levels, msg.GetType(), got, want)
			}
		}
	}
}
