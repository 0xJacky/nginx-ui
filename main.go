package main

import (
	"context"
	"crypto/tls"
	"net"
	"os"
	"os/signal"
	"runtime/debug"
	"syscall"

	"github.com/0xJacky/Nginx-UI/internal/cert"
	"github.com/0xJacky/Nginx-UI/internal/cmd"
	"github.com/0xJacky/Nginx-UI/internal/process"

	"code.pfad.fr/risefront"
	"github.com/0xJacky/Nginx-UI/internal/analytic"
	"github.com/0xJacky/Nginx-UI/internal/kernel"
	"github.com/0xJacky/Nginx-UI/internal/middleware"
	"github.com/0xJacky/Nginx-UI/internal/migrate"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/router"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/uozi-tech/cosy"
	cKernel "github.com/uozi-tech/cosy/kernel"
	"github.com/uozi-tech/cosy/logger"
	cRouter "github.com/uozi-tech/cosy/router"
	cSettings "github.com/uozi-tech/cosy/settings"
)

func Program(ctx context.Context, confPath string) func(l []net.Listener) error {
	return func(l []net.Listener) error {
		listener := process.NewLifecycleListener(l[0])
		programCtx, programCancel := context.WithCancelCause(ctx)
		defer programCancel(nil)

		cosy.RegisterMigrationsBeforeAutoMigrate(migrate.BeforeAutoMigrate)

		cosy.RegisterModels(model.GenerateAllModel()...)

		cosy.RegisterMigration(migrate.Migrations)

		cosy.RegisterInitFunc(func() {
			defer kernel.RecoverWithLocalPanicLog()

			kernel.Boot(programCtx)
			router.InitRouter()
		})

		// Initialize settings package
		settings.Init(confPath)

		// Set gin mode
		gin.SetMode(cSettings.ServerSettings.RunMode)

		// Initialize logger package
		logger.Init(cSettings.ServerSettings.RunMode)
		defer logger.Sync()
		defer logger.Info("Server exited")

		// Gin router initialization. It returns an error for an invalid trusted
		// proxy, which router.InitRouter reports together with those of [auth].
		_ = cRouter.Init()

		// Kernel boot
		cKernel.Boot(programCtx)

		// Get the HTTP handler from Cosy router. Plugin package uploads are
		// far larger than the request body cap, see middleware.LargeUploads.
		handler := middleware.LargeUploads(cRouter.GetEngine())

		// Configure TLS if HTTPS is enabled
		var tlsConfig *tls.Config
		if cSettings.ServerSettings.EnableHTTPS {
			// Load TLS certificate
			err := cert.LoadServerTLSCertificate()
			if err != nil {
				logger.Fatalf("Failed to load TLS certificate: %v", err)
				return err
			}

			// Configure ALPN protocols based on settings
			// Protocol negotiation priority is fixed: h3 -> h2 -> h1
			var nextProtos []string
			if cSettings.ServerSettings.EnableH3 {
				nextProtos = append(nextProtos, "h3")
			}
			if cSettings.ServerSettings.EnableH2 {
				nextProtos = append(nextProtos, "h2")
			}
			// HTTP/1.1 is always supported as fallback
			nextProtos = append(nextProtos, "http/1.1")

			tlsConfig = &tls.Config{
				GetCertificate: func(clientHello *tls.ClientHelloInfo) (*tls.Certificate, error) {
					return cert.GetServerTLSCertificate()
				},
				MinVersion: tls.VersionTLS12,
				NextProtos: nextProtos,
			}
		}

		// Start the servers
		servers, err := process.StartServers(programCtx, listener, handler, cKernel.CreateServers(tlsConfig))
		if err != nil {
			if !kernel.IsUnknownServerListenError(err) {
				// Stopped, or replaced by a new process, while still starting.
				// Exiting here would also close the public listener, which the
				// first process holds for all that follow it.
				logger.Infof("Stopped before the servers were running: %v", err)
				return nil
			}
			logger.Fatalf("Failed to start servers: %v", err)
			return err
		}

		select {
		case <-programCtx.Done():
		case <-listener.Done():
			logger.Info("Listener closed during process handover, stopping program services")
			programCancel(process.ErrReplaced)
		}

		// Graceful shutdown
		logger.Info("Shutting down servers...")
		shutdownCtx, cancel := process.ShutdownContext(programCtx)
		defer cancel()
		if err := servers.ShutdownAll(shutdownCtx); err != nil {
			if kernel.IsUnknownServerListenError(err) {
				logger.Errorf("Error during server shutdown: %v", err)
			}
		}
		analytic.FlushHistory()

		return nil
	}
}

