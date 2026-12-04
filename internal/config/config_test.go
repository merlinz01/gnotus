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
	if s.MeilisearchAPIKey != "changeme" {
		t.Fatalf("MeilisearchAPIKey is %q", s.MeilisearchAPIKey)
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
