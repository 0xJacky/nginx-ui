package settings

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"slices"

	"code.pfad.fr/risefront"
	"github.com/0xJacky/Nginx-UI/internal/cert"
	"github.com/0xJacky/Nginx-UI/internal/cron"
	"github.com/0xJacky/Nginx-UI/internal/inspect"
	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/internal/middleware"
	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/internal/pkgsign"
	"github.com/0xJacky/Nginx-UI/internal/process"
	"github.com/0xJacky/Nginx-UI/internal/sitecheck"
	"github.com/0xJacky/Nginx-UI/internal/system"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/uozi-tech/cosy"
	"github.com/uozi-tech/cosy/logger"
	cSettings "github.com/uozi-tech/cosy/settings"
)

// settingsSection describes one group of settings that can be saved on its
// own. Every group is bound, validated and persisted independently, so a
// validation failure is reported against the group and field it belongs to
// instead of failing an unrelated part of the preference page.
type settingsSection[T any] struct {
	name string
	// target returns the live settings struct the payload is written into.
	target func() *T
	// restore swaps redacted placeholders echoed back by the client for the
	// stored values.
	restore func(payload *T)
	// validate runs checks that the binding tags cannot express.
	validate func(payload *T) error
	// trustChanged reports whether payload changes a setting that decides
	// which plugin code this node installs, which a service token may not
	// do, see authorizeInstallTrust.
	trustChanged func(payload, current *T) bool
	// onApply runs inside the settings update, right after the payload was
	// written into the live settings, to derive values the payload cannot
	// set itself.
	onApply func(previous, current *T)
	// afterSave applies the side effects of a change once it is persisted.
	afterSave func(previous, current T)
}

// sectionSave is a bound save of one section: the payload has been decoded and
// the steps below run in order around the settings write.
type sectionSave struct {
	validate  func() error
	apply     func() error
	afterSave func()
	mfaPolicy *settings.Auth
	// trustChanged is the section's trustChanged bound to the payload, nil
	// for a section without one.
	trustChanged func() bool
}

func (s settingsSection[T]) bind(payload *T) *sectionSave {
	var previous T
	target := s.target()

	save := &sectionSave{
		validate: func() error {
			if s.restore != nil {
				s.restore(payload)
			}
			if s.validate != nil {
				return s.validate(payload)
			}
			return nil
		},
		apply: func() error {
			previous = *target
			if err := cSettings.ProtectedFill(target, payload); err != nil {
				return err
			}
			if s.onApply != nil {
				s.onApply(&previous, target)
			}
			return nil
		},
		afterSave: func() {
			if s.afterSave != nil {
				s.afterSave(previous, *target)
			}
		},
	}
	if s.name == "auth" {
		save.mfaPolicy = any(payload).(*settings.Auth)
	}
	if s.trustChanged != nil {
		save.trustChanged = func() bool { return s.trustChanged(payload, target) }
	}
	return save
}

// prefillSettingsPayload returns a copy of a live settings section for a
// request to be bound into. ProtectedFill copies every unprotected field of the
// payload, so binding into a zero value would reset whatever the request body
// leaves out; starting from the stored values makes a partial body change only
// the fields it names.
//
// Slices and maps are copied, because JSON decoding writes into the backing
// array or map it finds and would otherwise edit the live settings before the
// request is validated. Sensitive strings start as the redacted placeholder a
// GET returns, so an omitted secret goes through the same restore rules as one
// the client echoes back instead of being silently kept for a changed endpoint.
func prefillSettingsPayload[T any](current *T) T {
	payload := *current
	value := reflect.ValueOf(&payload).Elem()
	cloneReferenceFields(value)

	valueType := value.Type()
	for i := 0; i < valueType.NumField(); i++ {
		field := value.Field(i)
		if valueType.Field(i).Tag.Get("sensitive") == "true" && field.Kind() == reflect.String && field.CanSet() {
			field.SetString(redactedSensitiveValue)
		}
	}
	return payload
}

