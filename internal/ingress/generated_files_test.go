package ingress

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// setChallengeContent makes the renderer emit content in the HTTP-01 location
// of ACME ingresses, standing in for a renderer that writes something the
// directive rules refuse. No ingress spec is known to do that.
func setChallengeContent(t *testing.T, content string) {
	t.Helper()
	original := challengeLocation
	challengeLocation = func() (*nginx.NgxLocation, error) {
		return &nginx.NgxLocation{Path: "^~ " + acmeChallengePrefix, Content: content}, nil
	}
	t.Cleanup(func() { challengeLocation = original })
}

func newACMEIngress(name, host string) *model.Ingress {
	ing := newIngress(name, host)
	ing.Spec.TLS = model.IngressTLS{Mode: model.IngressTLSModeACME}
	return ing
}

// The output of every golden case passes the check, and lands on disk byte for
// byte as the golden files record it.
func TestApplyWritesGoldenCasesUnchanged(t *testing.T) {
	for _, tt := range renderCases() {
		t.Run(tt.name, func(t *testing.T) {
			env := setupEnv(t)
			setupRender(t, tt.http2)

			results, err := Apply(context.Background(), []*model.Ingress{tt.ing},
				ApplyOptions{Certs: map[string]CertState{tt.ing.Name: tt.cert}})
			require.NoError(t, err)
			require.Len(t, results, 1)
			assert.True(t, results[0].Changed)

			written := &Rendered{
				SiteName:    SiteName(tt.ing.Name),
				SiteContent: env.read(t, "sites-available", SiteName(tt.ing.Name)),
				Upstreams:   make(map[string]string),
			}
			for name := range results[0].Rendered.Upstreams {
				written.Upstreams[name] = env.read(t, "conf.d", "upstream-"+name+".conf")
			}
			golden, err := os.ReadFile(filepath.Join("testdata", "render", tt.name+".conf"))
			require.NoError(t, err)
			assert.Equal(t, string(golden), goldenText(written))
		})
	}
}

// A generated site the rules refuse is reported with the rule it breaks, and
// the files of the last working apply stay as they are.
func TestApplyRefusesGeneratedSiteThatBreaksTheRules(t *testing.T) {
	tests := map[string]struct{ content, want string }{
		"restricted directive": {"js_content main.handler;", "restricted nginx directive: js_content"},
		"write path":           {"access_log /etc/cron.d/ingress;", "access_log"},
		"control character":    {"proxy_set_header X-A \"a\x01b\";", "control characters"},
	}
	for name, tt := range tests {
		for _, dryRun := range []bool{false, true} {
			mode := "apply"
			if dryRun {
				mode = "dry run"
			}
			t.Run(name+"/"+mode, func(t *testing.T) {
				env := setupEnv(t)
				ing := newACMEIngress("kept", "kept.example.com")
				_, err := Apply(context.Background(), []*model.Ingress{ing}, ApplyOptions{})
				require.NoError(t, err)
				site := env.read(t, "sites-available", "ingress-kept")
				upstream := env.read(t, "conf.d", "upstream-ig-kept-app.conf")

				setChallengeContent(t, tt.content)
				ing.Spec.Backends[0].Servers[0].Down = true
				results, err := Apply(context.Background(), []*model.Ingress{ing}, ApplyOptions{DryRun: dryRun})
				requireCode(t, err, ErrApplyFailed)
				require.Len(t, results, 1)
				assert.Contains(t, results[0].Error, "ingress-kept")
				assert.Contains(t, results[0].Error, tt.want)
				assert.False(t, results[0].Changed)

				assert.Equal(t, site, env.read(t, "sites-available", "ingress-kept"))
				assert.Equal(t, upstream, env.read(t, "conf.d", "upstream-ig-kept-app.conf"))
				assert.True(t, env.exists("sites-enabled", "ingress-kept"))
				assert.Equal(t, 1, env.tests(), "a refused file must not reach the nginx test")
				assert.Equal(t, 1, env.reloads())
			})
		}
	}
}

// Spec validation accepts C1 control characters, which no configuration save
// does. Only the ingress holding one is refused, with an error that says why.
func TestApplyRefusesC1ControlCharacterOfSpec(t *testing.T) {
	env := setupEnv(t)
	header, path := newIngress("header", "header.example.com"), newIngress("path", "path.example.com")
	header.Spec.Policy.ExtraHeaders = []model.IngressHeaderSet{{Name: "X-A", Value: "a\u0085b"}}
	path.Spec.Routes[0].PathPrefix = "/a\u0085b"
	require.NoError(t, Validate(&header.Spec))
	require.NoError(t, Validate(&path.Spec))

	results, err := Apply(context.Background(),
		[]*model.Ingress{header, path, newIngress("ok", "ok.example.com")}, ApplyOptions{})
	requireCode(t, err, ErrApplyFailed)
	assert.Contains(t, results[0].Error, "ingress-header was refused: file content contains invalid control characters")
	assert.Contains(t, results[1].Error, "ingress-path was refused: file content contains invalid control characters")
	assert.Empty(t, results[2].Error)
	assert.True(t, env.exists("sites-enabled", "ingress-ok"))
}

