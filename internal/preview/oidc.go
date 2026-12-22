package preview

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/davidmolnarnet/firproject/internal/identity"
	"golang.org/x/oauth2"
)

const oidcAge = 5 * time.Minute

type oidcAuthentication struct {
	oauth    oauth2.Config
	verifier *oidc.IDTokenVerifier
	client   *http.Client
}

type oidcAttempt struct {
	binding, nonce, verifier string
	expires                  time.Time
	revision                 [32]byte
}

type httpsTransport struct{ base http.RoundTripper }

func (t httpsTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if !identity.HTTPSURL(r.URL.String()) {
		return nil, fmt.Errorf("OIDC requests require HTTPS")
	}
	return t.base.RoundTrip(r)
}

func newOIDC(ctx context.Context, config identity.OIDC, callback string) (*oidcAuthentication, error) {
	base := http.DefaultTransport
	if custom, ok := ctx.Value(oauth2.HTTPClient).(*http.Client); ok && custom.Transport != nil {
		base = custom.Transport
	}
	client := &http.Client{Transport: httpsTransport{base: base}, Timeout: 10 * time.Second}
	discovery, cancel := context.WithTimeout(oidc.ClientContext(ctx, client), 10*time.Second)
	defer cancel()
	provider, err := oidc.NewProvider(discovery, config.Issuer)
	if err != nil {
		return nil, fmt.Errorf("discover OIDC provider: %w", err)
	}
	endpoint := provider.Endpoint()
	var metadata struct {
		JWKS string `json:"jwks_uri"`
	}
	if err := provider.Claims(&metadata); err != nil {
		return nil, fmt.Errorf("read OIDC metadata: %w", err)
	}
	if !identity.HTTPSURL(endpoint.AuthURL) || !identity.HTTPSURL(endpoint.TokenURL) || !identity.HTTPSURL(metadata.JWKS) {
		return nil, fmt.Errorf("OIDC authorization, token, and key endpoints must use HTTPS")
	}
	var secret string
	if config.ClientSecretEnv != "" {
		secret = os.Getenv(config.ClientSecretEnv)
		if secret == "" {
			return nil, fmt.Errorf("OIDC client secret environment variable is empty")
		}
	}
	return &oidcAuthentication{
		oauth: oauth2.Config{
			ClientID: config.ClientID, ClientSecret: secret, Endpoint: endpoint,
			RedirectURL: callback, Scopes: []string{oidc.ScopeOpenID},
		},
		verifier: provider.VerifierContext(oidc.ClientContext(ctx, client), &oidc.Config{ClientID: config.ClientID}),
		client:   client,
	}, nil
}

func (s *Server) oidcCookieName() string {
	return s.loginName + "_oidc"
}

func (s *Server) oidcLogin(w http.ResponseWriter, r *http.Request) {
	if s.oidc == nil {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodPost {
		methodNotAllowed(w, "POST")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid form", http.StatusBadRequest)
		return
	}
	cookie, err := r.Cookie(s.loginName)
	if err != nil || !sameToken(cookie.Value, r.PostForm.Get("csrf")) {
		http.Error(w, "Invalid request", http.StatusForbidden)
		return
	}
	if !s.allowAttempt() {
		http.Error(w, "Too many attempts. Try again in one minute.", http.StatusTooManyRequests)
		return
	}
	state, err := AccessCode()
	if err != nil {
		s.internalError(w, "create OIDC state", err)
		return
	}
	binding, err := AccessCode()
	if err != nil {
		s.internalError(w, "create OIDC browser binding", err)
		return
	}
	nonce, err := AccessCode()
	if err != nil {
		s.internalError(w, "create OIDC nonce", err)
		return
	}
	verifier, err := AccessCode()
	if err != nil {
		s.internalError(w, "create PKCE verifier", err)
		return
	}
	s.mu.Lock()
	now := time.Now()
	for key, attempt := range s.pendingOIDC {
		if !now.Before(attempt.expires) {
			delete(s.pendingOIDC, key)
		}
	}
	if len(s.pendingOIDC) >= 100 {
		s.mu.Unlock()
		http.Error(w, "Too many pending sign-ins. Try again later.", http.StatusServiceUnavailable)
		return
	}
	s.pendingOIDC[state] = oidcAttempt{
		binding: binding, nonce: nonce, verifier: verifier,
		expires: now.Add(oidcAge), revision: requestAccounts(r).Revision,
	}
	s.mu.Unlock()
	// A top-level redirect from the external provider must carry this binding.
	http.SetCookie(w, &http.Cookie{
		Name: s.oidcCookieName(), Value: binding, Path: "/oidc/callback",
		HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: int(oidcAge.Seconds()),
	})
	location := s.oidc.oauth.AuthCodeURL(state, oidc.Nonce(nonce), oauth2.S256ChallengeOption(verifier))
	http.Redirect(w, r, location, http.StatusSeeOther)
}

func (s *Server) oidcCallback(w http.ResponseWriter, r *http.Request) {
	if s.oidc == nil {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet {
		methodNotAllowed(w, "GET")
		return
	}
	query := r.URL.Query()
	if len(query["state"]) != 1 || len(query["code"]) != 1 || query.Get("error") != "" ||
		query.Get("code") == "" || len(query.Get("code")) > 4096 {
		s.oidcFailure(w)
		return
	}
	state := query.Get("state")
	binding, err := r.Cookie(s.oidcCookieName())
	if err != nil {
		s.oidcFailure(w)
		return
	}
	config := requestAccounts(r)
	s.mu.Lock()
	attempt, ok := s.pendingOIDC[state]
	valid := ok && time.Now().Before(attempt.expires) && sameToken(binding.Value, attempt.binding) &&
		attempt.revision == config.Revision
	if valid || (ok && !time.Now().Before(attempt.expires)) {
		delete(s.pendingOIDC, state)
	}
	s.mu.Unlock()
	if !valid {
		s.oidcFailure(w)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name: s.oidcCookieName(), Path: "/oidc/callback", HttpOnly: true,
		SameSite: http.SameSiteLaxMode, MaxAge: -1,
	})
	ctx, cancel := context.WithTimeout(oidc.ClientContext(r.Context(), s.oidc.client), 10*time.Second)
	defer cancel()
	tokens, err := s.oidc.oauth.Exchange(ctx, query.Get("code"), oauth2.VerifierOption(attempt.verifier))
	if err != nil {
		s.oidcFailure(w)
		return
	}
	rawID, ok := tokens.Extra("id_token").(string)
	if !ok || strings.TrimSpace(rawID) == "" {
		s.oidcFailure(w)
		return
	}
	token, err := s.oidc.verifier.Verify(ctx, rawID)
	if err != nil || !sameToken(token.Nonce, attempt.nonce) {
		s.oidcFailure(w)
		return
	}
	if token.AccessTokenHash != "" {
		if err := token.VerifyAccessToken(tokens.AccessToken); err != nil {
			s.oidcFailure(w)
			return
		}
	}
	user, ok := config.OIDCLogin(token.Subject)
	if !ok {
		s.oidcFailure(w)
		return
	}
	s.startSession(w, r, user, config.Revision)
}

func (s *Server) oidcFailure(w http.ResponseWriter) {
	s.log.Print("OIDC sign-in rejected")
	http.Error(w, "Sign-in failed. Return to the sign-in page and try again, or contact the operator.", http.StatusUnauthorized)
}
