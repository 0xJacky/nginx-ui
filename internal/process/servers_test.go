package process

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	cKernel "github.com/uozi-tech/cosy/kernel"
)

// brokenServer fails to start with err.
type brokenServer struct {
	protocol string
	err      error
}

func (s brokenServer) Start(context.Context, net.Listener, http.Handler) error { return s.err }
func (s brokenServer) Shutdown(context.Context) error                          { return nil }
func (s brokenServer) Protocol() string                                        { return s.protocol }

func TestStartServersServesWithoutHTTP3WhenItCannotStart(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) })

	manager, err := StartServers(t.Context(), listener, handler, []cKernel.Server{
		brokenServer{cKernel.ProtocolH3, errors.New("address already in use")},
		cKernel.NewHTTPServer(),
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = manager.ShutdownAll(context.Background()) })

	response, err := (&http.Client{Timeout: 5 * time.Second}).Get("http://" + listener.Addr().String())
	require.NoError(t, err)
	defer response.Body.Close()
	assert.Equal(t, http.StatusTeapot, response.StatusCode)
}

func TestStartServersReportsEveryOtherFailure(t *testing.T) {
	for name, want := range map[string]error{
		"cannot serve": errors.New("broken"),
		// A child process has already taken over the listener.
		"listener closed": fmt.Errorf("serve: %w", net.ErrClosed),
	} {
		t.Run(name, func(t *testing.T) {
			listener, err := net.Listen("tcp", "127.0.0.1:0")
			require.NoError(t, err)
			defer listener.Close()

			_, err = StartServers(t.Context(), listener, http.NotFoundHandler(), []cKernel.Server{
				brokenServer{cKernel.ProtocolH1, want},
			})
			require.ErrorIs(t, err, want)
		})
	}
}

// A request may be what asked for the restart, so it gets its response when a
// new process takes over. A process that is told to stop does not wait.
func TestShutdownWaitsForRequestsOnlyDuringAHandover(t *testing.T) {
	for name, tt := range map[string]struct {
		cause    error
		finishes bool
	}{
		"replaced": {ErrReplaced, true},
		"stopped":  {nil, false},
	} {
		t.Run(name, func(t *testing.T) {
			listener, err := net.Listen("tcp", "127.0.0.1:0")
			require.NoError(t, err)
			running, release := make(chan struct{}), make(chan struct{})
			handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				close(running)
				<-release
				w.WriteHeader(http.StatusTeapot)
			})
			main, stop := context.WithCancelCause(t.Context())
			program, cancel := context.WithCancelCause(main)
			defer cancel(nil)
			manager, err := StartServers(program, listener, handler, []cKernel.Server{cKernel.NewHTTPServer()})
			require.NoError(t, err)

			type result struct {
				status int
				err    error
			}
			answered := make(chan result, 1)
			go func() {
				response, err := http.Get("http://" + listener.Addr().String())
				if err != nil {
					answered <- result{err: err}
					return
				}
				defer response.Body.Close()
				answered <- result{status: response.StatusCode}
			}()
			<-running

			stop(tt.cause)
			shutdown, cancelShutdown := ShutdownContext(program)
			defer cancelShutdown()
			done := make(chan error, 1)
			go func() { done <- manager.ShutdownAll(shutdown) }()

			if !tt.finishes {
				assert.Error(t, (<-answered).err)
				assert.ErrorIs(t, <-done, context.Canceled)
				close(release)
				return
			}
			select {
			case <-done:
				t.Fatal("the shutdown did not wait for the request")
			case <-time.After(200 * time.Millisecond):
			}
			close(release)
			got := <-answered
			require.NoError(t, got.err)
			assert.Equal(t, http.StatusTeapot, got.status)
			assert.NoError(t, <-done)
		})
	}
}
