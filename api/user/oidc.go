package user

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/0xJacky/Nginx-UI/internal/middleware"
	"github.com/0xJacky/Nginx-UI/internal/sso"
	"github.com/0xJacky/Nginx-UI/internal/transport"
	"github.com/0xJacky/Nginx-UI/internal/user"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/gin-gonic/gin"
	"github.com/uozi-tech/cosy"
	cSettings "github.com/uozi-tech/cosy/settings"
	"golang.org/x/oauth2"
	"gorm.io/gorm"
)

// OIDCLoginUser carries the auth-code callback payload. Neither field is
// length-capped: OAuth 2.0 sets no limit on the authorization code, and real
// IdPs (e.g. Microsoft Entra ID, ~1300 chars) exceed any fixed bound. Capping
// the code here made ShouldBind fail on long codes, which then fell back to the
// (empty) query params and surfaced as a misleading "Missing code or state".
// State and code are still verified against the oidc_state cookie below, so no
// length limit is needed for safety.
type OIDCLoginUser struct {
	Code  string `form:"code" json:"code" uri:"code"`
	State string `form:"state" json:"state" uri:"state"`
}

func newOIDCRequestContext(ctx context.Context) (context.Context, error) {
	if strings.TrimSpace(settings.HTTPSettings.HTTPProxy) == "" {
		return ctx, nil
	}

	httpTransport, err := transport.NewTransport(transport.WithProxy(settings.HTTPSettings.HTTPProxy))
	if err != nil {
		return nil, err
	}

	httpClient := &http.Client{Transport: httpTransport}

	return context.WithValue(ctx, oauth2.HTTPClient, httpClient), nil
}

func respondOIDCError(c *gin.Context, redirectUri string, status int, message string, extra gin.H) {
	if c.Request.Method == http.MethodGet {
		c.Redirect(http.StatusFound, buildOIDCFrontendLoginErrorRedirect(redirectUri, message))
		return
	}

	payload := gin.H{"message": message}
	for key, value := range extra {
		payload[key] = value
	}

	c.JSON(status, payload)
}

func respondOIDCCosyError(c *gin.Context, redirectUri string, err error) {
	if c.Request.Method == http.MethodGet {
		c.Redirect(http.StatusFound, buildOIDCFrontendLoginErrorRedirect(redirectUri, "SSO login failed"))
		return
	}

	cosy.ErrHandler(c, err)
}

