package preview

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/davidmolnarnet/firproject/internal/identity"
	jose "github.com/go-jose/go-jose/v4"
)

var providerKey = sync.OnceValues(func() (*rsa.PrivateKey, error) {
	return rsa.GenerateKey(rand.Reader, 2048)
})

func oidcProvider(t *testing.T, mode string) *httptest.Server {
	t.Helper()
	key, err := providerKey()
	if err != nil {
		t.Fatal(err)
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var nonce, challenge, redirect string
	var provider *httptest.Server
	provider = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		encode := func(value any) {
			if err := json.NewEncoder(w).Encode(value); err != nil {
				t.Error(err)
			}
		}
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			encode(map[string]any{
				"issuer": provider.URL, "authorization_endpoint": provider.URL + "/authorize",
				"token_endpoint": provider.URL + "/token", "jwks_uri": provider.URL + "/keys",
				"response_types_supported": []string{"code"}, "subject_types_supported": []string{"public"},
				"id_token_signing_alg_values_supported": []string{"RS256"},
			})
		case "/keys":
			encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, Algorithm: string(jose.RS256), Use: "sig"}}})
		case "/authorize":
			query := r.URL.Query()
			if query.Get("response_type") != "code" || query.Get("client_id") != "test-client" ||
				query.Get("code_challenge_method") != "S256" || query.Get("scope") != "openid" ||
				query.Get("state") == "" || query.Get("nonce") == "" || query.Get("code_challenge") == "" {
				http.Error(w, "Invalid authorization request", http.StatusBadRequest)
				return
			}
			mu.Lock()
			nonce, challenge, redirect = query.Get("nonce"), query.Get("code_challenge"), query.Get("redirect_uri")
			mu.Unlock()
			http.Redirect(w, r, redirect+"?"+url.Values{
				"code": {"test-authorization-code"}, "state": {query.Get("state")},
			}.Encode(), http.StatusSeeOther)
		case "/token":
			if err := r.ParseForm(); err != nil {
				http.Error(w, "Invalid form", http.StatusBadRequest)
				return
			}
			mu.Lock()
			expectedNonce, expectedChallenge, expectedRedirect := nonce, challenge, redirect
			mu.Unlock()
			digest := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
			clientID, secret, ok := r.BasicAuth()
			if !ok || clientID != "test-client" || secret != "test-client-secret" ||
				r.PostForm.Get("code") != "test-authorization-code" || expectedChallenge == "" ||
				base64.RawURLEncoding.EncodeToString(digest[:]) != expectedChallenge ||
				r.PostForm.Get("redirect_uri") != expectedRedirect ||
				r.PostForm.Get("grant_type") != "authorization_code" {
				http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
				return
			}
			claims := map[string]any{
				"iss": provider.URL, "aud": "test-client", "sub": "mapped-subject",
				"exp": time.Now().Add(time.Hour).Unix(), "iat": time.Now().Unix(), "nonce": expectedNonce,
			}
			switch mode {
			case "wrong issuer":
				claims["iss"] = "https://different.example"
			case "wrong audience":
				claims["aud"] = "another-client"
			case "expired":
				claims["exp"] = time.Now().Add(-time.Hour).Unix()
			case "wrong nonce":
				claims["nonce"] = "not-the-browser-nonce"
			case "unmapped subject":
				claims["sub"] = "unmapped-subject"
			}
			data, err := json.Marshal(claims)
			if err != nil {
				t.Error(err)
				http.Error(w, "Test provider error", http.StatusInternalServerError)
				return
			}
			signed, err := signer.Sign(data)
			if err != nil {
				t.Error(err)
				http.Error(w, "Test provider error", http.StatusInternalServerError)
				return
			}
			raw, err := signed.CompactSerialize()
			if err != nil {
				t.Error(err)
				http.Error(w, "Test provider error", http.StatusInternalServerError)
				return
			}
			tokens := map[string]any{"access_token": "test-access-token", "token_type": "Bearer", "id_token": raw}
			if mode == "missing ID token" {
				delete(tokens, "id_token")
			}
			encode(tokens)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(provider.Close)
	return provider
}

func oidcAccounts(t *testing.T, provider *httptest.Server) (*httptest.Server, *Server, *http.Client, string, identity.Config) {
	t.Helper()
	t.Setenv("FIR_TEST_OIDC_SECRET", "test-client-secret")
	ctx := oidc.ClientContext(context.Background(), provider.Client())
	web, server, client, _, path, config, _ := accountServer(t, ctx, func(config *identity.Config) {
		config.OIDC = &identity.OIDC{
			Issuer: provider.URL, ClientID: "test-client", ClientSecretEnv: "FIR_TEST_OIDC_SECRET",
		}
		config.Users[0].OIDCSubject = "mapped-subject"
	})
	return web, server, client, path, config
}