// cloneReferenceFields replaces the slices and maps reachable through the
// exported fields of a struct with copies.
func cloneReferenceFields(value reflect.Value) {
	for i := 0; i < value.NumField(); i++ {
		field := value.Field(i)
		if !field.CanSet() {
			continue
		}
		switch field.Kind() {
		case reflect.Slice:
			if !field.IsNil() {
				cloned := reflect.MakeSlice(field.Type(), field.Len(), field.Len())
				reflect.Copy(cloned, field)
				field.Set(cloned)
			}
		case reflect.Map:
			if !field.IsNil() {
				cloned := reflect.MakeMapWithSize(field.Type(), field.Len())
				iter := field.MapRange()
				for iter.Next() {
					cloned.SetMapIndex(iter.Key(), iter.Value())
				}
				field.Set(cloned)
			}
		case reflect.Struct:
			cloneReferenceFields(field)
		}
	}
}

// handler serves POST /settings/<name>: it saves this section only and answers
// with the section as GET /settings would return it.
func (s settingsSection[T]) handler() gin.HandlerFunc {
	return func(c *gin.Context) {
		payload := prefillSettingsPayload(s.target())
		if !cosy.BindAndValid(c, &payload) {
			return
		}
		if s.name == "auth" && !authorizeMFAPolicy(c, any(&payload).(*settings.Auth)) {
			return
		}

		save := s.bind(&payload)
		if !persistSections(c, save) {
			return
		}

		c.JSON(http.StatusOK, buildSettingsSectionResponse(s.name))
		save.afterSave()
	}
}

func authorizeMFAPolicy(c *gin.Context, payload *settings.Auth) bool {
	if payload.MFARequired == settings.AuthSettings.MFARequired && payload.MFARequiredForSSO == settings.AuthSettings.MFARequiredForSSO {
		return true
	}
	return middleware.RequireMFAManagement(c)
}

// authorizeInstallTrust keeps a service token from changing what plugin
// packages this node accepts and where it fetches them: the keys and catalogs
// it trusts, developer mode, community packages, plain http downloads,
// uploads, automatic cluster sync and the GitHub proxy that catalogs and
// packages hosted on GitHub are fetched through. Together they decide which
// code a plugin install may run on the host, and a token can never take the
// two-factor step-up. A node principal passes, since the controller refuses
// to relay such a change for a service token, see the node proxy. It runs
// under the settings lock, so the comparison holds for the write.
func authorizeInstallTrust(c *gin.Context, save *sectionSave) bool {
	if save.trustChanged == nil || !internalmcp.IsServiceTokenRequest(c) || !save.trustChanged() {
		return true
	}
	c.AbortWithStatusJSON(http.StatusForbidden, ErrPluginTrustNeedsAdmin)
	return false
}

// pluginTrustChanged reports whether payload changes a plugin setting that
// widens or narrows what the node installs or pushes to its nodes.
func pluginTrustChanged(payload, current *settings.Plugin) bool {
	// A save never changes the marketplace switch, see keepMarketplaceAnswer,
	// but a token that asks for another value is still refused: turning the
	// marketplace off also stops the partner keyring refresh that brings
	// revocations of partner keys.
	return payload.DeveloperMode != current.DeveloperMode ||
		payload.MarketplaceEnabled != current.MarketplaceEnabled ||
		payload.AllowCommunityPlugins != current.AllowCommunityPlugins ||
		payload.AllowInsecureDownloadURL != current.AllowInsecureDownloadURL ||
		payload.AllowUploads != current.AllowUploads ||
		payload.GetDefaultSyncPolicy() != current.GetDefaultSyncPolicy() ||
		!slices.Equal(payload.TrustedPublicKeys, current.TrustedPublicKeys) ||
		!slices.Equal(payload.MarketplaceSources, current.MarketplaceSources)
}

// githubProxyChanged reports whether payload changes the GitHub proxy, which
// serves the catalogs and packages hosted on GitHub, author keys included.
func githubProxyChanged(payload, current *settings.HTTP) bool {
	return payload.GithubProxy != current.GithubProxy
}