//go:generate go generate ./cmd/...
func main() {
	appCmd := cmd.NewAppCmd()

	confPath := appCmd.String("config")
	settings.Init(confPath)

	configuredNetwork, configuredAddress, err := settings.ListenerSettings.Address(*cSettings.ServerSettings)
	if err != nil {
		logger.Fatalf("Invalid listener configuration: %v", err)
		return
	}
	// After a graceful restart the parent process keeps the public listener,
	// so a child must follow the parent's transport even if app.ini changed.
	network, address, firstProcess, listenerChanged := process.ResolveActiveListener(configuredNetwork, configuredAddress)
	if listenerChanged {
		logger.Warnf("Listener configuration changed to %s %s, but the running parent keeps %s %s; stop and start Nginx UI to apply the new listener",
			configuredNetwork, configuredAddress, network, address)
	}
	socketMode, _ := settings.ListenerSettings.Mode()
	if firstProcess && network == "unix" {
		if err := process.PrepareUnixSocket(address); err != nil {
			logger.Fatalf("Prepare listener socket: %v", err)
			return
		}
	}
	process.ConfigureProxyProtocol(network)

	mainCtx, mainCancel := signal.NotifyContext(context.Background(), syscall.SIGHUP, syscall.SIGINT, syscall.SIGTERM)
	defer mainCancel()

	if firstProcess {
		pidPath := cmd.PIDFilePath(appCmd)
		managed, err := process.WritePIDFile(pidPath)
		if err != nil {
			logger.Fatalf("Failed to write PID file: %v", err)
		}
		if managed {
			defer process.RemovePIDFile(pidPath)
		}
	}

	kernel.Anchor()

	var programCancel context.CancelCauseFunc

	err = risefront.New(mainCtx, risefront.Config{
		Run: func(l []net.Listener) error {
			// The socket inherits the process umask when risefront binds it;
			// apply the configured mode so the reverse proxy user can connect.
			if network == "unix" {
				if err := process.ApplyUnixSocketMode(address, socketMode); err != nil {
					logger.Errorf("Apply listener socket mode: %v", err)
				}
			}
			// Create a new context for the program itself, derived from the main context.
			programCtx, cancel := context.WithCancelCause(mainCtx)
			// Store the cancel function so the Shutdown callback can use it.
			programCancel = cancel
			err := Program(programCtx, confPath)(l)

			// After a graceful handover this process does not exit: risefront
			// keeps it alive as a connection proxy in front of the newly spawned
			// binary. Its heap is dead but not yet returned to the OS, and inside
			// a memory-limited container the retired resident set is charged
			// against the same limit as the new process. Hand it back eagerly
			// instead of waiting for the background scavenger.
			debug.FreeOSMemory()

			return err
		},
		Shutdown: func() {
			// This is called by risefront.Restart() to shut down the old program.
			if programCancel != nil {
				programCancel(process.ErrReplaced)
			}
		},
		Name:      "nginx-ui",
		Network:   network,
		Addresses: []string{address},
		LogHandler: func(loglevel risefront.LogLevel, kind string, args ...any) {
			logger := logger.GetLogger()
			args = append([]any{kind}, args...)
			switch loglevel {
			case risefront.DebugLevel:
				logger.Debug(args...)
			case risefront.InfoLevel:
				logger.Info(args...)
			case risefront.WarnLevel:
				logger.Warn(args...)
			case risefront.ErrorLevel:
				logger.Error(args...)
			case risefront.FatalLevel:
				logger.Fatal(args...)
			case risefront.PanicLevel:
				logger.Panic(args...)
			default:
				logger.Error(args...)
			}
		},
	})
	if err != nil && kernel.IsUnknownServerListenError(err) {
		logger.Error(err)
		os.Exit(1)
	}
}