// The content of the upstream files is checked like that of the site file,
// and only for files the apply would change.
func TestValidateGeneratedFilesChecksUpstreamContent(t *testing.T) {
	env := setupEnv(t)
	item := prepareApply(newIngress("up", "up.example.com"), CertState{})
	require.False(t, item.result.failed, item.result.Error)
	require.NoError(t, validateGeneratedFiles(item))

	restricted := "upstream ig-up-app {\n    server unix:/var/run/docker.sock;\n}\n"
	item.rendered.Upstreams["ig-up-app"] = restricted
	err := validateGeneratedFiles(item)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "upstream-ig-up-app.conf was refused")

	require.NoError(t, os.WriteFile(env.path("conf.d", "upstream-ig-up-app.conf"), []byte(restricted), 0o644))
	assert.NoError(t, validateGeneratedFiles(item), "a file that already holds the content is not written")
}

// The upstream files follow the write path rules as well. The modules
// directory stands in for a place no configuration may be written to.
func TestApplyRefusesGeneratedUpstreamThatBreaksTheRules(t *testing.T) {
	env := setupEnv(t)
	t.Cleanup(config.SetNginxPathLayoutForTesting(env.confDir, env.path("conf.d")))

	results, err := Apply(context.Background(), []*model.Ingress{newIngress("up", "up.example.com")}, ApplyOptions{})
	requireCode(t, err, ErrApplyFailed)
	assert.Contains(t, results[0].Error, "upstream-ig-up-app.conf")
	assert.False(t, env.exists("conf.d", "upstream-ig-up-app.conf"))
	assert.False(t, env.exists("sites-available", "ingress-up"))
	assert.False(t, env.exists("sites-enabled", "ingress-up"))
	assert.Zero(t, env.tests())
}

// The directories of a configuration tree that lacks them are still created.
func TestApplyCreatesMissingDirectories(t *testing.T) {
	env := setupEnv(t)
	for _, dir := range []string{"conf.d", "sites-available", "sites-enabled"} {
		require.NoError(t, os.Remove(env.path(dir)))
	}
	_, err := Apply(context.Background(), []*model.Ingress{newIngress("fresh", "fresh.example.com")}, ApplyOptions{})
	require.NoError(t, err)
	assert.True(t, env.exists("sites-enabled", "ingress-fresh"))
}

// One refused ingress neither blocks the others of its batch nor reaches the
// sync nodes, its status says why, and it recovers once the output is valid.
func TestWorkerAppliesOthersWhenOneIngressIsRefused(t *testing.T) {
	env := setupEnv(t)
	synced := make(chan string, 10)
	syncToNodes = func(_ context.Context, item *preparedItem) { synced <- item.ing.Name }

	refused := newACMEIngress("refused", "refused.example.com")
	names := []string{"after", "before", "refused"}
	for _, ing := range []*model.Ingress{newIngress("before", "before.example.com"), refused, newIngress("after", "after.example.com")} {
		require.NoError(t, model.UseDB().Create(ing).Error)
	}

	valid := challengeLocation
	setChallengeContent(t, "js_content main.handler;")
	processBatch(context.Background(), names, nil)

	for _, name := range []string{"after", "before"} {
		ing, err := Get(name)
		require.NoError(t, err)
		applied, _ := FindCondition(&ing.Status, model.IngressConditionConfigApplied)
		assert.True(t, applied.Status, name)
		assert.True(t, env.exists("sites-enabled", SiteName(name)), name)
	}
	ing, err := Get("refused")
	require.NoError(t, err)
	applied, ok := FindCondition(&ing.Status, model.IngressConditionConfigApplied)
	require.True(t, ok)
	assert.False(t, applied.Status)
	assert.Equal(t, applyReasonRenderFailed, applied.Reason)
	assert.Contains(t, applied.Message, "restricted nginx directive: js_content")
	assert.Equal(t, model.IngressPhaseError, ing.Status.Phase)
	assert.False(t, env.exists("sites-available", "ingress-refused"))
	assert.False(t, env.exists("conf.d", "upstream-ig-refused-app.conf"))
	assert.Equal(t, 1, env.tests())
	assert.Equal(t, 1, env.reloads())
	assert.ElementsMatch(t, []string{"after", "before"}, []string{<-synced, <-synced})
	assert.Empty(t, synced)

	challengeLocation = valid
	processBatch(context.Background(), []string{"refused"}, nil)
	ing, err = Get("refused")
	require.NoError(t, err)
	applied, _ = FindCondition(&ing.Status, model.IngressConditionConfigApplied)
	assert.True(t, applied.Status)
	assert.True(t, env.exists("sites-enabled", "ingress-refused"))
}
