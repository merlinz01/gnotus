package config

import (
	"os"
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