// persistSections validates every section first and then writes them in a
// single settings update, so a combined save either stores all of them or
// none. Side effects are left to the caller, which runs them once the
// response is written.
func persistSections(c *gin.Context, saves ...*sectionSave) bool {
	for _, save := range saves {
		if err := save.validate(); err != nil {
			abortBadRequest(c, err)
			return false
		}
	}

	authorized := true
	var applyErr error
	err := settings.Update(func() {
		// Recheck against the current policy while holding the settings lock.
		for _, save := range saves {
			if save.mfaPolicy != nil && !authorizeMFAPolicy(c, save.mfaPolicy) {
				authorized = false
				return
			}
			if !authorizeInstallTrust(c, save) {
				authorized = false
				return
			}
		}
		for _, save := range saves {
			if applyErr = save.apply(); applyErr != nil {
				return
			}
		}
	})
	if !authorized {
		return false
	}
	if applyErr != nil {
		cosy.ErrHandler(c, applyErr)
		return false
	}
	if settings.IsUnstorableValue(err) {
		abortBadRequest(c, err)
		return false
	}
	if err != nil {
		cosy.ErrHandler(c, err)
		return false
	}

	return true
}

var appSection = settingsSection[cSettings.App]{
	name:   "app",
	target: func() *cSettings.App { return cSettings.AppSettings },
	restore: func(payload *cSettings.App) {
		// JwtSecret signs every issued session, so one settings write rotating
		// it would invalidate all sessions at once and leave the writer as the
		// only user able to log back in. It stays under the configuration
		// file's control, matching the protection it carried in the v1 struct
		// and keeps in the backup-restore policy.
		payload.JwtSecret = cSettings.AppSettings.JwtSecret
	},
}

var serverSection = settingsSection[cSettings.Server]{
	name:   "server",
	target: func() *cSettings.Server { return cSettings.ServerSettings },
	restore: func(payload *cSettings.Server) {
		// Whoever sets the trusted proxies chooses the address the IP
		// allowlist and the login bans see. As auth.trusted_proxies, they
		// stay under the configuration file's control.
		payload.TrustedProxies = cSettings.ServerSettings.TrustedProxies
	},
	validate: validateServerSettings,
	afterSave: func(previous, current cSettings.Server) {
		httpsChanged := previous.EnableHTTPS != current.EnableHTTPS
		if httpsChanged || previous.SSLCert != current.SSLCert || previous.SSLKey != current.SSLKey {
			go cert.ReloadServerTLSCertificate()
		}
		if httpsChanged {
			go risefront.Restart()
		}
	},
}

func validateServerSettings(payload *cSettings.Server) error {
	if payload.EnableHTTPS {
		if err := system.ValidateSSLCertificates(payload.SSLCert, payload.SSLKey); err != nil {
			return err
		}
	}

	if payload.EnableH2 && !payload.EnableHTTPS {
		return ErrHTTP2RequiresHTTPS
	}

	if payload.EnableH3 && !payload.EnableHTTPS {
		return ErrHTTP3RequiresHTTPS
	}

	// HTTP/3 needs a UDP listener, which a Unix socket cannot provide. The
	// startup validation would otherwise refuse to boot after the restart
	// this save triggers, taking the UI down until app.ini is edited by hand.
	// Check the active listener too: after a graceful restart the running
	// program may have loaded a TCP configuration while the parent process
	// still owns a Unix socket, and the next restart re-reads app.ini.
	activeNetwork, _ := process.ActiveListener()
	if payload.EnableH3 && (settings.ListenerSettings.UnixSocket != "" || activeNetwork == "unix") {
		return ErrHTTP3OnUnixSocket
	}

	return nil
}

var authSection = settingsSection[settings.Auth]{
	name:   "auth",
	target: func() *settings.Auth { return settings.AuthSettings },
}

