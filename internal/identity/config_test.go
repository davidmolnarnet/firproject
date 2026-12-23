package identity

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"golang.org/x/crypto/bcrypt"
)

var credentials = sync.OnceValues(func() ([2]string, error) {
	password, hash, err := GeneratePassword()
	return [2]string{password, hash}, err
})

func testConfig(t *testing.T) (string, string, Config, string) {
	t.Helper()
	pair, err := credentials()
	if err != nil {
		t.Fatal(err)
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(t.TempDir(), "accounts.json"), root, Config{
		ProjectDirectory: root,
		Users:            []User{{ID: "test-editor", Role: "editor", PasswordHash: pair[1]}},
	}, pair[0]
}

func writeConfig(t *testing.T, path string, config Config) {
	t.Helper()
	data, err := json.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestLocalIdentitiesAndRevocation(t *testing.T) {
	path, root, config, password := testConfig(t)
	writeConfig(t, path, config)
	loaded, err := Load(path, root)
	if err != nil {
		t.Fatal(err)
	}
	dummy := []byte(config.Users[0].PasswordHash)
	user, ok := loaded.LocalLogin("test-editor", password, dummy)
	if !ok || user.ID != "test-editor" || user.Role != "editor" {
		t.Fatalf("local login failed: %v", ok)
	}
	for _, input := range []struct{ id, password string }{
		{"missing", password}, {"test-editor", "incorrect"}, {"test-editor", password + strings.Repeat("x", 72)},
	} {
		if _, ok := loaded.LocalLogin(input.id, input.password, dummy); ok {
			t.Fatal("invalid credentials accepted")
		}
	}
	config.Users[0].Disabled = true
	writeConfig(t, path, config)
	disabled, err := Load(path, root)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := disabled.LocalLogin("test-editor", password, dummy); ok {
		t.Fatal("disabled account authenticated")
	}
	if disabled.Revision == loaded.Revision {
		t.Fatal("account changes did not change revision")
	}
}

func TestAuthenticationConfigValidation(t *testing.T) {
	for _, name := range []string{
		"different project", "relative project", "duplicate ID", "invalid ID", "unknown role",
		"invalid hash", "low hash cost", "missing credentials", "insecure issuer",
		"subject without provider", "duplicate subject", "empty client ID",
	} {
		t.Run(name, func(t *testing.T) {
			path, root, config, _ := testConfig(t)
			switch name {
			case "different project":
				config.ProjectDirectory = t.TempDir()
			case "relative project":
				config.ProjectDirectory = "."
			case "duplicate ID":
				config.Users = append(config.Users, config.Users[0])
			case "invalid ID":
				config.Users[0].ID = "Invalid User"
			case "unknown role":
				config.Users[0].Role = "administrator"
			case "invalid hash":
				config.Users[0].PasswordHash = "$2a$12$invalid"
			case "low hash cost":
				config.Users[0].PasswordHash = strings.Replace(config.Users[0].PasswordHash, "$12$", "$04$", 1)
			case "missing credentials":
				config.Users[0].PasswordHash = ""
			case "insecure issuer":
				config.OIDC = &OIDC{Issuer: "http://provider.example", ClientID: "client"}
			case "subject without provider":
				config.Users[0].OIDCSubject = "subject"
			case "duplicate subject":
				config.OIDC = &OIDC{Issuer: "https://provider.example", ClientID: "client"}
				config.Users[0].OIDCSubject = "subject"
				other := config.Users[0]
				other.ID = "other"
				config.Users = append(config.Users, other)
			case "empty client ID":
				config.OIDC = &OIDC{Issuer: "https://provider.example"}
			}
			writeConfig(t, path, config)
			if _, err := Load(path, root); err == nil {
				t.Fatal("invalid configuration accepted")
			}
		})
	}
}

func TestAuthenticationConfigIsolation(t *testing.T) {
	path, root, config, _ := testConfig(t)
	embedded := filepath.Join(root, "accounts.json")
	writeConfig(t, embedded, config)
	if _, err := Load(embedded, root); err == nil {
		t.Fatal("authentication file allowed inside project")
	}
	writeConfig(t, path, config)
	if runtime.GOOS != "windows" {
		if err := os.Chmod(path, 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(path, root); err == nil {
			t.Fatal("publicly readable authentication file accepted")
		}
		if err := os.Chmod(path, 0o600); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(filepath.Dir(path), "link.json")
		if err := os.Symlink(path, link); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(link, root); err == nil {
			t.Fatal("symlinked authentication file accepted")
		}
	}
	if err := os.WriteFile(path, []byte(`{"unknown":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path, root); err == nil {
		t.Fatal("unknown configuration field accepted")
	}
	writeConfig(t, path, config)
	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.WriteString("{}"); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path, root); err == nil {
		t.Fatal("trailing JSON accepted")
	}
}

func TestAuthenticationConfigUsesActualPathThroughSymlinkParent(t *testing.T) {
	path, root, config, _ := testConfig(t)
	parent := filepath.Dir(path)
	child := filepath.Join(root, "child")
	if err := os.Mkdir(child, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(parent, "link")
	if err := os.Symlink(child, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	writeConfig(t, path, config)
	writeConfig(t, filepath.Join(root, "accounts.json"), config)
	ambiguous := link + string(os.PathSeparator) + ".." + string(os.PathSeparator) + "accounts.json"
	if _, err := Load(ambiguous, root); err == nil || !strings.Contains(err.Error(), "outside the project") {
		t.Fatalf("authentication file inside the project was not rejected: %v", err)
	}
}

func TestAuthenticationConfigDoesNotLoadCleanedPath(t *testing.T) {
	path, root, config, _ := testConfig(t)
	parent := filepath.Dir(path)
	other := t.TempDir()
	if err := os.Mkdir(filepath.Join(other, "child"), 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(parent, "link")
	if err := os.Symlink(filepath.Join(other, "child"), link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	writeConfig(t, path, config)
	config.Users[0].ID = "actual-editor"
	writeConfig(t, filepath.Join(other, "accounts.json"), config)
	ambiguous := link + string(os.PathSeparator) + ".." + string(os.PathSeparator) + "accounts.json"
	loaded, err := Load(ambiguous, root)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Users[0].ID != "actual-editor" {
		t.Fatalf("loaded the wrong authentication file: %q", loaded.Users[0].ID)
	}
}

func TestGeneratedPasswordInteroperability(t *testing.T) {
	password, hash, err := GeneratePassword()
	if err != nil {
		t.Fatal(err)
	}
	if err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)); err != nil {
		t.Fatalf("generated credentials do not match: %v", err)
	}
}
