package certificate

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/cert"
	"github.com/0xJacky/Nginx-UI/internal/helper"
	"github.com/0xJacky/Nginx-UI/internal/translation"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The client gets the whole log, and the outcome as the last message.
func TestIssueCertSendsTheOutcomeAfterTheWholeLog(t *testing.T) {
	for status, outcome := range map[string]error{Success: nil, Error: errors.New("refused")} {
		t.Run(status, func(t *testing.T) {
			var want []string
			messages := issueOverWebSocketMessages(t, cert.ConfigPayload{ServerName: []string{"example.com"}},
				func(_ context.Context, _ string, _ *cert.ConfigPayload, log *cert.Logger) (*model.Cert, error) {
					for i := range 500 {
						line := fmt.Sprintf("line %d", i)
						want = append(want, line)
						log.Info(translation.C(line))
					}
					return &model.Cert{Model: model.Model{ID: 1}}, outcome
				})

			last := len(messages) - 1
			assert.Equal(t, status, messages[last].Status)
			var got []string
			for _, message := range messages[:last] {
				assert.Empty(t, message.Status)
				got = append(got, message.Message)
			}
			assert.Equal(t, want, got)
		})
	}
}

// The revocation waits for the reader of its log, so the reader must not stop
// when the client is gone.
func TestRevokeLogIsReadToTheEndWithoutAClient(t *testing.T) {
	upgraded := make(chan *websocket.Conn, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if assert.NoError(t, err) {
			upgraded <- conn
		}
	}))
	t.Cleanup(server.Close)
	client, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	require.NoError(t, err)
	require.NoError(t, client.Close())
	conn := <-upgraded
	require.NoError(t, conn.Close())

	logChan := make(chan string)
	done := make(chan struct{})
	go func() {
		defer close(done)
		handleRevokeCertLogChan(helper.NewSafeWebSocketWriter(conn), logChan)
	}()
	for range 10 {
		select {
		case logChan <- "line":
		case <-time.After(10 * time.Second):
			t.Fatal("nobody reads the log any more")
		}
	}
	close(logChan)
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the reader does not end")
	}
}