var certSection = settingsSection[settings.Cert]{
	name:     "cert",
	target:   func() *settings.Cert { return settings.CertSettings },
	validate: validateCertSettings,
}

// validateCertSettings stores the HTTP challenge port in its canonical form.
// The port is written into generated Nginx configuration, so anything other
// than a TCP port is refused even when the binding did not run.
func validateCertSettings(payload *settings.Cert) error {
	port, ok := settings.NormalizeHTTPChallengePort(payload.HTTPChallengePort)
	if !ok {
		return ErrInvalidHTTPChallengePort
	}
	payload.HTTPChallengePort = port
	return nil
}

var httpSection = settingsSection[settings.HTTP]{
	name:         "http",
	target:       func() *settings.HTTP { return settings.HTTPSettings },
	trustChanged: githubProxyChanged,
}

var nodeSection = settingsSection[settings.Node]{
	name:   "node",
	target: func() *settings.Node { return settings.NodeSettings },
	restore: func(payload *settings.Node) {
		if payload.Secret == redactedSensitiveValue {
			payload.Secret = settings.NodeSettings.Secret
		}
	},
}

var openAISection = settingsSection[settings.OpenAI]{
	name:   "openai",
	target: func() *settings.OpenAI { return settings.OpenAISettings },
	restore: func(payload *settings.OpenAI) {
		if payload.Token != settings.RedactedSensitiveValue {
			return
		}
		// The saved token is only released to the saved endpoint through the
		// saved proxy. A request that repoints any of them leaves the redacted
		// placeholder in place so validate can demand a fresh token, or a
		// settings write could silently redirect the stored key to a server
		// of its own choosing.
		if payload.GetBaseURL() != settings.OpenAISettings.GetBaseURL() ||
			payload.Proxy != settings.OpenAISettings.Proxy ||
			payload.APIType != settings.OpenAISettings.APIType {
			return
		}
		payload.Token = settings.OpenAISettings.Token
	},
	validate: func(payload *settings.OpenAI) error {
		if payload.Token == settings.RedactedSensitiveValue {
			return ErrOpenAITokenRequired
		}
		return nil
	},
}

var logrotateSection = settingsSection[settings.Logrotate]{
	name:   "logrotate",
	target: func() *settings.Logrotate { return settings.LogrotateSettings },
	afterSave: func(previous, current settings.Logrotate) {
		if previous.Enabled != current.Enabled || previous.Interval != current.Interval {
			go cron.RestartLogrotate()
		}
	},
}

var nginxSection = settingsSection[settings.Nginx]{
	name:   "nginx",
	target: func() *settings.Nginx { return settings.NginxSettings },
	afterSave: func(settings.Nginx, settings.Nginx) {
		// Host SSH settings may have changed, so drop the cached SSH client
		// and let the next nginx command re-dial with the new config.
		nginx.ResetHostNginxState()
	},
}

var oidcSection = settingsSection[settings.OIDC]{
	name:   "oidc",
	target: func() *settings.OIDC { return settings.OIDCSettings },
}

var siteCheckSection = settingsSection[settings.SiteCheck]{
	name:   "site_check",
	target: func() *settings.SiteCheck { return settings.SiteCheckSettings },
	afterSave: func(previous, current settings.SiteCheck) {
		if previous == current {
			return
		}
		if service := sitecheck.GetService(); service != nil {
			service.SettingsChanged()
		}
	},
}

var upstreamCheckSection = settingsSection[settings.UpstreamCheck]{
	name:   "upstream_check",
	target: func() *settings.UpstreamCheck { return settings.UpstreamCheckSettings },
	afterSave: func(previous, current settings.UpstreamCheck) {
		if previous == current {
			return
		}
		go func() {
			if err := cron.RestartUpstreamAvailabilityJob(); err != nil {
				// The settings have already been saved. Surface restart failures in
				// server logs so the next scheduled reload can recover.
				logger.Errorf("Failed to restart upstream availability job: %v", err)
			}
		}()
	},
}

