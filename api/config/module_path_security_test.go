package config

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	internalconfig "github.com/0xJacky/Nginx-UI/internal/config"
	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/gin-gonic/gin"
)

// setupModulesLayout gives the API tests an nginx whose prefix is the config
// directory and whose modules live in <conf>/modules, and stages a module
// shaped file outside that directory.
func setupModulesLayout(t *testing.T, confDir string) (modulesDir, staged string) {
	t.Helper()
	modulesDir = filepath.Join(confDir, "modules")
	staged = filepath.Join(confDir, "staged", "0000000001")
	for _, path := range []string{filepath.Join(modulesDir, "ngx_stream_module.so"), staged} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("\x7fELF synthetic"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(internalconfig.SetNginxPathLayoutForTesting(confDir, modulesDir))
	return modulesDir, staged
}

// An api:write service token can never pass the step-up, so a load_module
// outside the modules directory, or a path that stages files inside it, is
// refused with the plain restricted-directive error, whatever it asks for.
func TestServiceTokenCannotLoadModuleOutsideModulesDir(t *testing.T) {
	confDir, _ := setupConfigSecurityTest(t)
	modulesDir, staged := setupModulesLayout(t, confDir)
	router := newServiceTokenConfigRouter()
	scope, code := mustCosyErrorMeta(t, internalconfig.ErrConfigDirectiveNotAllowed)

	cases := map[string]struct{ content, param string }{
		"reported path":   {"load_module /etc/nginx/staged/0000000001;\nevents {}\n", "load_module"},
		"staged absolute": {"load_module " + staged + ";\nevents {}\n", "load_module"},
		"staged relative": {"load_module staged/0000000001;\nevents {}\n", "load_module"},
		"dotdot escape":   {"load_module modules/../staged/0000000001;\nevents {}\n", "load_module"},
		"temp path":       {"http { client_body_temp_path " + modulesDir + "/tmp; }\n", "client_body_temp_path"},
		"access log":      {"http { access_log modules/x.so; }\n", "access_log"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			recorder := performJSONRequest(t, router, http.MethodPost, "/configs", gin.H{
				"name":                        "app.conf",
				"content":                     tc.content,
				"allow_restricted_directives": true,
			}, nil)
			assertCosyErrorResponse(t, recorder, http.StatusInternalServerError, scope, code, tc.param)
			assertConfigAbsent(t, filepath.Join(confDir, "app.conf"))
		})
	}

	// The same line in a file the saved configuration includes.
	if err := os.WriteFile(filepath.Join(confDir, "evil.conf"), []byte("load_module "+staged+";\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	includedScope, includedCode := mustCosyErrorMeta(t, internalconfig.ErrIncludedDirectiveNotAllowed)
	recorder := performJSONRequest(t, router, http.MethodPost, "/configs", gin.H{
		"name":    "app.conf",
		"content": "include evil.conf;\nevents {}\n",
	}, nil)
	assertCosyErrorResponse(t, recorder, http.StatusInternalServerError, includedScope, includedCode,
		filepath.Join(confDir, "evil.conf"), "load_module")
	assertConfigAbsent(t, filepath.Join(confDir, "app.conf"))
}

func TestClusterSyncCannotLoadModuleOutsideModulesDir(t *testing.T) {
	confDir, _ := setupConfigSecurityTest(t)
	_, staged := setupModulesLayout(t, confDir)
	router := newNodeConfigRouter()

	recorder := performJSONRequest(t, router, http.MethodPost, "/config_sync_batch", gin.H{
		"overwrite": true,
		"files": []gin.H{
			{"name": "app.conf", "base_dir": "", "content": "load_module " + staged + ";\nevents {}\n"},
		},
		"allow_restricted_directives": true,
	}, nil)

	if recorder.Code == http.StatusOK && !strings.Contains(recorder.Body.String(), "restricted") {
		t.Fatalf("expected the file to be reported as a failure, got %s", recorder.Body.String())
	}
	assertConfigAbsent(t, filepath.Join(confDir, "app.conf"))
}

// An interactive administrator is offered the step-up for it, and after
// passing it may load a module from anywhere.
func TestAdministratorStepUpLoadsModuleOutsideModulesDir(t *testing.T) {
	confDir, auth := setupConfigSecurityTest(t)
	_, staged := setupModulesLayout(t, confDir)
	router := newConfigMutationRouter()
	content := "load_module " + staged + ";\nevents {}\n"

	scope, code := mustCosyErrorMeta(t, internalconfig.ErrConfigRestrictedDirectiveNeedsTwoFactor)
	recorder := performJSONRequest(t, router, http.MethodPost, "/configs", gin.H{
		"name": "app.conf", "content": content,
	}, map[string]string{"Authorization": auth.plainToken})
	assertCosyErrorResponse(t, recorder, http.StatusInternalServerError, scope, code,
		"load_module", filepath.Join(confDir, "app.conf"))

	recorder = performJSONRequest(t, router, http.MethodPost, "/configs", gin.H{
		"name": "app.conf", "content": content, "allow_restricted_directives": true,
	}, otpSecureSessionHeaders(auth))
	if recorder.Code != http.StatusOK {
		t.Fatalf("expected 200 after the step-up, got %d: %s", recorder.Code, recorder.Body.String())
	}
}

// Installed modules and ordinary paths keep working for a service token.
func TestServiceTokenKeepsLoadingInstalledModules(t *testing.T) {
	confDir, _ := setupConfigSecurityTest(t)
	setupModulesLayout(t, confDir)
	// A successful save records its author, the account that created the
	// token, as the authentication middleware sets it.
	router := newPrincipalConfigRouter(func(c *gin.Context) {
		c.Set(internalmcp.ServiceTokenPrincipalKey, &internalmcp.ServiceTokenPrincipal{
			PublicID:  "token-1",
			Name:      "ci",
			Scopes:    []string{model.APITokenScopeWrite},
			CreatorID: 2,
		})
		c.Set("user", &model.User{Model: model.Model{ID: 2}, Name: "plain", Status: true})
		c.Next()
	})

	content := "load_module modules/ngx_stream_module.so;\nevents {}\nhttp {\n    access_log /var/log/nginx/access.log;\n    client_body_temp_path /var/cache/nginx/client_temp;\n}\n"
	recorder := performJSONRequest(t, router, http.MethodPost, "/configs", gin.H{
		"name": "app.conf", "content": content,
	}, nil)
	if recorder.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", recorder.Code, recorder.Body.String())
	}
	written, err := os.ReadFile(filepath.Join(confDir, "app.conf"))
	if err != nil || string(written) != content {
		t.Fatalf("expected the configuration to be written, got %q (%v)", written, err)
	}
}

// nginx-ui's own config writers refuse the modules directory for every
// caller, the step-up included.
func TestConfigWritesIntoModulesDirAreRefused(t *testing.T) {
	confDir, auth := setupConfigSecurityTest(t)
	modulesDir, _ := setupModulesLayout(t, confDir)
	scope, code := mustCosyErrorMeta(t, internalconfig.ErrPathInNginxModulesDir)

	if err := os.WriteFile(filepath.Join(confDir, "app.conf"), []byte("events {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(confDir, "snippets"), 0o755); err != nil {
		t.Fatal(err)
	}

	routers := map[string]struct {
		router  http.Handler
		headers map[string]string
	}{
		"service token": {newServiceTokenConfigRouter(), nil},
		"administrator": {newConfigMutationRouter(), otpSecureSessionHeaders(auth)},
	}
	for name, caller := range routers {
		t.Run(name, func(t *testing.T) {
			requests := map[string]struct {
				path string
				body gin.H
				want string
			}{
				"add": {"/configs", gin.H{
					"base_dir": "modules", "name": "x.conf", "content": "events {}\n", "allow_restricted_directives": true,
				}, filepath.Join(modulesDir, "x.conf")},
				"rename file": {"/config_rename", gin.H{
					"base_path": "", "orig_name": "app.conf", "new_name": "modules/app.conf",
				}, filepath.Join(modulesDir, "app.conf")},
				"rename directory": {"/config_rename", gin.H{
					"base_path": "", "orig_name": "snippets", "new_name": "modules/snippets",
				}, filepath.Join(modulesDir, "snippets")},
				"mkdir": {"/config_mkdir", gin.H{
					"base_path": "modules", "folder_name": "sub",
				}, filepath.Join(modulesDir, "sub")},
			}
			for requestName, request := range requests {
				recorder := performJSONRequest(t, caller.router, http.MethodPost, request.path, request.body, caller.headers)
				if recorder.Code == http.StatusOK {
					t.Fatalf("%s: expected a refusal, got 200", requestName)
				}
				assertCosyErrorResponse(t, recorder, http.StatusInternalServerError, scope, code, request.want)
				if _, err := os.Lstat(request.want); !os.IsNotExist(err) {
					t.Fatalf("%s: %s was created: %v", requestName, request.want, err)
				}
			}
		})
	}
}
