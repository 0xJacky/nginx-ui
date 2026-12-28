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
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// logNumberedLines logs 500 lines and returns their text.
func logNumberedLines(log *cert.Logger) (lines []string) {
	for i := range 500 {
		line := fmt.Sprintf("line %d", i)
		lines = append(lines, line)
		log.Info(translation.C(line))
	}
	return lines
}

// assertOutcomeAfterLog checks that messages are the log lines in their order
// and then one message with the outcome.
func assertOutcomeAfterLog(t *testing.T, lines []string, status string, messages []IssueCertResponse) {
	t.Helper()
	last := len(messages) - 1
	assert.Equal(t, status, messages[last].Status)
	var got []string
	for _, message := range messages[:last] {
		assert.Empty(t, message.Status)
		got = append(got, message.Message)
	}
	assert.Equal(t, lines, got)
}

// The client gets the whole log, and the outcome as the last message.
func TestIssueCertSendsTheOutcomeAfterTheWholeLog(t *testing.T) {
	for status, outcome := range map[string]error{Success: nil, Error: errors.New("refused")} {
		t.Run(status, func(t *testing.T) {
			var lines []string
			messages := issueOverWebSocketMessages(t, cert.ConfigPayload{ServerName: []string{"example.com"}},
				func(_ context.Context, _ string, _ *cert.ConfigPayload, log *cert.Logger) (*model.Cert, error) {
					lines = logNumberedLines(log)
					return &model.Cert{Model: model.Model{ID: 1}}, outcome
				})
			assertOutcomeAfterLog(t, lines, status, messages)
		})
	}
}

func TestIssueCertForNodeSendsTheOutcomeAfterTheWholeLog(t *testing.T) {
	original := issueForNode
	t.Cleanup(func() { issueForNode = original })
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/nodes/:id/issue/:name", IssueCertForNode)

	for status, outcome := range map[string]error{Success: nil, Error: errors.New("refused")} {
		t.Run(status, func(t *testing.T) {
			var lines []string
			issueForNode = func(_ context.Context, _ uint64, _ string, _ *cert.ConfigPayload, log *cert.Logger) (*cert.DelegatedIssue, error) {
				lines = logNumberedLines(log)
				return &cert.DelegatedIssue{Cert: &model.Cert{}}, outcome
			}
			messages := webSocketMessages(t, router, "/nodes/1/issue/example.com",
				cert.ConfigPayload{ServerName: []string{"example.com"}, ChallengeMethod: cert.DNS01})
			assertOutcomeAfterLog(t, lines, status, messages)
		})
	}
}

// A revocation has two logs, the one of Nginx UI and the one of the ACME
// library, which has the status "info". Both come before the outcome.
func TestRevokeCertSendsTheOutcomeAfterBothLogs(t *testing.T) {
	original := revokeCert
	t.Cleanup(func() { revokeCert = original })
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/certs/:id/revoke", RevokeCert)

	for status, outcome := range map[string]error{Success: nil, Error: errors.New("refused")} {
		t.Run(status, func(t *testing.T) {
			_, record := createUnrevokableCert(t)
			var lines []string
			revokeCert = func(_ context.Context, _ *model.Cert, _ cert.RevokeOptions, log *cert.Logger,
				logChan chan<- string) cert.RevokeResult {
				// Each log is the last one to end in one of the cases.
				if outcome != nil {
					lines = logNumberedLines(log)
				}
				for i := range 500 {
					logChan <- fmt.Sprintf("line %d", i)
				}
				if outcome == nil {
					lines = logNumberedLines(log)
				}
				close(logChan)
				return cert.RevokeResult{RevokeErr: outcome}
			}

			messages := webSocketMessages(t, router, fmt.Sprintf("/certs/%d/revoke", record.ID), nil)
			last := len(messages) - 1
			assert.Equal(t, status, messages[last].Status)
			got := map[string][]string{}
			for _, message := range messages[:last] {
				got[message.Status] = append(got[message.Status], message.Message)
			}
			assert.Equal(t, map[string][]string{"": lines, Info: lines}, got)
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
