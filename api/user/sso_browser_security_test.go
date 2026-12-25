package user

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"testing"
	"time"

	internaluser "github.com/0xJacky/Nginx-UI/internal/user"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The tests in this file go through whole logins with a loopback provider and
// browsers that keep their cookies. They only use what such a browser sees.

// ssoTestProvider keeps for every code what the authorization request asked for.
type ssoTestProvider struct {
	*httptest.Server
	key *rsa.PrivateKey
	// announcesPKCE and checksPKCE differ at providers that take any verifier.
	announcesPKCE, checksPKCE, dropsNonce bool
	// claims are added to every token.
	claims   jwt.MapClaims
	requests map[string]url.Values
	// onExchange runs while Nginx UI waits for the token of a login.
	onExchange func()
}

func newSSOTestProvider(t *testing.T, key *rsa.PrivateKey, claims jwt.MapClaims) *ssoTestProvider {
	t.Helper()
	p := &ssoTestProvider{key: key, claims: claims, requests: map[string]url.Values{}}
	mux := http.NewServeMux()
	p.Server = httptest.NewServer(mux)
	t.Cleanup(p.Close)

	writeJSON := func(w http.ResponseWriter, value any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(value)
	}
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		metadata := map[string]any{
			"issuer": p.URL, "authorization_endpoint": p.URL + "/authorize", "token_endpoint": p.URL + "/token",
			"jwks_uri": p.URL + "/jwks", "id_token_signing_alg_values_supported": []string{"RS256"},
		}
		if p.announcesPKCE {
			metadata["code_challenge_methods_supported"] = []string{"plain", "S256"}
		}
		writeJSON(w, metadata)
	})
	mux.HandleFunc("/jwks", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, map[string]any{"keys": []map[string]any{{
			"kty": "RSA", "alg": "RS256", "use": "sig", "kid": oidcTestKeyID,
			"n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
			"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes()),
		}}})
	})
	token := func(w http.ResponseWriter, r *http.Request) {
		if p.onExchange != nil {
			p.onExchange()
		}
		request, known := p.requests[r.PostFormValue("code")]
		verifier := sha256.Sum256([]byte(r.PostFormValue("code_verifier")))
		challenge := request.Get("code_challenge")
		if !known || p.checksPKCE && challenge != "" && challenge != base64.RawURLEncoding.EncodeToString(verifier[:]) {
			w.WriteHeader(http.StatusBadRequest)
			writeJSON(w, map[string]any{"error": "invalid_grant"})
			return
		}
		claims := jwt.MapClaims{}
		for name, value := range p.claims {
			claims[name] = value
		}
		delete(claims, "nonce")
		if nonce := request.Get("nonce"); nonce != "" && !p.dropsNonce {
			claims["nonce"] = nonce
		}
		signed := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
		signed.Header["kid"] = oidcTestKeyID
		text, err := signed.SignedString(p.key)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, map[string]any{"access_token": text, "id_token": text, "token_type": "Bearer", "expires_in": 300})
	}
	mux.HandleFunc("/token", token)
	mux.HandleFunc("/api/login/oauth/access_token", token)
	return p
}

// signIn is what the provider does once the person at a browser signed in: it
// issues a code for the authorization request and returns it with the state.
func (p *ssoTestProvider) signIn(t *testing.T, authorizationURI string) (code, state string) {
	t.Helper()
	parsed, err := url.Parse(authorizationURI)
	require.NoError(t, err)
	code = "code-" + rand.Text()
	p.requests[code] = parsed.Query()
	return code, parsed.Query().Get("state")
}

// ssoTestBrowser is a browser at the login page.
type ssoTestBrowser struct {
	*http.Client
	base, kind string
}

