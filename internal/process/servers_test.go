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