var inspectSection = settingsSection[settings.Inspect]{
	name:   "inspect",
	target: func() *settings.Inspect { return settings.InspectSettings },
	validate: func(payload *settings.Inspect) error {
		if payload.Enabled && inspect.ForwardingEnabled() {
			return errors.New("traffic inspection is forwarding to a controller on this node")
		}
		return nil
	},
	afterSave: func(previous, current settings.Inspect) {
		if reflect.DeepEqual(previous, current) {
			return
		}
		go func() {
			ctx := context.Background()
			// Sites stop sending before the receiver stops, and start
			// again only once it listens.
			if previous.Enabled && !current.Enabled {
				inspect.EnabledChanged(ctx, false)
			}
			inspect.Restart()
			if !previous.Enabled && current.Enabled {
				inspect.EnabledChanged(ctx, true)
			}
			// The captured headers and body are part of the log format
			// nginx writes, so a change of them reaches nginx only when
			// the format is written again.
			if !slices.Equal(previous.CaptureHeaders, current.CaptureHeaders) ||
				previous.CaptureRequestBody != current.CaptureRequestBody {
				if err := inspect.RefreshFormats(); err != nil {
					logger.Errorf("Failed to write the inspection log formats: %v", err)
				}
			}
		}()
	},
}

var pluginSection = settingsSection[settings.Plugin]{
	name:         "plugin",
	target:       func() *settings.Plugin { return settings.PluginSettings },
	validate:     validatePluginSettings,
	trustChanged: pluginTrustChanged,
	onApply:      keepMarketplaceAnswer,
}

// keepMarketplaceAnswer makes a settings save leave the marketplace switch
// as it is. The switch belongs to the answer to the marketplace disclosure,
// and that answer is only recorded through the consent endpoint, where the
// administrator has the description of the requests in front of them. A save
// carries whatever switch value its page loaded, so taking it would let a
// page loaded before the requests were declined allow them again. It runs
// inside the settings update, so previous is the value a consent call that
// ran just before it left behind, and the answer itself is a protected field
// the save never writes.
func keepMarketplaceAnswer(previous, current *settings.Plugin) {
	current.MarketplaceEnabled = previous.MarketplaceEnabled
}

// validatePluginSettings rejects a trusted publisher whose key does not parse
// or repeats another one, so a typo cannot reach the install checks.
func validatePluginSettings(payload *settings.Plugin) error {
	keys := payload.TrustedKeys()
	if len(keys) == 0 {
		return nil
	}
	if _, err := pkgsign.ParseTrustedKeys(keys); err != nil {
		return ErrInvalidTrustedPublisher
	}
	return nil
}

// sectionHandlers maps each writable section to its save handler. The keys
// match the section names in the GET /settings response.
func sectionHandlers() map[string]gin.HandlerFunc {
	return map[string]gin.HandlerFunc{
		appSection.name:           appSection.handler(),
		serverSection.name:        serverSection.handler(),
		authSection.name:          authSection.handler(),
		certSection.name:          certSection.handler(),
		httpSection.name:          httpSection.handler(),
		nodeSection.name:          nodeSection.handler(),
		openAISection.name:        openAISection.handler(),
		logrotateSection.name:     logrotateSection.handler(),
		nginxSection.name:         nginxSection.handler(),
		oidcSection.name:          oidcSection.handler(),
		siteCheckSection.name:     siteCheckSection.handler(),
		upstreamCheckSection.name: upstreamCheckSection.handler(),
		inspectSection.name:       inspectSection.handler(),
		pluginSection.name:        pluginSection.handler(),
	}
}

var sectionHandlerMap = sectionHandlers()

// SaveSettingsSection saves a single settings group, named by the :section
// path parameter.
func SaveSettingsSection(c *gin.Context) {
	name := c.Param("section")
	handler, ok := sectionHandlerMap[name]
	if !ok {
		c.AbortWithStatusJSON(http.StatusNotFound, cosy.WrapErrorWithParams(ErrUnknownSettingsSection, name))
		return
	}

	handler(c)
}