func newSSOTestBrowser(t *testing.T, ui *httptest.Server, kind string) *ssoTestBrowser {
	t.Helper()
	jar, err := cookiejar.New(nil)
	require.NoError(t, err)
	return &ssoTestBrowser{base: ui.URL + "/api/" + kind, kind: kind, Client: &http.Client{
		Jar:           jar,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// startLogin returns the address the login button opens.
func (b *ssoTestBrowser) startLogin(t *testing.T) string {
	t.Helper()
	response, err := b.Get(b.base + "_uri")
	require.NoError(t, err)
	defer response.Body.Close()
	var body struct {
		URI string `json:"uri"`
	}
	require.NoError(t, json.NewDecoder(response.Body).Decode(&body))
	require.NotEmpty(t, body.URI)
	return body.URI
}

func (b *ssoTestBrowser) setCookie(t *testing.T, value string) {
	t.Helper()
	base, err := url.Parse(b.base)
	require.NoError(t, err)
	b.Jar.SetCookies(base, []*http.Cookie{{Name: b.kind + "_state", Value: value, Path: "/"}})
}

// finishLogin hands code and state to Nginx UI, as the login page does with a
// POST and as a provider that redirects to the API does with a GET.
func (b *ssoTestBrowser) finishLogin(t *testing.T, method, code, state string) (status int, token, answer string) {
	t.Helper()
	var response *http.Response
	var err error
	if method == http.MethodGet {
		response, err = b.Get(b.base + "_callback?" + url.Values{"code": {code}, "state": {state}}.Encode())
	} else {
		payload, marshalErr := json.Marshal(map[string]string{"code": code, "state": state})
		require.NoError(t, marshalErr)
		response, err = b.Post(b.base+"_callback", "application/json", bytes.NewReader(payload))
	}
	require.NoError(t, err)
	defer response.Body.Close()
	if method == http.MethodGet {
		location := response.Header.Get("Location")
		_, fragmentQuery, _ := strings.Cut(location, "#/login?")
		values, err := url.ParseQuery(fragmentQuery)
		require.NoError(t, err)
		return response.StatusCode, values.Get("oidc_token"), location
	}
	var body bytes.Buffer
	_, err = body.ReadFrom(response.Body)
	require.NoError(t, err)
	var fields map[string]any
	require.NoError(t, json.Unmarshal(body.Bytes(), &fields), body.String())
	token, _ = fields["token"].(string)
	return response.StatusCode, token, body.String()
}

func newSSOTestUI(t *testing.T) *httptest.Server {
	t.Helper()
	router := gin.New()
	InitAuthRouter(router.Group("/api"))
	ui := httptest.NewServer(router)
	t.Cleanup(ui.Close)
	return ui
}

func setupOIDCBrowserTest(t *testing.T) (*ssoTestProvider, *httptest.Server) {
	t.Helper()
	setupOIDCSecurityTest(t, "preferred_username", nil, &model.User{Name: "alice", Status: true})
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	provider := newSSOTestProvider(t, key, nil)
	provider.claims = jwt.MapClaims{
		"iss": provider.URL, "aud": oidcTestClientID, "sub": oidcTestSubject, "preferred_username": "alice",
		"exp": time.Now().Add(5 * time.Minute).Unix(), "iat": time.Now().Unix(),
	}
	settings.OIDCSettings.Endpoint = provider.URL
	return provider, newSSOTestUI(t)
}

func setupCasdoorBrowserTest(t *testing.T, claims jwt.MapClaims) (*ssoTestProvider, *httptest.Server) {
	t.Helper()
	setupCasdoorSecurityTest(t, claims, &model.User{Name: "alice", Status: true})
	key, certificate := casdoorTestKeyPair(t)
	provider := newSSOTestProvider(t, key, claims)
	provider.checksPKCE = true
	settings.CasdoorSettings.Endpoint = provider.URL
	settings.CasdoorSettings.CertificatePath = certificate
	return provider, newSSOTestUI(t)
}

func aliceCasdoorClaims() jwt.MapClaims {
	return casdoorJWTClaims(casdoorOrgUser("alice", "Alice"), casdoorTestClientID, "access-token")
}

func requireSSOSession(t *testing.T, token, answer string) {
	t.Helper()
	require.NotEmpty(t, token, answer)
	u, ok := internaluser.GetTokenUser(token)
	require.True(t, ok)
	assert.Equal(t, "alice", u.Name)
}

var oidcProviderKinds = map[string]func(*ssoTestProvider){
	"with PKCE":                          func(p *ssoTestProvider) { p.announcesPKCE, p.checksPKCE = true, true },
	"without PKCE":                       func(*ssoTestProvider) {},
	"that announces PKCE but ignores it": func(p *ssoTestProvider) { p.announcesPKCE = true },
}

// requireCodeBoundToBrowser lets a second browser try everything it can do with
// the code and state of the first one, both of which a log may show.
func requireCodeBoundToBrowser(t *testing.T, provider *ssoTestProvider, ui *httptest.Server, kind, method string) {
	t.Helper()
	first, second := newSSOTestBrowser(t, ui, kind), newSSOTestBrowser(t, ui, kind)
	code, state := provider.signIn(t, first.startLogin(t))

	_, token, answer := second.finishLogin(t, method, code, state)
	assert.Empty(t, token, "without a cookie: %s", answer)

	// A state and cookie of its own.
	ownURI, err := url.Parse(second.startLogin(t))
	require.NoError(t, err)
	ownState := ownURI.Query().Get("state")
	_, token, answer = second.finishLogin(t, method, code, ownState)
	assert.Empty(t, token, "with its own state: %s", answer)

	second.setCookie(t, state)
	_, token, answer = second.finishLogin(t, method, code, state)
	assert.Empty(t, token, "with the state as the cookie: %s", answer)

	var sessions int64
	require.NoError(t, model.UseDB().Model(&model.AuthToken{}).Count(&sessions).Error)
	assert.Zero(t, sessions)

	// The browser that started the login gets in.
	_, token, answer = first.finishLogin(t, method, code, state)
	requireSSOSession(t, token, answer)
}

func TestOIDCCodeOnlyWorksInTheBrowserThatStartedTheLogin(t *testing.T) {
	for name, configure := range oidcProviderKinds {
		for _, method := range []string{http.MethodPost, http.MethodGet} {
			t.Run("provider "+name+" "+method, func(t *testing.T) {
				provider, ui := setupOIDCBrowserTest(t)
				configure(provider)
				requireCodeBoundToBrowser(t, provider, ui, "oidc", method)
			})
		}
	}
}

func TestCasdoorCodeOnlyWorksInTheBrowserThatStartedTheLogin(t *testing.T) {
	alice := casdoorOrgUser("alice", "Alice")
	for format, claims := range map[string]jwt.MapClaims{
		"JWT":          aliceCasdoorClaims(),
		"JWT-Empty":    casdoorJWTEmptyClaims(alice, casdoorTestClientID, "access-token"),
		"JWT-Standard": casdoorJWTStandardClaims(alice, casdoorTestClientID, "access-token"),
		"JWT-Custom":   casdoorJWTCustomClaims(alice, casdoorTestClientID, "access-token", "Owner", "Name"),
	} {
		t.Run(format, func(t *testing.T) {
			provider, ui := setupCasdoorBrowserTest(t, claims)
			requireCodeBoundToBrowser(t, provider, ui, "casdoor", http.MethodPost)
		})
	}
}

// A code can also come from an authorization request that somebody put together
// without the values that bind it. No kind of provider makes up for that.
func TestSSORefusesCodeOfUnboundAuthorizationRequest(t *testing.T) {
	strip := func(t *testing.T, authorizationURI string) string {
		parsed, err := url.Parse(authorizationURI)
		require.NoError(t, err)
		query := parsed.Query()
		for _, name := range []string{"nonce", "code_challenge", "code_challenge_method"} {
			query.Del(name)
		}
		parsed.RawQuery = query.Encode()
		return parsed.String()
	}
	attempt := func(t *testing.T, provider *ssoTestProvider, ui *httptest.Server, kind string) {
		browser := newSSOTestBrowser(t, ui, kind)
		code, state := provider.signIn(t, strip(t, browser.startLogin(t)))
		status, token, answer := browser.finishLogin(t, http.MethodPost, code, state)
		assert.Equal(t, http.StatusForbidden, status, answer)
		assert.Empty(t, token)
		assert.Contains(t, answer, "returned no nonce")
	}
	for name, configure := range oidcProviderKinds {
		t.Run("OIDC provider "+name, func(t *testing.T) {
			provider, ui := setupOIDCBrowserTest(t)
			configure(provider)
			attempt(t, provider, ui, "oidc")
		})
	}
	t.Run("Casdoor", func(t *testing.T) {
		provider, ui := setupCasdoorBrowserTest(t, aliceCasdoorClaims())
		attempt(t, provider, ui, "casdoor")
	})
}

// A provider that breaks the standard and never returns the nonce is refused
// with a reason, as its codes cannot be told apart.
func TestOIDCNamesMissingNonce(t *testing.T) {
	provider, ui := setupOIDCBrowserTest(t)
	provider.dropsNonce = true
	browser := newSSOTestBrowser(t, ui, "oidc")
	code, state := provider.signIn(t, browser.startLogin(t))

	status, token, answer := browser.finishLogin(t, http.MethodGet, code, state)
	assert.Equal(t, http.StatusFound, status)
	assert.Empty(t, token)
	assert.Contains(t, answer, "sso_error=")
	assert.Contains(t, answer, "nonce")
}

// Providers that do not announce S256 may refuse parameters they do not know.
func TestOIDCSendsChallengeOnlyWhenAnnounced(t *testing.T) {
	for name, configure := range oidcProviderKinds {
		t.Run(name, func(t *testing.T) {
			provider, ui := setupOIDCBrowserTest(t)
			configure(provider)
			parsed, err := url.Parse(newSSOTestBrowser(t, ui, "oidc").startLogin(t))
			require.NoError(t, err)
			query := parsed.Query()
			assert.NotEmpty(t, query.Get("nonce"))
			if provider.announcesPKCE {
				assert.Equal(t, "S256", query.Get("code_challenge_method"))
				assert.Len(t, query.Get("code_challenge"), 43)
			} else {
				assert.NotContains(t, query, "code_challenge")
				assert.NotContains(t, query, "code_challenge_method")
			}
		})
	}
}

// What the browser alone may know must not show up in the address of the
// provider, nor be readable by scripts.
func TestSSOKeepsTheSecretInTheCookie(t *testing.T) {
	check := func(t *testing.T, ui *httptest.Server, kind string) {
		response, err := http.Get(ui.URL + "/api/" + kind + "_uri")
		require.NoError(t, err)
		defer response.Body.Close()
		var body bytes.Buffer
		_, err = body.ReadFrom(response.Body)
		require.NoError(t, err)
		cookies := response.Cookies()
		require.Len(t, cookies, 1)
		assert.True(t, cookies[0].HttpOnly)
		assert.GreaterOrEqual(t, len(cookies[0].Value), 26)
		assert.NotContains(t, body.String(), cookies[0].Value)
	}
	t.Run("OIDC", func(t *testing.T) {
		provider, ui := setupOIDCBrowserTest(t)
		provider.announcesPKCE = true
		check(t, ui, "oidc")
	})
	t.Run("Casdoor", func(t *testing.T) {
		_, ui := setupCasdoorBrowserTest(t, aliceCasdoorClaims())
		check(t, ui, "casdoor")
	})
}

// During an upgrade a browser can come back with the cookie of the version
// before, which held the state itself. That login fails, the next one works.
func TestSSOLoginStartedBeforeUpgradeCanBeRetried(t *testing.T) {
	retry := func(t *testing.T, provider *ssoTestProvider, ui *httptest.Server, kind string) {
		browser := newSSOTestBrowser(t, ui, kind)
		oldState := "nginx-ui-" + kind + "_0123456789abcdef0123456789abcdef"
		browser.setCookie(t, oldState)
		code, state := provider.signIn(t, provider.URL+"/authorize?state="+oldState)
		status, token, answer := browser.finishLogin(t, http.MethodPost, code, state)
		assert.Equal(t, http.StatusForbidden, status)
		assert.Empty(t, token)
		assert.Contains(t, answer, "State mismatch")

		code, state = provider.signIn(t, browser.startLogin(t))
		_, token, answer = browser.finishLogin(t, http.MethodPost, code, state)
		requireSSOSession(t, token, answer)
	}
	t.Run("OIDC", func(t *testing.T) {
		provider, ui := setupOIDCBrowserTest(t)
		retry(t, provider, ui, "oidc")
	})
	t.Run("Casdoor", func(t *testing.T) {
		provider, ui := setupCasdoorBrowserTest(t, aliceCasdoorClaims())
		retry(t, provider, ui, "casdoor")
	})
}

// The answer to a login clears the cookie, even one that the browser got while
// Nginx UI was working on that login. The login page (Login.vue) therefore starts
// the next login only after the answer.
func TestSSOLoginCanBeRetriedOnceTheRefusalArrived(t *testing.T) {
	retry := func(t *testing.T, provider *ssoTestProvider, ui *httptest.Server, kind, usernameClaim string) {
		browser := newSSOTestBrowser(t, ui, kind)
		code, state := provider.signIn(t, browser.startLogin(t))
		provider.claims[usernameClaim] = "nobody"
		var early string
		provider.onExchange = func() { early = browser.startLogin(t) }
		status, token, answer := browser.finishLogin(t, http.MethodPost, code, state)
		assert.Equal(t, http.StatusForbidden, status)
		assert.Empty(t, token)
		assert.Contains(t, answer, "User not exist")

		provider.claims[usernameClaim] = "alice"
		provider.onExchange = nil
		code, state = provider.signIn(t, early)
		_, token, answer = browser.finishLogin(t, http.MethodPost, code, state)
		assert.Empty(t, token)
		assert.Contains(t, answer, "State cookie not found")

		code, state = provider.signIn(t, browser.startLogin(t))
		_, token, answer = browser.finishLogin(t, http.MethodPost, code, state)
		requireSSOSession(t, token, answer)
	}
	t.Run("OIDC", func(t *testing.T) {
		provider, ui := setupOIDCBrowserTest(t)
		retry(t, provider, ui, "oidc", "preferred_username")
	})
	t.Run("Casdoor", func(t *testing.T) {
		provider, ui := setupCasdoorBrowserTest(t, aliceCasdoorClaims())
		retry(t, provider, ui, "casdoor", "name")
	})
}

// Behind a sub-path the cookie still reaches the API, and a GET callback leads
// back to the UI below that path.
func TestSSOLoginOnSubPath(t *testing.T) {
	provider, ui := setupOIDCBrowserTest(t)
	provider.announcesPKCE, provider.checksPKCE = true, true
	target, err := url.Parse(ui.URL)
	require.NoError(t, err)
	proxy := httptest.NewServer(http.StripPrefix("/nginx-ui", httputil.NewSingleHostReverseProxy(target)))
	t.Cleanup(proxy.Close)
	settings.OIDCSettings.RedirectUri = proxy.URL + "/nginx-ui/api/oidc_callback"

	for _, method := range []string{http.MethodPost, http.MethodGet} {
		browser := newSSOTestBrowser(t, ui, "oidc")
		browser.base = proxy.URL + "/nginx-ui/api/oidc"
		code, state := provider.signIn(t, browser.startLogin(t))
		_, token, answer := browser.finishLogin(t, method, code, state)
		requireSSOSession(t, token, answer)
		if method == http.MethodGet {
			assert.True(t, strings.HasPrefix(answer, proxy.URL+"/nginx-ui#/login?"), answer)
		}
	}
}

// The second factor comes after the provider, in the browser that finished it.
func TestSSOLoginLeadsToSecondFactor(t *testing.T) {
	check := func(t *testing.T, provider *ssoTestProvider, ui *httptest.Server, kind string) {
		settings.AuthSettings.MFARequiredForSSO = true
		require.NoError(t, model.UseDB().Model(&model.User{}).Where("name = ?", "alice").
			Update("otp_secret", []byte("otp-enabled")).Error)
		browser := newSSOTestBrowser(t, ui, kind)
		code, state := provider.signIn(t, browser.startLogin(t))
		status, token, answer := browser.finishLogin(t, http.MethodPost, code, state)
		assert.Equal(t, http.StatusOK, status, answer)
		assert.Empty(t, token)
		assert.Contains(t, answer, `"mfa_stage":"verify"`)
		assert.Contains(t, answer, `"pre_auth_id":"`)
	}
	t.Run("OIDC", func(t *testing.T) {
		provider, ui := setupOIDCBrowserTest(t)
		check(t, provider, ui, "oidc")
	})
	t.Run("Casdoor", func(t *testing.T) {
		provider, ui := setupCasdoorBrowserTest(t, aliceCasdoorClaims())
		check(t, provider, ui, "casdoor")
	})
}
