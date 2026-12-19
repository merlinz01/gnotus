package config

import (
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// configIsolate runs the test in an empty working directory, without a
// .env file, and without GNOTUS_* environment variables.
func configIsolate(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(strings.ToUpper(name), prefix) {
			// Setenv restores the variable after the test
			t.Setenv(name, "")
			os.Unsetenv(name)
		}
	}
}

// Sanity check to ensure settings can be loaded.
func TestLoadSettings(t *testing.T) {
	configIsolate(t)
	s, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if s.RateLimitRequests != 60 {
		t.Fatalf("RateLimitRequests is %d", s.RateLimitRequests)
	}
}

// Test that settings can be overridden by environment variables.
func TestSettingsFromEnvironment(t *testing.T) {
	configIsolate(t)
	t.Setenv("GNOTUS_LOG_LEVEL", "DEBUG")
	t.Setenv("GNOTUS_ALLOWED_UPLOAD_FILENAME_EXTENSIONS", `["png", "pdf"]`)
	s, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if s.LogLevel != "DEBUG" {
		t.Fatalf("LogLevel is %q", s.LogLevel)
	}
	if !slices.Equal(s.AllowedUploadFilenameExtensions, []string{"png", "pdf"}) {
		t.Fatalf("AllowedUploadFilenameExtensions is %q", s.AllowedUploadFilenameExtensions)
	}
}