func beginOIDC(t *testing.T, provider, web *httptest.Server, client *http.Client) string {
	t.Helper()
	_, login := request(t, client, http.MethodGet, web.URL+"/login", nil)
	if !strings.Contains(login, "Sign in with OpenID Connect") {
		t.Fatal("OIDC sign-in not offered")
	}
	response, body := request(t, client, http.MethodPost, web.URL+"/oidc/login", url.Values{"csrf": {getCSRF(t, login)}})
	if response.StatusCode != http.StatusSeeOther {
		t.Fatalf("start OIDC: %d %s", response.StatusCode, body)
	}
	providerClient := *provider.Client()
	providerClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	response, body = request(t, &providerClient, http.MethodGet, response.Header.Get("Location"), nil)
	if response.StatusCode != http.StatusSeeOther {
		t.Fatalf("provider authorization: %d %s", response.StatusCode, body)
	}
	callback := response.Header.Get("Location")
	if !strings.HasPrefix(callback, web.URL+"/oidc/callback?") {
		t.Fatal("incorrect redirect URI")
	}
	return callback
}

func TestOIDCOnlySignInDoesNotOfferPasswordForm(t *testing.T) {
	provider := oidcProvider(t, "")
	ctx := oidc.ClientContext(context.Background(), provider.Client())
	web, _, client, _, _, _, _ := accountServer(t, ctx, func(config *identity.Config) {
		config.OIDC = &identity.OIDC{Issuer: provider.URL, ClientID: "test-client"}
		for i := range config.Users {
			config.Users[i].PasswordHash = ""
			config.Users[i].OIDCSubject = config.Users[i].ID
		}
	})
	response, page := request(t, client, http.MethodGet, web.URL+"/login", nil)
	if response.StatusCode != http.StatusOK || strings.Contains(page, `name="password"`) ||
		strings.Contains(page, `name="code"`) || !strings.Contains(page, `action="/oidc/login"`) {
		t.Fatal("OIDC-only configuration offered unusable password/code login")
	}
}

func TestOIDCSignInAndReplay(t *testing.T) {
	provider := oidcProvider(t, "")
	web, _, client, _, _ := oidcAccounts(t, provider)
	response, _ := request(t, client, http.MethodPost, web.URL+"/oidc/login", url.Values{"csrf": {"bad"}})
	if response.StatusCode != http.StatusForbidden {
		t.Fatal("OIDC start accepted invalid CSRF")
	}
	callback := beginOIDC(t, provider, web, client)
	unbound := *web.Client()
	unbound.Jar = nil
	unbound.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	response, _ = request(t, &unbound, http.MethodGet, callback, nil)
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatal("OIDC callback accepted missing browser binding")
	}
	response, body := request(t, client, http.MethodGet, callback, nil)
	if response.StatusCode != http.StatusSeeOther || response.Header.Get("Location") != "/" {
		t.Fatalf("valid OIDC sign-in rejected: %d %s", response.StatusCode, body)
	}
	response, body = request(t, client, http.MethodGet, web.URL+"/", nil)
	if response.StatusCode != http.StatusOK || !strings.Contains(body, "test-editor · editor") {
		t.Fatalf("OIDC account session missing: %d %s", response.StatusCode, body)
	}
	response, _ = request(t, client, http.MethodGet, callback, nil)
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatal("OIDC callback replay accepted")
	}
}

func TestOIDCRejectsInvalidIdentityTokens(t *testing.T) {
	for _, mode := range []string{"wrong issuer", "wrong audience", "expired", "wrong nonce", "unmapped subject", "missing ID token"} {
		t.Run(mode, func(t *testing.T) {
			provider := oidcProvider(t, mode)
			web, _, client, _, _ := oidcAccounts(t, provider)
			callback := beginOIDC(t, provider, web, client)
			response, _ := request(t, client, http.MethodGet, callback, nil)
			if response.StatusCode != http.StatusUnauthorized {
				t.Fatalf("invalid OIDC sign-in accepted: %d", response.StatusCode)
			}
			response, _ = request(t, client, http.MethodGet, web.URL+"/", nil)
			if response.StatusCode != http.StatusSeeOther {
				t.Fatal("failed OIDC sign-in established a session")
			}
		})
	}
}

func TestOIDCExpiryAndConfigurationChanges(t *testing.T) {
	for _, mode := range []string{"expired state", "changed membership", "changed provider"} {
		t.Run(mode, func(t *testing.T) {
			provider := oidcProvider(t, "")
			web, server, client, path, config := oidcAccounts(t, provider)
			callback := beginOIDC(t, provider, web, client)
			switch mode {
			case "expired state":
				server.mu.Lock()
				for state, attempt := range server.pendingOIDC {
					attempt.expires = time.Now().Add(-time.Second)
					server.pendingOIDC[state] = attempt
				}
				server.mu.Unlock()
			case "changed membership":
				config.Users[0].Disabled = true
				saveAccounts(t, path, config)
			case "changed provider":
				config.OIDC.ClientID = "changed-client"
				saveAccounts(t, path, config)
			}
			response, _ := request(t, client, http.MethodGet, callback, nil)
			expected := http.StatusUnauthorized
			if mode == "changed provider" {
				expected = http.StatusServiceUnavailable
			}
			if response.StatusCode != expected {
				t.Fatalf("stale OIDC flow: got %d want %d", response.StatusCode, expected)
			}
		})
	}
}
