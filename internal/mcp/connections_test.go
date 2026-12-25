package mcp

import (
	"net"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/model"
	"github.com/stretchr/testify/require"
)

func TestServiceTokenConnectionEndsWithToken(t *testing.T) {
	previous := tokenPollInterval
	tokenPollInterval = 5 * time.Millisecond
	t.Cleanup(func() { tokenPollInterval = previous })

	revoke := func(t *testing.T, id string, _ *model.User) { require.NoError(t, RevokeServiceToken(id)) }
	updateToken := func(column string, value any) func(*testing.T, string, *model.User) {
		return func(t *testing.T, id string, _ *model.User) {
			require.NoError(t, model.UseDB().Model(&model.MCPServiceToken{}).Where("public_id = ?", id).Update(column, value).Error)
		}
	}
	updateCreator := func(column string, value any) func(*testing.T, string, *model.User) {
		return func(t *testing.T, _ string, creator *model.User) {
			require.NoError(t, model.UseDB().Model(creator).Update(column, value).Error)
		}
	}
	for name, change := range map[string]func(*testing.T, string, *model.User){
		"revoked": revoke,
		"rotated": func(t *testing.T, id string, _ *model.User) {
			_, _, err := RotateServiceToken(id)
			require.NoError(t, err)
		},
		"expired":          updateToken("expires_at", time.Now().Add(-time.Minute)),
		"creator demoted":  updateCreator("role", model.UserRoleReadOnly),
		"creator disabled": updateCreator("status", false),
		"creator deleted": func(t *testing.T, _ string, creator *model.User) {
			require.NoError(t, model.UseDB().Delete(creator).Error)
		},
	} {
		t.Run(name, func(t *testing.T) {
			database, err := setupServiceTokenTest(t).DB()
			require.NoError(t, err)
			// The in-memory database refuses to read while another connection writes.
			database.SetMaxOpenConns(1)
			creator := &model.User{Name: "creator", Status: true, Role: model.UserRoleAdmin}
			require.NoError(t, model.UseDB().Create(creator).Error)
			record, raw, err := CreateServiceToken("ws", []string{model.APITokenScopeWrite}, nil, creator.ID)
			require.NoError(t, err)
			principal, err := VerifyServiceToken(raw, time.Now())
			require.NoError(t, err)

			server, client := net.Pipe()
			t.Cleanup(func() { _ = client.Close() })
			tracked := TrackServiceTokenConnection(server, principal)
			t.Cleanup(func() { _ = tracked.Close() })

			// Using the token again and other tokens do not end it.
			_, err = VerifyServiceToken(raw, time.Now())
			require.NoError(t, err)
			require.NoError(t, client.SetReadDeadline(time.Now().Add(20*tokenPollInterval)))
			_, err = client.Read(make([]byte, 1))
			var timeout net.Error
			require.ErrorAs(t, err, &timeout)
			require.True(t, timeout.Timeout())

			// Set the deadline first: a pipe that is already closed refuses it.
			require.NoError(t, client.SetReadDeadline(time.Now().Add(10*time.Second)))
			change(t, record.PublicID, creator)
			_, err = client.Read(make([]byte, 1))
			require.Error(t, err)
			require.False(t, isTimeout(err), "the connection stayed open")
		})
	}
}

func isTimeout(err error) bool {
	timeout, ok := err.(net.Error)
	return ok && timeout.Timeout()
}
