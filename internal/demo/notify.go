package demo

import (
	"context"

	"github.com/0xJacky/Nginx-UI/internal/notification"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/uozi-tech/cosy/logger"
)

// installNotifierStubs makes external notifications of all channel types a no-op.
//
// The notifiers share no transport to swap, so this fills the slot in front of
// all of them, which also covers types added later and types of plugins.
func installNotifierStubs() {
	notification.SetSendOverride(func(_ context.Context, n *model.ExternalNotify, _ *notification.ExternalMessage) error {
		logger.Debugf("demo: dropped an outbound %s notification", n.Type)
		return nil
	})
}
