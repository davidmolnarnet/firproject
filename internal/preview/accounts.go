package preview

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/davidmolnarnet/firproject/internal/identity"
	"golang.org/x/crypto/bcrypt"
)

type accountsContextKey struct{}

// NewWithAccounts enables operator-managed identities without enabling network access.
func NewWithAccounts(ctx context.Context, root, host, configPath string, logger *log.Logger) (*Server, error) {
	if !filepath.IsAbs(configPath) {
		if filepath.VolumeName(configPath) != "" || (len(configPath) > 0 && os.IsPathSeparator(configPath[0])) {
			return nil, fmt.Errorf("authentication file path must not be drive-relative or root-relative")
		}
		directory, err := os.Getwd()
		if err != nil {
			return nil, fmt.Errorf("resolve authentication file: %w", err)
		}
		configPath = directory + string(os.PathSeparator) + configPath
	}
	config, err := identity.Load(configPath, root)
	if err != nil {
		return nil, err
	}
	code, err := AccessCode()
	if err != nil {
		return nil, err
	}
	server, err := New(root, host, code, logger)
	if err != nil {
		return nil, err
	}
	server.accountPath, server.accounts = configPath, config
	server.dummyHash, err = bcrypt.GenerateFromPassword([]byte(code), identity.PasswordCost)
	if err != nil {
		return nil, fmt.Errorf("prepare password authentication: %w", err)
	}
	if config.OIDC != nil {
		server.oidc, err = newOIDC(ctx, *config.OIDC, "http://"+host+"/oidc/callback")
		if err != nil {
			return nil, err
		}
		server.pendingOIDC = make(map[string]oidcAttempt)
	}
	return server, nil
}

func requestAccounts(r *http.Request) *identity.Config {
	config, _ := r.Context().Value(accountsContextKey{}).(*identity.Config)
	return config
}

func sameProvider(a, b *identity.OIDC) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func (s *Server) authorizeAccounts(w http.ResponseWriter, r *http.Request) (*http.Request, bool) {
	config, err := identity.Load(s.accountPath, s.root)
	if err != nil {
		s.log.Printf("reload authentication configuration: %v", err)
		http.Error(w, "Authentication configuration is unavailable. Check the server output.", http.StatusServiceUnavailable)
		return r, false
	}
	if !sameProvider(config.OIDC, s.accounts.OIDC) {
		s.log.Print("OIDC configuration changed; restart the server to apply it")
		http.Error(w, "Authentication configuration changed. Restart the server.", http.StatusServiceUnavailable)
		return r, false
	}
	r = r.WithContext(context.WithValue(r.Context(), accountsContextKey{}, config))
	switch r.URL.Path {
	case "/login", "/oidc/login", "/oidc/callback":
		return r, true
	}
	_, current, ok := s.currentSession(r)
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return r, false
	}
	if current.role != "editor" {
		switch r.URL.Path {
		case "/", "/attachment", "/theme", "/logout":
		default:
			http.Error(w, "Your project role does not allow editing.", http.StatusForbidden)
			return r, false
		}
	}
	return r, true
}

func (s *Server) startSession(w http.ResponseWriter, r *http.Request, user identity.User, revision [32]byte) {
	id, err := AccessCode()
	if err != nil {
		s.internalError(w, "create session", err)
		return
	}
	csrf, err := AccessCode()
	if err != nil {
		s.internalError(w, "create session token", err)
		return
	}
	s.mu.Lock()
	now := time.Now()
	for key, existing := range s.sessions {
		if !now.Before(existing.expires) {
			delete(s.sessions, key)
		}
	}
	if cookie, err := r.Cookie(s.sessionName); err == nil {
		delete(s.sessions, cookie.Value)
	}
	if len(s.sessions) >= 256 {
		s.mu.Unlock()
		http.Error(w, "Too many active sessions. Try again later.", http.StatusServiceUnavailable)
		return
	}
	s.sessions[id] = session{
		csrf: csrf, expires: now.Add(sessionAge), userID: user.ID, role: user.Role, revision: revision,
	}
	s.mu.Unlock()
	setCookie(w, s.sessionName, id, int(sessionAge.Seconds()))
	setCookie(w, s.loginName, "", -1)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}