func OIDCCallback(c *gin.Context) {
	var loginUser OIDCLoginUser
	redirectUri := settings.OIDCSettings.RedirectUri

	if err := c.ShouldBind(&loginUser); err != nil {
		loginUser.Code = c.Query("code")
		loginUser.State = c.Query("state")
	}

	if loginUser.Code == "" || loginUser.State == "" {
		respondOIDCError(c, redirectUri, http.StatusBadRequest, "Missing code or state", nil)
		return
	}

	secret, err := c.Cookie(middleware.OIDCStateCookieName)
	if err != nil {
		respondOIDCError(c, redirectUri, http.StatusBadRequest, "State cookie not found", nil)
		return
	}

	login := sso.ResumeLogin(sso.OIDCStatePrefix, secret)
	if !login.StateMatches(loginUser.State) {
		respondOIDCError(c, redirectUri, http.StatusForbidden, "State mismatch", nil)
		return
	}

	c.SetCookie(middleware.OIDCStateCookieName, "", -1, "/", "", cSettings.ServerSettings.EnableHTTPS, true)

	endpoint := settings.OIDCSettings.Endpoint
	clientId := settings.OIDCSettings.ClientId
	clientSecret := settings.OIDCSettings.ClientSecret

	if endpoint == "" || clientId == "" || clientSecret == "" || redirectUri == "" {
		respondOIDCError(c, redirectUri, http.StatusInternalServerError, "OIDC is not configured", nil)
		return
	}

	ctx := context.Background()
	ctx, err = newOIDCRequestContext(ctx)
	if err != nil {
		respondOIDCCosyError(c, redirectUri, err)
		return
	}

	provider, err := oidc.NewProvider(ctx, endpoint)
	if err != nil {
		respondOIDCCosyError(c, redirectUri, err)
		return
	}

	scopes := []string{oidc.ScopeOpenID, "profile", "email"}
	if settings.OIDCSettings.Scopes != "" {
		scopes = strings.Split(settings.OIDCSettings.Scopes, " ")
	}

	oauth2Config := oauth2.Config{
		ClientID:     clientId,
		ClientSecret: clientSecret,
		RedirectURL:  redirectUri,
		Endpoint:     provider.Endpoint(),
		Scopes:       scopes,
	}

	var exchangeOptions []oauth2.AuthCodeOption
	if oidcSupportsPKCE(provider) {
		exchangeOptions = append(exchangeOptions, oauth2.VerifierOption(login.CodeVerifier()))
	}

	oauth2Token, err := oauth2Config.Exchange(ctx, loginUser.Code, exchangeOptions...)
	if err != nil {
		respondOIDCCosyError(c, redirectUri, err)
		return
	}

	rawIDToken, ok := oauth2Token.Extra("id_token").(string)
	if !ok {
		respondOIDCError(c, redirectUri, http.StatusInternalServerError, "No id_token field in oauth2 token", nil)
		return
	}

	idTokenVerifier := provider.Verifier(&oidc.Config{ClientID: clientId})
	idToken, err := idTokenVerifier.Verify(ctx, rawIDToken)
	if err != nil {
		respondOIDCCosyError(c, redirectUri, err)
		return
	}

	// OpenID Connect obliges every provider to return the nonce, so this also
	// covers providers without PKCE, and those that take a verifier for a code
	// that was requested without a challenge.
	if !login.NonceMatches(idToken.Nonce) {
		respondOIDCError(c, redirectUri, http.StatusForbidden, ssoNonceError(idToken.Nonce), nil)
		return
	}

	var claims map[string]interface{}

	if err := idToken.Claims(&claims); err != nil {
		respondOIDCCosyError(c, redirectUri, err)
		return
	}

	username, resolvedBy, rejectReason := resolveOIDCUsername(claims)
	if rejectReason != "" {
		respondOIDCError(c, redirectUri, http.StatusForbidden, rejectReason, gin.H{
			"identifier":        settings.OIDCSettings.Identifier,
			"resolved_by":       resolvedBy,
			"resolved_username": username,
		})
		return
	}

	u, err := user.ResolveOIDCUser(user.OIDCIdentity{
		Issuer:          idToken.Issuer,
		Subject:         idToken.Subject,
		Username:        username,
		UnverifiedEmail: resolvedBy == "email" && !oidcEmailVerified(claims),
		Groups:          oidcGroups(claims, settings.OIDCSettings.GetGroupsClaim()),
	})
	if err != nil {
		var refused user.OIDCLoginRefused
		switch {
		case errors.Is(err, gorm.ErrRecordNotFound):
			refused = "User not exist"
		case !errors.As(err, &refused):
			respondOIDCCosyError(c, redirectUri, err)
			return
		}
		respondOIDCError(c, redirectUri, http.StatusForbidden, refused.Error(), gin.H{
			"identifier":        settings.OIDCSettings.Identifier,
			"resolved_by":       resolvedBy,
			"resolved_username": username,
		})
		return
	}

	if beginRequiredMFA(c, u, user.LoginProofExternal) {
		return
	}
	userToken, err := user.IssueLoginToken(u, user.LoginProofExternal)
	if err != nil {
		respondOIDCCosyError(c, redirectUri, err)
		return
	}

	middleware.EnsureSecureSessionCookie(c)

	if c.Request.Method == http.MethodGet {
		c.Redirect(http.StatusFound, buildOIDCFrontendLoginRedirect(redirectUri, userToken.Token))
		return
	}

	c.JSON(http.StatusOK, LoginResponse{
		Message:            "ok",
		AccessTokenPayload: userToken,
	})
}

// oidcDefaultIdentifierClaims is the claim order used when no Identifier is
// configured. Only claims the IdP controls are listed: display names and
// preferred_username can be chosen or changed by the end user at many IdPs.
var oidcDefaultIdentifierClaims = []string{"email", "sub"}

// resolveOIDCUsername selects the local username from verified ID token
// claims. A configured Identifier is used exclusively; otherwise the first
// present default claim is used. The email claim is only trusted when the IdP
// asserts email_verified, unless the operator opted out. A non-empty
// rejectReason means the login must be refused.
func resolveOIDCUsername(claims map[string]any) (username, resolvedBy, rejectReason string) {
	if identifier := settings.OIDCSettings.Identifier; identifier != "" {
		username, _ = claims[identifier].(string)
		if username == "" {
			return "", identifier, "OIDC claim \"" + identifier + "\" configured as identifier is missing or not a non-empty string"
		}
		resolvedBy = identifier
	} else {
		for _, claim := range oidcDefaultIdentifierClaims {
			if v, _ := claims[claim].(string); v != "" {
				username, resolvedBy = v, claim
				break
			}
		}
		if username == "" {
			return "", "", "OIDC token has no usable identifier claim"
		}
	}

	if resolvedBy == "email" && !settings.OIDCSettings.TrustUnverifiedEmail && !oidcEmailVerified(claims) {
		return username, resolvedBy, "OIDC email claim is not verified (email_verified is not true)"
	}

	return username, resolvedBy, ""
}

