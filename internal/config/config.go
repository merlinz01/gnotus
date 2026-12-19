// Package config loads the application settings from GNOTUS_* environment
// variables, a .env file and an optional secrets directory.
package config

import (
	"bufio"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Settings are the application settings. The env tag is the setting's name
// without the GNOTUS_ prefix.
type Settings struct {
	// Database
	DBURL string `env:"DB_URL"`

	// Logging: CRITICAL, ERROR, WARNING, INFO or DEBUG
	LogLevel string `env:"LOG_LEVEL"`

	// Site URL, without a trailing slash
	BaseURL string `env:"BASE_URL"`

	// Address to listen on
	ListenAddr string `env:"LISTEN_ADDR"`

	// Whether to take the client address from the X-Forwarded-For header.
	// Only set this when running behind a reverse proxy that sets the header,
	// as clients could otherwise send any address in it.
	TrustProxyHeaders bool `env:"TRUST_PROXY_HEADERS"`

	// CORS
	CORSOrigins []string `env:"CORS_ORIGINS"`

	// Sites allowed to embed the document pages in a frame,
	// as CSP sources like "https://example.com" or "https://*.example.com"
	FrameAncestors []string `env:"FRAME_ANCESTORS"`

	// Session
	SessionSecretKey string `env:"SESSION_SECRET_KEY"`
	SessionCookie    string `env:"SESSION_COOKIE"`
	SessionMaxAge    int    `env:"SESSION_MAX_AGE"`
	SessionSameSite  string `env:"SESSION_SAME_SITE"`
	SessionHTTPSOnly bool   `env:"SESSION_HTTPS_ONLY"`

	// CSRF
	CSRFSecretKey      string `env:"CSRF_SECRET_KEY"`
	CSRFCookieDomain   string `env:"CSRF_COOKIE_DOMAIN"`
	CSRFCookieSameSite string `env:"CSRF_COOKIE_SAMESITE"`

	// Rate limiting of API requests that change data, per client IP address.
	// Set RateLimitRequests to 0 to disable it.
	RateLimitRequests int `env:"RATE_LIMIT_REQUESTS"`
	RateLimitWindow   int `env:"RATE_LIMIT_WINDOW"` // seconds

	// Indexing
	DisableSearch bool `env:"DISABLE_SEARCH"`

	// Single sign-on with OpenID Connect, enabled by setting the issuer.
	// Existing users log in with it when the username claim matches their username.
	OIDCIssuer        string `env:"OIDC_ISSUER"`
	OIDCClientID      string `env:"OIDC_CLIENT_ID"`
	OIDCClientSecret  string `env:"OIDC_CLIENT_SECRET"`
	OIDCName          string `env:"OIDC_NAME"` // Shown on the login button
	OIDCUsernameClaim string `env:"OIDC_USERNAME_CLAIM"`

	// Uploads
	UploadsDir                      string   `env:"UPLOADS_DIR"`
	MaxUploadSize                   int64    `env:"MAX_UPLOAD_SIZE"`
	MaxUploadFilenameLength         int      `env:"MAX_UPLOAD_FILENAME_LENGTH"`
	AllowedUploadFilenameExtensions []string `env:"ALLOWED_UPLOAD_FILENAME_EXTENSIONS"`

	// Icon uploads
	AllowedIconExtensions []string `env:"ALLOWED_ICON_EXTENSIONS"`
	MaxIconSize           int64    `env:"MAX_ICON_SIZE"`

	// When started as root, give this user the database and uploads, then
	// switch to it. The Docker image sets it to gnotus.
	RunAsUser string `env:"RUN_AS_USER"`

	// Development: serve the templates and static files from this directory
	// (the repository root) instead of the embedded copies, reloading changes
	DevDir string `env:"DEV_DIR"`
}

// Defaults returns the default settings, with random secret keys.
func Defaults() *Settings {
	return &Settings{
		DBURL:                   "sqlite://./gnotus.db",
		LogLevel:                "INFO",
		BaseURL:                 "http://localhost",
		ListenAddr:              ":8080",
		TrustProxyHeaders:       false,
		CORSOrigins:             []string{},
		FrameAncestors:          []string{},
		SessionSecretKey:        randomKey(),
		SessionCookie:           "__Secure-session",
		SessionMaxAge:           60 * 60 * 24 * 7, // 7 days
		SessionSameSite:         "strict",
		SessionHTTPSOnly:        true,
		CSRFSecretKey:           randomKey(),
		CSRFCookieSameSite:      "strict",
		RateLimitRequests:       60,
		RateLimitWindow:         60,
		OIDCName:                "SSO",
		OIDCUsernameClaim:       "preferred_username",
		UploadsDir:              "./uploads",
		MaxUploadSize:           10 * 1024 * 1024, // 10 MB
		MaxUploadFilenameLength: 64,
		AllowedUploadFilenameExtensions: []string{
			"jpg", "jpeg", "png", "gif", "bmp", "webp", "mp4", "pdf", "txt",
		},
		AllowedIconExtensions: []string{"svg", "png", "jpg", "jpeg", "ico", "webp", "gif"},
		MaxIconSize:           512 * 1024, // 512 KB
	}
}

func randomKey() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

const prefix = "GNOTUS_"

// Load reads the settings from the environment, the .env file in the
// working directory and the directories in GNOTUS_SECRETS_DIR.
// Environment variables take precedence over the .env file, which takes
// precedence over the secrets.
func Load() (*Settings, error) {
	values := map[string]string{}
	if dirs := os.Getenv(prefix + "SECRETS_DIR"); dirs != "" {
		for _, dir := range filepath.SplitList(dirs) {
			if err := readSecretsDir(dir, values); err != nil {
				return nil, err
			}
		}
	}
	if err := readDotEnv(".env", values); err != nil {
		return nil, err
	}
	for _, kv := range os.Environ() {
		name, value, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(strings.ToUpper(name), prefix) {
			values[strings.ToUpper(name)] = value
		}
	}
	if _, ok := values[prefix+"CONFIG_FILE"]; ok {
		slog.Warn("Config files are no longer supported, so GNOTUS_CONFIG_FILE is ignored. " +
			"Set the settings as GNOTUS_* environment variables instead.")
	}
	for name := range values {
		if strings.HasPrefix(name, prefix+"MEILISEARCH_") {
			slog.Warn("Meilisearch is no longer used, as the documents are indexed in the database, so " +
				name + " is ignored. The Meilisearch service and its data can be removed.")
		}
	}
	s := Defaults()
	if err := s.apply(values); err != nil {
		return nil, err
	}
	return s, nil
}

func readSecretsDir(dir string, values map[string]string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("reading secrets directory: %w", err)
	}
	for _, entry := range entries {
		name := strings.ToUpper(entry.Name())
		if entry.IsDir() || !strings.HasPrefix(name, prefix) {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			return fmt.Errorf("reading secret: %w", err)
		}
		values[name] = strings.TrimSpace(string(data))
	}
	return nil
}

