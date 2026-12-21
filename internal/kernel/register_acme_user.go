package kernel

import (
	"context"

	"github.com/0xJacky/Nginx-UI/query"
	"github.com/uozi-tech/cosy/logger"
)

// RegisterAcmeUser registers a new account at the CA for every ACME user that
// asks for it on startup. It runs in the background, because a CA that rate
// limits or does not answer can keep it waiting for minutes; until it is done,
// issuance uses the current account of the user. A failed registration keeps
// that account, and the end of ctx skips the users not registered yet and
// stops the request for the account in progress.
func RegisterAcmeUser(ctx context.Context) {
	a := query.AcmeUser
	users, err := a.Where(a.RegisterOnStartup.Is(true)).Find()
	if err != nil {
		logger.Error("Failed to load the ACME users to register on startup:", err)
		return
	}
	for _, user := range users {
		if ctx.Err() != nil {
			return
		}
		if err := user.RegisterContext(ctx); err != nil {
			if ctx.Err() != nil {
				return
			}
			logger.Errorf("Failed to register ACME user %q on startup, it keeps its current account: %v", user.Name, err)
			continue
		}
		// Store only the new account, and only while the user still has the
		// email and CA directory it was registered with: the user may have
		// been edited in the meantime.
		info, err := a.Where(a.ID.Eq(user.ID), a.Email.Eq(user.Email), a.CADir.Eq(user.CADir)).
			Select(a.Key, a.Registration).
			Updates(user)
		if err != nil {
			logger.Errorf("Failed to save the new account of ACME user %q: %v", user.Name, err)
			continue
		}
		if info.RowsAffected == 0 {
			logger.Warnf("ACME user %q was changed or deleted while it was registered on startup, the new account is not stored", user.Name)
		}
	}
}
