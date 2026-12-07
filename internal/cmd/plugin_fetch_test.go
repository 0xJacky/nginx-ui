package cmd

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/plugin"
	"github.com/0xJacky/Nginx-UI/internal/plugin/protocol"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/urfave/cli/v3"
)

func TestSplitPlatforms(t *testing.T) {
	// No flag means the platform of this node.
	assert.Equal(t, []string{""}, splitPlatforms(""))
	assert.Equal(t, []string{""}, splitPlatforms(" , "))

	assert.Equal(t, []string{"linux-amd64"}, splitPlatforms("linux-amd64"))
	assert.Equal(t, []string{"linux-amd64", "darwin-arm64"}, splitPlatforms(" Linux-AMD64,darwin-arm64,linux-amd64 "))

	// "all" wins over any explicit list.
	assert.Equal(t, []string{"all"}, splitPlatforms("linux-amd64,all"))
}

// pluginFetchChildEnv carries the catalog URL to the child process that runs
// the real command, which boots the settings and the database of its own.
const pluginFetchChildEnv = "NGINX_UI_TEST_PLUGIN_FETCH_CATALOG"

// The Docker image build runs "nginx-ui plugin fetch" with an empty app.ini,
// where nobody answered the marketplace disclosure and no boot classified
// the installation. The operator runs the command, so it downloads anyway,
// also with the marketplace turned off.
func TestPluginFetchDownloadsWithoutAMarketplaceAnswer(t *testing.T) {
	if catalog := os.Getenv(pluginFetchChildEnv); catalog != "" {
		restore := plugin.SetOfficialSourceForTesting(catalog)
		root := &cli.Command{
			Name:     "nginx-ui",
			Flags:    []cli.Flag{&cli.StringFlag{Name: "config"}},
			Commands: []*cli.Command{PluginCommand},
			// Keep the exit status as the error, to exit below.
			ExitErrHandler: func(context.Context, *cli.Command, error) {},
		}
		err := root.Run(context.Background(), append([]string{"nginx-ui"}, strings.Split(os.Getenv(pluginFetchChildEnv+"_ARGS"), "\n")...))
		restore()
		if err != nil {
			fmt.Fprintln(os.Stderr, "plugin fetch failed:", err)
			os.Exit(1)
		}
		os.Exit(0)
	}

	body := []byte("the package the catalog lists")
	digest := sha256.Sum256(body)
	var requests atomic.Int64
	mux := http.NewServeMux()
	var server *httptest.Server
	mux.HandleFunc("/index.json", func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		_ = json.NewEncoder(w).Encode(plugin.CatalogDocument{
			SchemaVersion: plugin.CatalogSchemaVersion,
			Plugins: []plugin.CatalogEntry{{
				ID:    plugin.OfficialDNS01PluginID,
				Name:  map[string]string{"en": "DNS-01"},
				Trust: plugin.TrustOfficial,
				Releases: []plugin.CatalogRelease{{
					Version:     "1.0.0",
					APIVersion:  protocol.APIVersion,
					Platforms:   []string{"any"},
					DownloadURL: server.URL + "/dns01.tar.gz",
					SHA256:      hex.EncodeToString(digest[:]),
				}},
			}},
		})
	})
	mux.HandleFunc("/dns01.tar.gz", func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		_, _ = w.Write(body)
	})
	server = httptest.NewServer(mux)
	t.Cleanup(server.Close)

	for name, config := range map[string]string{
		"empty app.ini of the image build": "",
		"marketplace off":                  "[plugin]\nMarketplaceEnabled = false\nMarketplaceConsent = declined\n",
		"not answered":                     "[plugin]\nMarketplaceConsent = pending\n",
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			confPath := filepath.Join(dir, "app.ini")
			require.NoError(t, os.WriteFile(confPath, []byte(config), 0o600))
			out := filepath.Join(dir, "out")
			before := requests.Load()

			cmd := exec.Command(os.Args[0], "-test.run", "^TestPluginFetchDownloadsWithoutAMarketplaceAnswer$")
			cmd.Env = append(os.Environ(),
				pluginFetchChildEnv+"="+server.URL+"/index.json",
				pluginFetchChildEnv+"_ARGS="+strings.Join([]string{
					"--config", confPath, "plugin", "fetch", plugin.OfficialDNS01PluginID,
					"--platform", "linux-amd64", "--out", out,
				}, "\n"),
				// httptest only speaks plain http.
				"NGINX_UI_PLUGIN_ALLOW_INSECURE_DOWNLOAD_URL=true",
			)
			output, err := cmd.CombinedOutput()
			require.NoError(t, err, string(output))

			archives, err := filepath.Glob(filepath.Join(out, "*.tar.gz"))
			require.NoError(t, err)
			require.Len(t, archives, 1, string(output))
			got, err := os.ReadFile(archives[0])
			require.NoError(t, err)
			assert.Equal(t, body, got)
			assert.Equal(t, before+2, requests.Load(), "the catalog and the package were read")
		})
	}
}