func readDotEnv(path string, values map[string]string) error {
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return err
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		name, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		name = strings.ToUpper(strings.TrimSpace(name))
		if !strings.HasPrefix(name, prefix) {
			continue
		}
		value = strings.TrimSpace(value)
		if len(value) >= 2 && (value[0] == '"' || value[0] == '\'') && value[len(value)-1] == value[0] {
			value = value[1 : len(value)-1]
		} else if i := strings.Index(value, " #"); i >= 0 {
			value = strings.TrimSpace(value[:i])
		}
		values[name] = value
	}
	return scanner.Err()
}

// apply sets the settings from the GNOTUS_* values, then validates them.
func (s *Settings) apply(values map[string]string) error {
	v := reflect.ValueOf(s).Elem()
	t := v.Type()
	for i := range t.NumField() {
		name := prefix + t.Field(i).Tag.Get("env")
		raw, ok := values[name]
		if !ok {
			continue
		}
		field := v.Field(i)
		switch field.Kind() {
		case reflect.String:
			field.SetString(raw)
		case reflect.Bool:
			b, err := ParseBool(raw)
			if err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
			field.SetBool(b)
		case reflect.Int, reflect.Int64:
			n, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
			if err != nil {
				return fmt.Errorf("%s: invalid integer %q", name, raw)
			}
			field.SetInt(n)
		case reflect.Slice:
			var list []string
			if err := json.Unmarshal([]byte(raw), &list); err != nil {
				return fmt.Errorf("%s: must be a JSON list of strings like [\"a\", \"b\"]", name)
			}
			field.Set(reflect.ValueOf(list))
		}
	}
	return s.Validate()
}