// Test that empty or short secret keys are refused, as an unset variable in
// compose.yml gives an empty one.
func TestShortSecretKeys(t *testing.T) {
	for _, name := range []string{"GNOTUS_SESSION_SECRET_KEY", "GNOTUS_CSRF_SECRET_KEY"} {
		for _, key := range []string{"", "short"} {
			configIsolate(t)
			t.Setenv(name, key)
			if _, err := Load(); err == nil {
				t.Fatalf("%s=%q was accepted", name, key)
			}
		}
		configIsolate(t)
		t.Setenv(name, "a-long-enough-secret-key")
		if _, err := Load(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
}

func TestOIDCSettings(t *testing.T) {
	for _, tc := range []struct {
		issuer, clientID string
		ok               bool
	}{
		{"https://auth.example.com", "id", true},
		{"http://localhost:9000", "id", true},
		{"http://127.0.0.1:9000", "id", true},
		{"http://auth.example.com", "id", false},
		{"auth.example.com", "id", false},
		{"https://auth.example.com", "", false},
	} {
		s := Defaults()
		s.OIDCIssuer, s.OIDCClientID = tc.issuer, tc.clientID
		if err := s.Validate(); (err == nil) != tc.ok {
			t.Errorf("%q, %q: %v", tc.issuer, tc.clientID, err)
		}
	}
}

func TestDotEnv(t *testing.T) {
	configIsolate(t)
	env := strings.Join([]string{
		"# A comment",
		"",
		"GNOTUS_LOG_LEVEL=WARNING # a comment after the value",
		"export GNOTUS_OIDC_NAME = \"Company SSO # not a comment\"",
		"gnotus_session_cookie='lower_case'",
		"GNOTUS_UPLOADS_DIR=/data/uploads#not-a-comment",
		"GNOTUS_DB_URL",
		"OTHER_SETTING=ignored",
	}, "\n")
	if err := os.WriteFile(".env", []byte(env), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ name, got, want string }{
		{"LogLevel", s.LogLevel, "WARNING"},
		{"OIDCName", s.OIDCName, "Company SSO # not a comment"},
		{"SessionCookie", s.SessionCookie, "lower_case"},
		{"UploadsDir", s.UploadsDir, "/data/uploads#not-a-comment"},
		{"DBURL", s.DBURL, Defaults().DBURL},
	} {
		if c.got != c.want {
			t.Errorf("%s is %q, want %q", c.name, c.got, c.want)
		}
	}
}

func TestSecretsDir(t *testing.T) {
	configIsolate(t)
	dir1, dir2 := t.TempDir(), t.TempDir()
	write := func(dir, name, value string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(value), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(dir1, "GNOTUS_SESSION_SECRET_KEY", "a-session-secret-key\n")
	write(dir1, "gnotus_oidc_client_secret", "from-secrets")
	write(dir1, "GNOTUS_OIDC_NAME", "from-dir1")
	write(dir2, "GNOTUS_OIDC_NAME", "from-dir2")
	write(dir1, "OTHER_SECRET", "ignored")
	if err := os.Mkdir(filepath.Join(dir1, "GNOTUS_DIR"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GNOTUS_SECRETS_DIR", dir1+string(filepath.ListSeparator)+dir2)
	s, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	// Trimmed, case-insensitive, and later directories win
	if s.SessionSecretKey != "a-session-secret-key" || s.OIDCClientSecret != "from-secrets" ||
		s.OIDCName != "from-dir2" {
		t.Errorf("%q, %q, %q", s.SessionSecretKey, s.OIDCClientSecret, s.OIDCName)
	}

	t.Setenv("GNOTUS_SECRETS_DIR", filepath.Join(dir1, "missing"))
	if _, err := Load(); err == nil {
		t.Error("a missing secrets directory was accepted")
	}
}

// Test that environment variables win over the .env file, which wins over secrets.
func TestSettingsPrecedence(t *testing.T) {
	configIsolate(t)
	secrets := t.TempDir()
	for _, name := range []string{"GNOTUS_OIDC_NAME", "GNOTUS_SESSION_COOKIE", "GNOTUS_UPLOADS_DIR"} {
		if err := os.WriteFile(filepath.Join(secrets, name), []byte("secret"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("GNOTUS_SECRETS_DIR", secrets)
	if err := os.WriteFile(".env", []byte("GNOTUS_OIDC_NAME=dotenv\nGNOTUS_SESSION_COOKIE=dotenv\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GNOTUS_OIDC_NAME", "environment")
	s, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if s.OIDCName != "environment" || s.SessionCookie != "dotenv" || s.UploadsDir != "secret" {
		t.Errorf("%q, %q, %q", s.OIDCName, s.SessionCookie, s.UploadsDir)
	}
}

func TestInvalidSettings(t *testing.T) {
	for name, value := range map[string]string{
		"GNOTUS_DISABLE_SEARCH":      "maybe",
		"GNOTUS_RATE_LIMIT_REQUESTS": "lots",
		"GNOTUS_CORS_ORIGINS":        "https://example.com",
		"GNOTUS_LOG_LEVEL":           "VERBOSE",
		"GNOTUS_SESSION_SAME_SITE":   "sometimes",
	} {
		configIsolate(t)
		t.Setenv(name, value)
		if _, err := Load(); err == nil || !strings.Contains(err.Error(), strings.TrimPrefix(name, prefix)) &&
			!strings.Contains(err.Error(), value) {
			t.Errorf("%s=%q: %v", name, value, err)
		}
	}
}

func TestParseBool(t *testing.T) {
	for _, raw := range []string{"1", "true", "T", "Yes", "y", " on "} {
		if b, err := ParseBool(raw); err != nil || !b {
			t.Errorf("%q: %v, %v", raw, b, err)
		}
	}
	for _, raw := range []string{"0", "FALSE", "f", "no", "N", "off"} {
		if b, err := ParseBool(raw); err != nil || b {
			t.Errorf("%q: %v, %v", raw, b, err)
		}
	}
	for _, raw := range []string{"", "2", "enabled"} {
		if _, err := ParseBool(raw); err == nil {
			t.Errorf("%q was accepted", raw)
		}
	}
}

func TestSlogLevel(t *testing.T) {
	for level, want := range map[string]slog.Level{
		"CRITICAL": slog.LevelError, "ERROR": slog.LevelError, "WARNING": slog.LevelWarn,
		"INFO": slog.LevelInfo, "DEBUG": slog.LevelDebug,
	} {
		if got := (&Settings{LogLevel: level}).SlogLevel(); got != want {
			t.Errorf("%s: %v", level, got)
		}
	}
}

func TestSQLitePath(t *testing.T) {
	for url, want := range map[string]string{
		"sqlite://./gnotus.db":   "./gnotus.db",
		"sqlite:/data/gnotus.db": "/data/gnotus.db",
		"sqlite:///data/x.db":    "/data/x.db",
		"sqlite://:memory:":      ":memory:",
		"sqlite://":              "",
		"postgres://db/gnotus":   "",
	} {
		got, err := (&Settings{DBURL: url}).SQLitePath()
		if got != want || (err == nil) != (want != "") {
			t.Errorf("%s: %q, %v", url, got, err)
		}
	}
}
