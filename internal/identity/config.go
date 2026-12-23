// Package identity loads operator-managed identities separately from project content.
package identity

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"golang.org/x/crypto/bcrypt"
)

const PasswordCost = 12

var identifier = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)
var passwordHash = regexp.MustCompile(`^\$2[aby]\$[0-9]{2}\$[./A-Za-z0-9]{53}$`)
var environmentName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

type User struct {
	ID           string `json:"id"`
	Role         string `json:"role"`
	PasswordHash string `json:"password_hash,omitempty"`
	OIDCSubject  string `json:"oidc_subject,omitempty"`
	Disabled     bool   `json:"disabled,omitempty"`
}

type OIDC struct {
	Issuer          string `json:"issuer"`
	ClientID        string `json:"client_id"`
	ClientSecretEnv string `json:"client_secret_env,omitempty"`
}

type Config struct {
	ProjectDirectory string   `json:"project_directory"`
	Users            []User   `json:"users"`
	OIDC             *OIDC    `json:"oidc,omitempty"`
	Revision         [32]byte `json:"-"`
}

// GeneratePassword returns a random password and its bcrypt representation.
// The password must be delivered privately; only the hash belongs in the config.
func GeneratePassword() (string, string, error) {
	var random [32]byte
	if _, err := rand.Read(random[:]); err != nil {
		return "", "", fmt.Errorf("generate password: %w", err)
	}
	password := base64.RawURLEncoding.EncodeToString(random[:])
	hash, err := bcrypt.GenerateFromPassword([]byte(password), PasswordCost)
	if err != nil {
		return "", "", fmt.Errorf("hash password: %w", err)
	}
	return password, string(hash), nil
}

// Load validates a bounded, private config bound to one canonical project path.
func Load(path, projectRoot string) (*Config, error) {
	root, err := canonical(projectRoot)
	if err != nil {
		return nil, fmt.Errorf("resolve project directory: %w", err)
	}
	original, err := os.Lstat(path)
	if err != nil {
		return nil, fmt.Errorf("inspect authentication file: %w", err)
	}
	if !original.Mode().IsRegular() {
		return nil, fmt.Errorf("authentication file must be a regular private file (mode 0600)")
	}
	absolute, err := canonical(path)
	if err != nil {
		return nil, fmt.Errorf("resolve authentication file: %w", err)
	}
	parent, err := canonical(filepath.Dir(absolute))
	if err != nil {
		return nil, fmt.Errorf("resolve authentication directory: %w", err)
	}
	absolute = filepath.Join(parent, filepath.Base(absolute))
	relative, err := filepath.Rel(root, absolute)
	if err != nil || relative == "." || filepath.IsLocal(relative) {
		return nil, fmt.Errorf("authentication file must be outside the project directory")
	}
	directory, err := os.Stat(parent)
	if err != nil {
		return nil, fmt.Errorf("inspect authentication directory: %w", err)
	}
	if runtime.GOOS != "windows" && directory.Mode().Perm()&0o022 != 0 {
		return nil, fmt.Errorf("authentication directory must not be writable by other users")
	}
	info, err := os.Lstat(absolute)
	if err != nil {
		return nil, fmt.Errorf("inspect authentication file: %w", err)
	}
	if !info.Mode().IsRegular() || !os.SameFile(original, info) || (runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0) {
		return nil, fmt.Errorf("authentication file must be a regular private file (mode 0600)")
	}
	file, err := os.Open(absolute)
	if err != nil {
		return nil, fmt.Errorf("open authentication file: %w", err)
	}
	data, readErr := io.ReadAll(io.LimitReader(file, (1<<20)+1))
	closeErr := file.Close()
	if readErr != nil {
		return nil, fmt.Errorf("read authentication file: %w", readErr)
	}
	if closeErr != nil {
		return nil, fmt.Errorf("close authentication file: %w", closeErr)
	}
	if len(data) > 1<<20 {
		return nil, fmt.Errorf("authentication file exceeds 1 MiB")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var config Config
	if err := decoder.Decode(&config); err != nil {
		return nil, fmt.Errorf("invalid authentication JSON: %w", err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return nil, fmt.Errorf("authentication file must contain one JSON object")
	}
	if !filepath.IsAbs(config.ProjectDirectory) {
		return nil, fmt.Errorf("project_directory must be absolute")
	}
	configuredRoot, err := canonical(config.ProjectDirectory)
	if err != nil || configuredRoot != root {
		return nil, fmt.Errorf("authentication file belongs to a different project directory")
	}
	if config.OIDC != nil {
		if !HTTPSURL(config.OIDC.Issuer) || strings.Contains(config.OIDC.Issuer, "?") ||
			strings.TrimSpace(config.OIDC.ClientID) == "" ||
			(config.OIDC.ClientSecretEnv != "" && !environmentName.MatchString(config.OIDC.ClientSecretEnv)) {
			return nil, fmt.Errorf("invalid OIDC issuer, client ID, or secret environment variable")
		}
	}
	if len(config.Users) == 0 || len(config.Users) > 1000 {
		return nil, fmt.Errorf("authentication file must contain 1 to 1000 users")
	}
	ids, subjects := make(map[string]bool), make(map[string]bool)
	for _, user := range config.Users {
		if !identifier.MatchString(user.ID) || ids[user.ID] {
			return nil, fmt.Errorf("user IDs must be unique lowercase identifiers of at most 64 characters")
		}
		ids[user.ID] = true
		if user.Role != "editor" && user.Role != "viewer" {
			return nil, fmt.Errorf("user role must be editor or viewer")
		}
		if user.PasswordHash != "" {
			cost, err := bcrypt.Cost([]byte(user.PasswordHash))
			if err != nil || !passwordHash.MatchString(user.PasswordHash) || cost < PasswordCost || cost > 14 {
				return nil, fmt.Errorf("password hashes must be bcrypt with cost 12 to 14")
			}
		}
		if user.OIDCSubject != "" {
			if config.OIDC == nil || len(user.OIDCSubject) > 255 || subjects[user.OIDCSubject] {
				return nil, fmt.Errorf("OIDC subjects require a provider and must be unique and at most 255 bytes")
			}
			subjects[user.OIDCSubject] = true
		}
		if user.PasswordHash == "" && user.OIDCSubject == "" {
			return nil, fmt.Errorf("each user must have a password hash or an OIDC subject")
		}
	}
	config.Revision = sha256.Sum256(data)
	return &config, nil
}

func canonical(path string) (string, error) {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	return filepath.Abs(resolved)
}

func HTTPSURL(value string) bool {
	parsed, err := url.Parse(value)
	return err == nil && parsed.Scheme == "https" && parsed.Hostname() != "" &&
		parsed.User == nil && parsed.Fragment == ""
}

func (c *Config) Find(id string) (User, bool) {
	for _, user := range c.Users {
		if user.ID == id && !user.Disabled {
			return user, true
		}
	}
	return User{}, false
}

func (c *Config) LocalLogin(id, password string, dummyHash []byte) (User, bool) {
	user, found := c.Find(id)
	hash := dummyHash
	if found && user.PasswordHash != "" {
		hash = []byte(user.PasswordHash)
	}
	err := bcrypt.CompareHashAndPassword(hash, []byte(password))
	return user, err == nil && found && user.PasswordHash != "" && len(password) <= 72
}

func (c *Config) OIDCLogin(subject string) (User, bool) {
	for _, user := range c.Users {
		if !user.Disabled && subject != "" && user.OIDCSubject == subject {
			return user, true
		}
	}
	return User{}, false
}
