package user

import (
	"errors"
	"net"
	"net/http"
	"testing"
	"time"

	internaluser "github.com/0xJacky/Nginx-UI/internal/user"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// trackUserConnection tracks one end of a pipe as an open WebSocket
// connection of the user and returns the other end.
func trackUserConnection(t *testing.T, u *model.User) net.Conn {
	t.Helper()
	server, peer := net.Pipe()
	conn := internaluser.TrackMFAConnection(server, u.ID, u.MFAVersion, u.Role)
	t.Cleanup(func() {
		_ = conn.Close()
		_ = peer.Close()
	})
	return peer
}

// requirePeerClosed fails unless the tracked end of peer is already closed.
// The poller first ticks after a second, so a close seen within the short
// wait comes from the request itself.
func requirePeerClosed(t *testing.T, peer net.Conn) {
	t.Helper()
	_ = peer.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
	_, err := peer.Read(make([]byte, 1))
	require.Error(t, err)
	var netErr net.Error
	require.False(t, errors.As(err, &netErr) && netErr.Timeout(), "connection is still open")
}

func requirePeerOpen(t *testing.T, peer net.Conn) {
	t.Helper()
	_ = peer.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
	_, err := peer.Read(make([]byte, 1))
	var netErr net.Error
	require.True(t, errors.As(err, &netErr) && netErr.Timeout(), "connection was closed: %v", err)
}

func countUserTokens(t *testing.T, db *gorm.DB, id uint64) int64 {
	t.Helper()
	var count int64
	require.NoError(t, db.Model(&model.AuthToken{}).Where("user_id = ?", id).Count(&count).Error)
	return count
}

func TestManageUserDeactivationRevokesSessionsAndClosesConnections(t *testing.T) {
	tests := []struct {
		name   string
		method string
		path   string
		body   any
		status int
	}{
		{name: "disable", method: http.MethodPost, path: "/api/users/2", body: gin.H{"status": false}, status: http.StatusOK},
		{name: "soft delete", method: http.MethodDelete, path: "/api/users/2", status: http.StatusNoContent},
		{name: "permanent delete", method: http.MethodDelete, path: "/api/users/2?permanent=1", status: http.StatusNoContent},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fixture := setupManageUserAuthorizationFixture(t)
			var managed model.User
			require.NoError(t, fixture.database.First(&managed, 2).Error)
			session, err := internaluser.GenerateJWT(&managed)
			require.NoError(t, err)
			admin := &model.User{Model: model.Model{ID: 1}}
			managedConn := trackUserConnection(t, &managed)
			adminConn := trackUserConnection(t, admin)

			response := performUserRequest(fixture.router, tt.method, tt.path, fixture.interactiveToken, tt.body)
			require.Equal(t, tt.status, response.Code, response.Body.String())

			requirePeerClosed(t, managedConn)
			require.Zero(t, countUserTokens(t, fixture.database, managed.ID))
			_, ok := internaluser.GetTokenUser(session.Token)
			require.False(t, ok)

			// The administrator who made the change is not affected.
			requirePeerOpen(t, adminConn)
			require.NotZero(t, countUserTokens(t, fixture.database, admin.ID))
		})
	}
}

// A user recovered after a soft delete has to sign in again: the sessions from
// before the delete stay revoked.
func TestManageUserRecoverDoesNotReviveSessions(t *testing.T) {
	fixture := setupManageUserAuthorizationFixture(t)
	var managed model.User
	require.NoError(t, fixture.database.First(&managed, 2).Error)
	session, err := internaluser.GenerateJWT(&managed)
	require.NoError(t, err)

	response := performUserRequest(fixture.router, http.MethodDelete, "/api/users/2", fixture.interactiveToken, nil)
	require.Equal(t, http.StatusNoContent, response.Code, response.Body.String())
	response = performUserRequest(fixture.router, http.MethodPatch, "/api/users/2", fixture.interactiveToken, nil)
	require.Equal(t, http.StatusNoContent, response.Code, response.Body.String())
	require.NoError(t, fixture.database.First(&model.User{}, 2).Error)

	_, ok := internaluser.GetTokenUser(session.Token)
	require.False(t, ok)
	_, ok = internaluser.GetTokenUserByShortToken(session.ShortToken)
	require.False(t, ok)
}

func TestManageUserOtherChangesKeepSessionsAndConnections(t *testing.T) {
	fixture := setupManageUserAuthorizationFixture(t)
	var managed model.User
	require.NoError(t, fixture.database.First(&managed, 2).Error)
	session, err := internaluser.GenerateJWT(&managed)
	require.NoError(t, err)
	managedConn := trackUserConnection(t, &managed)
	admin := &model.User{Model: model.Model{ID: 1}}
	adminConn := trackUserConnection(t, admin)

	// Renaming a user leaves the user's sessions alone.
	response := performUserRequest(fixture.router, http.MethodPost, "/api/users/2", fixture.interactiveToken, gin.H{"name": "renamed-user"})
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	requirePeerOpen(t, managedConn)
	_, ok := internaluser.GetTokenUser(session.Token)
	require.True(t, ok)

	// A refused delete revokes nothing.
	response = performUserRequest(fixture.router, http.MethodDelete, "/api/users/1", fixture.interactiveToken, nil)
	require.NotEqual(t, http.StatusNoContent, response.Code, response.Body.String())
	requirePeerOpen(t, adminConn)
	require.NotZero(t, countUserTokens(t, fixture.database, admin.ID))
}
