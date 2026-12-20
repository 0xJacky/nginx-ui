package process

import (
	"context"
	"errors"
	"net"
	"net/http"
	"slices"
	"strings"

	cKernel "github.com/uozi-tech/cosy/kernel"
	"github.com/uozi-tech/cosy/logger"
)

// StartServers serves handler on listener with every one of servers, which are
// in order of priority. HTTP/3 is an extra: when its server cannot start, the
// others start without it. It binds a UDP port of its own that another program
// may hold, and it cannot run on the Unix socket that a child process listens
// on after a graceful restart. Neither may take down the UI, which is where
// HTTP/3 can be turned off again. Any other server that fails is an error.
func StartServers(ctx context.Context, listener net.Listener, handler http.Handler, servers []cKernel.Server) (*cKernel.ProtocolManager, error) {
	manager := cKernel.NewProtocolManager(handler)
	protocols := make([]string, 0, len(servers))
	for _, server := range servers {
		manager.AddServer(server)
		protocols = append(protocols, server.Protocol())
	}

	err := manager.StartAll(ctx, listener)
	if err == nil {
		logger.Infof("Server started successfully on %s, supporting: %s", listener.Addr(), strings.Join(protocols, ", "))
		return manager, nil
	}

	stopped := ctx.Err() != nil || errors.Is(err, net.ErrClosed)
	if stopped || !slices.Contains(protocols, cKernel.ProtocolH3) {
		return nil, err
	}
	logger.Errorf("HTTP/3 is not available, serving without it: %v", err)
	return StartServers(ctx, listener, handler, slices.DeleteFunc(slices.Clone(servers), func(server cKernel.Server) bool {
		return server.Protocol() == cKernel.ProtocolH3
	}))
}
