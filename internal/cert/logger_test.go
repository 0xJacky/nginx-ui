package cert

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/translation"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/go-acme/lego/v5/acme"
	legolog "github.com/go-acme/lego/v5/log"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const loggerTestTimeout = 20 * time.Second

// blockedReader is the reader of a stream logger that takes no message until
// release is called.
type blockedReader struct {
	mu       sync.Mutex
	messages []string
	gate     chan struct{}
	release  func()
}

func newBlockedReader(t *testing.T) *blockedReader {
	t.Helper()
	r := &blockedReader{gate: make(chan struct{})}
	r.release = sync.OnceFunc(func() { close(r.gate) })
	t.Cleanup(r.release)
	return r
}

func (r *blockedReader) sink(message *translation.Container) {
	<-r.gate
	r.mu.Lock()
	defer r.mu.Unlock()
	r.messages = append(r.messages, message.Message)
}

func (r *blockedReader) received() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.messages...)
}

// within fails the test when f does not return.
func within(t *testing.T, what string, f func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		f()
	}()
	select {
	case <-done:
	case <-time.After(loggerTestTimeout):
		t.Fatal(what + " does not return")
	}
}

func logLines(n int) []string {
	lines := make([]string, n)
	for i := range lines {
		lines[i] = fmt.Sprintf("line-%04d", i)
	}
	return lines
}

// matchingLines returns the "line-NNNN" tokens of messages in their order.
func matchingLines(messages []string) (lines []string) {
	for _, message := range messages {
		if i := strings.Index(message, "line-"); i >= 0 {
			lines = append(lines, message[i:i+len("line-0000")])
		}
	}
	return lines
}

func TestLoggerAcceptsLinesAfterClose(t *testing.T) {
	db := withDelegationDB(t)
	record := &model.Cert{Name: "example.com"}
	require.NoError(t, db.Create(record).Error)
	reader := newBlockedReader(t)
	reader.release()
	stream, closeStream := NewStreamLogger(reader.sink)

	for name, log := range map[string]*Logger{"websocket": NewLogger(), "stream": stream} {
		t.Run(name, func(t *testing.T) {
			log.SetCertModel(record)
			log.Info(translation.C("in time"))
			log.Close()
			require.NotPanics(t, func() {
				log.Info(translation.C("too late"))
				log.Error(errors.New("too late"))
				log.Close()
			})

			var stored model.Cert
			require.NoError(t, db.First(&stored, record.ID).Error)
			assert.JSONEq(t, `{"message":"in time"}`, stored.Log)
		})
	}
	closeStream()
	assert.Equal(t, []string{"in time"}, reader.received())
}

func TestLoggerNeverWaitsForItsReader(t *testing.T) {
	reader := newBlockedReader(t)
	log, closeLog := NewStreamLogger(reader.sink)
	lines := logLines(1000)
	within(t, "logging without a reader", func() {
		for _, line := range lines {
			log.Info(translation.C(line))
		}
	})
	assert.Empty(t, reader.received())

	reader.release()
	within(t, "closing the logger", closeLog)
	assert.Equal(t, lines, reader.received(), "Close waits for the reader")
}

func TestLoggerClosesWhileOthersLog(t *testing.T) {
	for range 200 {
		reader := newBlockedReader(t)
		reader.release()
		log, closeLog := NewStreamLogger(reader.sink)
		start := make(chan struct{})
		var writers sync.WaitGroup
		for range 4 {
			writers.Go(func() {
				<-start
				for _, line := range logLines(20) {
					log.Info(translation.C(line))
				}
			})
		}
		close(start)
		within(t, "closing the logger", closeLog)
		received := reader.received()
		writers.Wait()
		assert.Len(t, strings.Fields(strings.ReplaceAll(log.ToString(), "\n", " ")), len(received),
			"the reader gets exactly the recorded messages")
	}
}

// newFakeCAUser stores an account of a CA whose order endpoint is order.
func newFakeCAUser(t *testing.T, order http.HandlerFunc) *model.AcmeUser {
	t.Helper()
	db, _, _ := setupDefaultACMEUserTest(t, "", "")
	caURL := newFakeCA(t, map[string]http.HandlerFunc{"/order": order, "/revoke": order})
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	user := &model.AcmeUser{
		Name:         "test",
		Email:        "admin@example.com",
		CADir:        caURL + "/directory",
		Key:          model.PrivateKey{X: key.X, Y: key.Y, D: key.D},
		Registration: model.AcmeRegistration{URI: caURL + "/account/1", Body: acme.Account{Status: acme.StatusValid}},
	}
	require.NoError(t, query.Use(db).AcmeUser.Create(user))
	return user
}

// refuseAfterLogging answers a request with an error after the ACME library
// has logged lines. It keeps the logger the library used meanwhile, like a
// goroutine of the library that outlives the request.
func refuseAfterLogging(lines []string, kept **slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		*kept = legolog.Default()
		for _, line := range lines {
			legolog.Info(line)
		}
		writeACMEProblem(w, http.StatusForbidden, "unauthorized", "refused")
	}
}

// The caller closes the logger as soon as the issuance has ended. Everything
// the ACME library logged must be recorded by then, also when the reader is
// slow, and nothing may log to a closed channel afterwards.
func TestIssueCertHasLoggedEverythingWhenItReturns(t *testing.T) {
	lines := logLines(500)
	var kept *slog.Logger
	user := newFakeCAUser(t, refuseAfterLogging(lines, &kept))
	previous := legolog.Default()
	reader := newBlockedReader(t)
	log, closeLog := NewStreamLogger(reader.sink)

	within(t, "the issuance", func() {
		assert.ErrorContains(t, IssueCert(&ConfigPayload{
			ServerName: []string{"example.com"}, ChallengeMethod: HTTP01, ACMEUserID: user.ID,
		}, log), "refused")
	})
	assert.Same(t, previous, legolog.Default())
	require.NotNil(t, kept)
	var recorded string
	within(t, "reading the log", func() { recorded = log.ToString() })
	require.Equal(t, lines, matchingLines(strings.Split(recorded, "\n")))

	// A line that comes late still reaches a logger that is open.
	require.NotPanics(t, func() { kept.Info("line-late") })
	reader.release()
	within(t, "closing the logger", closeLog)
	assert.Equal(t, append(lines, "line-late"), matchingLines(reader.received()))
	require.NotPanics(t, func() { kept.Info("after close") })
}

func TestRevokeCertClosesTheLogAfterTheLastLine(t *testing.T) {
	lines := logLines(500)
	var kept *slog.Logger
	user := newFakeCAUser(t, refuseAfterLogging(lines, &kept))
	previous := legolog.Default()
	log := NewLogger()
	defer log.Close()

	logChan := make(chan string, 1)
	db := model.UseDB()
	require.NoError(t, db.AutoMigrate(&model.Cert{}))
	record := &model.Cert{ACMEUserID: user.ID, Resource: &model.CertificateResource{Certificate: validLeafPEM(t)}}
	require.NoError(t, db.Create(record).Error)
	results := make(chan RevokeResult, 1)
	go func() { results <- RevokeAndRemove(context.Background(), record, RevokeOptions{}, log, logChan) }()

	var received []string
	within(t, "reading the log", func() {
		for line := range logChan {
			received = append(received, line)
		}
	})
	assert.Equal(t, lines, matchingLines(received))
	assert.Same(t, previous, legolog.Default())
	require.ErrorContains(t, (<-results).RevokeErr, "refused")

	require.NotPanics(t, func() { within(t, "a late line", func() { kept.Info("too late") }) })
}