// ParseBool parses a boolean setting: 1, true, t, yes, y or on, or 0, false, f, no, n or off.
func ParseBool(raw string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "t", "yes", "y", "on":
		return true, nil
	case "0", "false", "f", "no", "n", "off":
		return false, nil
	}
	return false, fmt.Errorf("invalid boolean %q", raw)
}

var frameAncestorRE = regexp.MustCompile(`^[^\s;,'"]+$`)

// minSecretKeyLength is the shortest secret key allowed, so that a key left
// empty by mistake, as by an unset variable in compose.yml, can't be used to
// sign sessions anyone could forge.
const minSecretKeyLength = 16

// Validate checks the settings and normalizes the base URL.
func (s *Settings) Validate() error {
	if !slices.Contains([]string{"CRITICAL", "ERROR", "WARNING", "INFO", "DEBUG"}, s.LogLevel) {
		return fmt.Errorf("invalid log level %q", s.LogLevel)
	}
	for _, v := range []struct{ name, value string }{
		{"SESSION_SAME_SITE", s.SessionSameSite},
		{"CSRF_COOKIE_SAMESITE", s.CSRFCookieSameSite},
	} {
		if !slices.Contains([]string{"lax", "strict", "none"}, v.value) {
			return fmt.Errorf("%s%s: must be lax, strict or none", prefix, v.name)
		}
	}
	for _, v := range []struct{ name, value string }{
		{"SESSION_SECRET_KEY", s.SessionSecretKey},
		{"CSRF_SECRET_KEY", s.CSRFSecretKey},
	} {
		if len(v.value) < minSecretKeyLength {
			return fmt.Errorf("%s%s: must be at least %d characters; "+
				"leave it unset to use a random key", prefix, v.name, minSecretKeyLength)
		}
	}
	// Keep the sources from breaking out of the CSP directive
	for _, source := range s.FrameAncestors {
		if !frameAncestorRE.MatchString(source) {
			return fmt.Errorf("invalid frame ancestor: %q", source)
		}
	}
	if err := s.validateOIDC(); err != nil {
		return err
	}
	s.BaseURL = strings.TrimRight(s.BaseURL, "/")
	return nil
}

// OIDCEnabled reports whether single sign-on with OpenID Connect is set up.
func (s *Settings) OIDCEnabled() bool { return s.OIDCIssuer != "" }

func (s *Settings) validateOIDC() error {
	if !s.OIDCEnabled() {
		return nil
	}
	u, err := url.Parse(s.OIDCIssuer)
	if err != nil || u.Host == "" {
		return fmt.Errorf("%sOIDC_ISSUER: must be a URL like https://auth.example.com", prefix)
	}
	// Plain HTTP would let anyone on the network change the provider's keys
	if u.Scheme != "https" && (u.Scheme != "http" || !isLoopback(u.Hostname())) {
		return fmt.Errorf("%sOIDC_ISSUER: must be an https:// URL", prefix)
	}
	if s.OIDCClientID == "" {
		return fmt.Errorf("%sOIDC_CLIENT_ID: must be set when %sOIDC_ISSUER is", prefix, prefix)
	}
	if strings.TrimSpace(s.OIDCName) == "" {
		return fmt.Errorf("%sOIDC_NAME: must not be empty", prefix)
	}
	if s.OIDCUsernameClaim == "" {
		return fmt.Errorf("%sOIDC_USERNAME_CLAIM: must not be empty", prefix)
	}
	return nil
}

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// SQLitePath gets the database file path from the database URL, like
// sqlite://./gnotus.db, sqlite:/data/gnotus.db or sqlite://:memory:.
func (s *Settings) SQLitePath() (string, error) {
	rest, ok := strings.CutPrefix(s.DBURL, "sqlite:")
	if !ok {
		return "", fmt.Errorf("unsupported database URL %q: only sqlite: URLs are supported", s.DBURL)
	}
	rest = strings.TrimPrefix(rest, "//")
	if rest == "" {
		return "", fmt.Errorf("database URL %q has no path", s.DBURL)
	}
	return rest, nil
}

// SlogLevel gets the log level for log/slog.
func (s *Settings) SlogLevel() slog.Level {
	switch s.LogLevel {
	case "CRITICAL", "ERROR":
		return slog.LevelError
	case "WARNING":
		return slog.LevelWarn
	case "DEBUG":
		return slog.LevelDebug
	}
	return slog.LevelInfo
}
