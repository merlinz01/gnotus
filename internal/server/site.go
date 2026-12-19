package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"html/template"
	"regexp"
	"strings"

	"github.com/merlinz01/gnotus/internal/store"
)

// siteConfig is the site configuration that admins can change.
type siteConfig struct {
	SiteName           string `json:"site_name"`
	PrimaryColor       string `json:"primary_color"`
	SecondaryColor     string `json:"secondary_color"`
	PrimaryColorDark   string `json:"primary_color_dark"`
	SecondaryColorDark string `json:"secondary_color_dark"`
	SiteIconUploadID   *int64 `json:"site_icon_upload_id"`
	// CSS added to every page after the built-in styles
	CustomCSS string `json:"custom_css"`
	// Whether /llms.txt and /llms-full.txt describe the public documents for LLMs
	LLMsTxt bool `json:"llms_txt"`
}

// siteConfigKeys are the setting keys of the site configuration.
var siteConfigKeys = []string{
	"site_name", "primary_color", "secondary_color", "primary_color_dark",
	"secondary_color_dark", "site_icon_upload_id", "custom_css",
	"llms_txt",
}

// loadSiteConfig gets the site configuration, with defaults for the settings that aren't set.
func (s *Server) loadSiteConfig(ctx context.Context) (*siteConfig, error) {
	config := &siteConfig{
		SiteName:           "Gnotus",
		PrimaryColor:       "#4A90E2",
		SecondaryColor:     "#50E3C2",
		PrimaryColorDark:   "#4A90E2",
		SecondaryColorDark: "#50E3C2",
	}
	values, err := s.db.Settings(ctx)
	if err != nil {
		return nil, err
	}
	targets := map[string]any{
		"site_name":            &config.SiteName,
		"primary_color":        &config.PrimaryColor,
		"secondary_color":      &config.SecondaryColor,
		"primary_color_dark":   &config.PrimaryColorDark,
		"secondary_color_dark": &config.SecondaryColorDark,
		"site_icon_upload_id":  &config.SiteIconUploadID,
		"custom_css":           &config.CustomCSS,
		"llms_txt":             &config.LLMsTxt,
	}
	for _, key := range siteConfigKeys {
		if raw, ok := values[key]; ok {
			// Ignore values of the wrong type, keeping the default
			_ = json.Unmarshal(raw, targets[key])
		}
	}
	return config, nil
}

// Characters allowed in color values, so they can't break out of the declaration
var colorValueRE = regexp.MustCompile(`^[#\w\s(),.%/+-]+$`)

// themeStyle gets the CSS custom properties set from the site configuration.
func themeStyle(c *siteConfig) template.CSS {
	var decls []string
	for _, p := range []struct{ value, property string }{
		{c.PrimaryColor, "--gnotus-primary"},
		{c.SecondaryColor, "--gnotus-secondary"},
		{c.PrimaryColorDark, "--gnotus-primary-dark"},
		{c.SecondaryColorDark, "--gnotus-secondary-dark"},
	} {
		if colorValueRE.MatchString(p.value) {
			decls = append(decls, p.property+": "+p.value)
		}
	}
	return template.CSS(strings.Join(decls, "; "))
}

// siteIcon gets the custom site icon's upload, or nil to use the default icon.
func (s *Server) siteIcon(ctx context.Context) (*store.Upload, error) {
	var id *int64
	if _, err := s.db.GetSetting(ctx, "site_icon_upload_id", &id); err != nil || id == nil {
		return nil, nil
	}
	upload, err := s.db.UploadByID(ctx, *id)
	if err == store.ErrNotFound {
		// The custom icon may have been deleted
		return nil, nil
	}
	return upload, err
}

// customCSSURL gets the URL of the custom CSS, with its version so browsers
// can cache it, or "" if there's none.
func customCSSURL(c *siteConfig) string {
	if c.CustomCSS == "" {
		return ""
	}
	return customCSSPath + "?v=" + customCSSVersion(c.CustomCSS)
}

func customCSSVersion(css string) string {
	sum := sha256.Sum256([]byte(css))
	return hex.EncodeToString(sum[:])[:12]
}
