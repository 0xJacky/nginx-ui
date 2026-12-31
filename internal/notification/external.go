package notification

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/0xJacky/Nginx-UI/internal/translation"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/0xJacky/pofile"
	"github.com/uozi-tech/cosy/logger"
)

var (
	externalNotifierRegistry      = make(map[string]ExternalNotifierHandlerFunc)
	externalNotifierRegistryMutex = &sync.RWMutex{}
	// sendOverride takes the place of every notifier when it is set.
	sendOverride ExternalNotifierHandlerFunc
)

// catalogFor returns the catalog messages in a language are translated with.
// Tests replace it.
var catalogFor = translation.Dict

type ExternalNotifierHandlerFunc func(ctx context.Context, n *model.ExternalNotify, msg *ExternalMessage) error

// externalNotifierHandler returns the notifier of a record. Every message, also
// a test message, goes through it.
func externalNotifierHandler(n *model.ExternalNotify) (ExternalNotifierHandlerFunc, error) {
	externalNotifierRegistryMutex.RLock()
	override := sendOverride
	externalNotifierRegistryMutex.RUnlock()
	if override != nil {
		return override, nil
	}
	if notifier, ok := builtinHandler(n.Type); ok {
		return notifier, nil
	}
	if notifier, ok := sourceHandler(n.Type); ok {
		return notifier, nil
	}
	return nil, ErrNotifierNotFound
}

// builtinHandler looks a notifier type up in the static registry.
func builtinHandler(notifierType string) (ExternalNotifierHandlerFunc, bool) {
	externalNotifierRegistryMutex.RLock()
	defer externalNotifierRegistryMutex.RUnlock()
	notifier, ok := externalNotifierRegistry[notifierType]
	return notifier, ok
}

func RegisterExternalNotifier(name string, handler ExternalNotifierHandlerFunc) {
	externalNotifierRegistryMutex.Lock()
	defer externalNotifierRegistryMutex.Unlock()
	externalNotifierRegistry[name] = handler
}

// SetSendOverride fills the slot that replaces the notifiers of all types,
// including those that are registered later or come from a source. nil empties
// it. internal/demo fills it on a demo node, nothing else does.
func SetSendOverride(handler ExternalNotifierHandlerFunc) {
	externalNotifierRegistryMutex.Lock()
	defer externalNotifierRegistryMutex.Unlock()
	sendOverride = handler
}

type ExternalMessage struct {
	Notification *model.Notification
}

type ExternalMessageTemplateData struct {
	Title                 string
	Content               string
	NotificationType      string
	NotificationTypeI18n  string
	NotificationTypeLabel string
	GoToURL               string
}

func notificationTypeCode(value model.NotificationType) string {
	switch value {
	case model.NotificationError:
		return "error"
	case model.NotificationWarning:
		return "warning"
	case model.NotificationInfo:
		return "info"
	case model.NotificationSuccess:
		return "success"
	default:
		return "info"
	}
}

func notificationTypeI18nKey(value model.NotificationType) string {
	switch value {
	case model.NotificationError:
		return "Error"
	case model.NotificationWarning:
		return "Warning"
	case model.NotificationInfo:
		return "Info"
	case model.NotificationSuccess:
		return "Success"
	default:
		return "Info"
	}
}

func (n *ExternalMessage) Send() {
	en := query.ExternalNotify
	externalNotifies, err := en.Where(en.Enabled.Is(true)).Find()
	if err != nil {
		logger.Error(err)
		return
	}
	n.send(externalNotifies)
}

// SendTo delivers a message only to the selected, currently enabled external
// notifier records. An empty selection intentionally sends no external message.
func (n *ExternalMessage) SendTo(ids []uint64) {
	if len(ids) == 0 {
		return
	}
	en := query.ExternalNotify
	externalNotifies, err := en.Where(en.Enabled.Is(true), en.ID.In(ids...)).Find()
	if err != nil {
		logger.Error(err)
		return
	}
	n.send(externalNotifies)
}

func (n *ExternalMessage) matchesLevel(record *model.ExternalNotify) bool {
	return record.Levels == nil || slices.Contains(record.Levels, n.GetType())
}