// oidcEmailVerified accepts both the boolean form required by OIDC Core and
// the string form some IdPs send.
func oidcEmailVerified(claims map[string]any) bool {
	switch v := claims["email_verified"].(type) {
	case bool:
		return v
	case string:
		return strings.EqualFold(v, "true")
	}
	return false
}

// oidcGroups reads the groups of the account from a top-level claim holding a
// list of strings or a single string. Anything else counts as no group.
func oidcGroups(claims map[string]any, claim string) []string {
	switch value := claims[claim].(type) {
	case string:
		return []string{value}
	case []any:
		groups := make([]string, 0, len(value))
		for _, element := range value {
			if group, ok := element.(string); ok {
				groups = append(groups, group)
			}
		}
		return groups
	}
	return nil
}

func buildOIDCFrontendLoginRedirect(redirectUri string, token string) string {
	return buildOIDCFrontendRedirect(redirectUri, "oidc_token", token)
}

func buildOIDCFrontendLoginRedirectWithQuery(key, value string) string {
	return buildOIDCFrontendRedirect(settings.OIDCSettings.RedirectUri, key, value)
}

func buildOIDCFrontendRedirect(redirectUri, key, value string) string {
	parsed, err := url.Parse(redirectUri)
	if err != nil {
		return "/#/login?" + url.QueryEscape(key) + "=" + url.QueryEscape(value)
	}

	basePath := strings.TrimSuffix(parsed.Path, "/api/oidc_callback")
	if basePath == "" {
		basePath = "/"
	}

	query := url.Values{}
	query.Set(key, value)

	parsed.Path = basePath
	parsed.RawQuery = ""
	parsed.Fragment = "/login?" + query.Encode()

	return parsed.String()
}

func buildOIDCFrontendLoginErrorRedirect(redirectUri string, message string) string {
	parsed, err := url.Parse(redirectUri)
	if err != nil {
		return "/#/login?sso_error=" + url.QueryEscape(message)
	}

	basePath := strings.TrimSuffix(parsed.Path, "/api/oidc_callback")
	if basePath == "" {
		basePath = "/"
	}

	query := url.Values{}
	query.Set("sso_error", message)

	parsed.Path = basePath
	parsed.RawQuery = ""
	parsed.Fragment = "/login?" + query.Encode()

	return parsed.String()
}

// oidcSupportsPKCE reports whether the provider announces PKCE with S256. Others
// get no challenge, as some refuse parameters they do not know.
func oidcSupportsPKCE(provider *oidc.Provider) bool {
	var metadata struct {
		CodeChallengeMethods []string `json:"code_challenge_methods_supported"`
	}
	return provider.Claims(&metadata) == nil && slices.Contains(metadata.CodeChallengeMethods, "S256")
}

// ssoNonceError tells the user why the nonce of a token was refused.
func ssoNonceError(nonce string) string {
	if nonce == "" {
		return "The identity provider returned no nonce, please sign in again"
	}
	return "This login was started in another browser, please sign in again"
}

func GetOIDCUri(c *gin.Context) {
	endpoint := settings.OIDCSettings.Endpoint
	clientId := settings.OIDCSettings.ClientId
	redirectUri := settings.OIDCSettings.RedirectUri
	scopes := settings.OIDCSettings.Scopes

	if endpoint == "" || clientId == "" || redirectUri == "" {
		c.JSON(http.StatusOK, gin.H{
			"uri": "",
		})
		return
	}

	ctx := context.Background()
	ctx, err := newOIDCRequestContext(ctx)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	provider, err := oidc.NewProvider(ctx, endpoint)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	scopeList := []string{oidc.ScopeOpenID, "profile", "email"}
	if scopes != "" {
		scopeList = strings.Split(scopes, " ")
	}

	oauth2Config := oauth2.Config{
		ClientID:    clientId,
		RedirectURL: redirectUri,
		Endpoint:    provider.Endpoint(),
		Scopes:      scopeList,
	}

	login := sso.NewLogin(sso.OIDCStatePrefix)
	options := []oauth2.AuthCodeOption{oidc.Nonce(login.Nonce())}
	if oidcSupportsPKCE(provider) {
		options = append(options, oauth2.S256ChallengeOption(login.CodeVerifier()))
	}

	c.SetCookie(middleware.OIDCStateCookieName, login.Secret(), 300, "/", "", cSettings.ServerSettings.EnableHTTPS, true)

	c.JSON(http.StatusOK, gin.H{
		"uri": oauth2Config.AuthCodeURL(login.State(), options...),
	})
}
