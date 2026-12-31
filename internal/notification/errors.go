package notification

import "github.com/uozi-tech/cosy"

const errorScope = "notification"

// Texts for the second parameter of ErrInvalidNotifierField. They must repeat
// nothing of the configuration.
const (
	hintLarkDomain     = "enter an address like https://open.feishu.cn"
	hintProxy          = "not a valid URL like http://host:port, special characters in a user name or password must be percent-encoded"
	hintNtfyPriority   = "must be a number between 1 and 5"
	hintNumber         = "must be a number"
	hintPositiveNumber = "must be a positive number"
)

// fieldHints are shown as they are, whatever words the credentials have.
var fieldHints = []string{hintLarkDomain, hintProxy, hintNtfyPriority, hintNumber, hintPositiveNumber}

var (
	e                         = cosy.NewErrorScope(errorScope)
	ErrNotifierNotFound       = e.New(404001, "notifier not found")
	ErrInvalidNotifierConfig  = e.New(400001, "invalid notifier config")
	ErrInvalidNotificationID  = e.New(400002, "invalid notification ID")
	ErrExternalNotifyNotFound = e.New(404002, "external notification configuration not found")
	ErrTelegramChatIDZero     = e.New(400003, "invalid Telegram Chat ID: cannot be zero")
	ErrInvalidNotifierField   = e.New(400004, "notifier config field {0} is invalid: {1}")
	ErrLarkReceiverMissing    = e.New(400005, "enter at least one receiver: Open ID, User ID, Union ID, Email or Chat ID")
)