func (n *ExternalMessage) send(externalNotifies []*model.ExternalNotify) {
	ctx := context.Background()
	for _, externalNotify := range externalNotifies {
		if !n.matchesLevel(externalNotify) {
			continue
		}
		go n.sendToChannel(ctx, externalNotify)
	}
}

// sendToChannel delivers the message through one channel. Nobody waits for the
// result, so a failure is written to the log. It must not become a notification,
// which would be sent through the failing channel again.
func (n *ExternalMessage) sendToChannel(ctx context.Context, externalNotify *model.ExternalNotify) {
	if err := n.callNotifier(ctx, externalNotify); err != nil {
		logger.Errorf("External notification through channel %s failed: %s",
			describeChannel(externalNotify), failureReason(externalNotify, err))
	}
}

// callNotifier turns a panic of a notifier into an error, since it would end
// the process.
func (n *ExternalMessage) callNotifier(ctx context.Context, externalNotify *model.ExternalNotify) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("the notifier panicked: %v", r)
		}
	}()
	notifier, err := externalNotifierHandler(externalNotify)
	if err != nil {
		return err
	}
	return notifier(ctx, externalNotify, n)
}

// SendWithConfig sends the message with direct configuration parameters
func (n *ExternalMessage) SendWithConfig(notifyType, language string, config map[string]string) error {
	return n.SendWithConfigContext(context.Background(), notifyType, language, config)
}

// SendWithConfigContext sends a message with direct configuration parameters and a caller-owned context.
// The error can repeat a credential of the configuration, so it must not be logged or shown.
// SendTestMessageContext returns one that can.
func (n *ExternalMessage) SendWithConfigContext(
	ctx context.Context,
	notifyType, language string,
	config map[string]string,
) error {
	// Create a temporary ExternalNotify object with the provided parameters
	externalNotify := &model.ExternalNotify{
		Type:     notifyType,
		Language: language,
		Config:   config,
	}

	return n.callNotifier(ctx, externalNotify)
}

func (n *ExternalMessage) GetType() string {
	if n.Notification == nil {
		return notificationTypeCode(model.NotificationInfo)
	}

	return notificationTypeCode(n.Notification.Type)
}

func (n *ExternalMessage) GetTypeI18nKey() string {
	if n.Notification == nil {
		return notificationTypeI18nKey(model.NotificationInfo)
	}

	return notificationTypeI18nKey(n.Notification.Type)
}

func (n *ExternalMessage) GetTypeLabel(lang string) string {
	key := n.GetTypeI18nKey()

	label, err := catalogFor(lang).Translate(key)
	if err != nil {
		return key
	}

	return label
}

func (n *ExternalMessage) GetGoToURL() string {
	if n.Notification == nil {
		return ""
	}

	return strings.TrimSpace(n.Notification.URL)
}

func (n *ExternalMessage) GetTemplateData(lang string) ExternalMessageTemplateData {
	return ExternalMessageTemplateData{
		Title:                 n.GetTitle(lang),
		Content:               n.GetContent(lang),
		NotificationType:      n.GetType(),
		NotificationTypeI18n:  n.GetTypeI18nKey(),
		NotificationTypeLabel: n.GetTypeLabel(lang),
		GoToURL:               n.GetGoToURL(),
	}
}

func (n *ExternalMessage) GetTitle(lang string) string {
	if n.Notification == nil {
		return ""
	}

	title, err := catalogFor(lang).Translate(n.Notification.Title)
	if err != nil {
		return n.Notification.Title
	}

	return title
}

func (n *ExternalMessage) GetContent(lang string) string {
	if n.Notification == nil {
		return ""
	}

	if n.Notification.Details == nil {
		return n.Notification.Content
	}

	content, err := catalogFor(lang).Translate(n.Notification.Content, n.Notification.Details)
	if err != nil {
		return renderNotificationContent(n.Notification.Content, n.Notification.Details)
	}

	return content
}

func renderNotificationContent(content string, details any) string {
	rendered, err := pofile.Dict{content: content}.Translate(content, details)
	if err != nil {
		return content
	}

	return rendered
}
