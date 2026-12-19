package server

import (
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/merlinz01/gnotus/internal/store"
)

// Hex colors with 3, 4, 6 or 8 digits
var hexColorRE = regexp.MustCompile(`^#(?:[0-9a-fA-F]{3,4}|[0-9a-fA-F]{6}|[0-9a-fA-F]{8})$`)

// color gets an optional hex color field.
func (f *fields) color(name string) *string {
	s := f.OptString(name, 0, 0)
	if s != nil && !hexColorRE.MatchString(*s) {
		f.p.add(name, "must be a hex color like #4A90E2")
		return nil
	}
	return s
}

// updateConfig updates the site configuration.
func (s *Server) updateConfig(w http.ResponseWriter, r *http.Request) error {
	user, err := s.loggedInUser(w, r)
	if err != nil {
		return err
	}
	p := &params{}
	body := readJSONLimit(r, p, maxConfigJSONBody)
	values := map[string]*string{
		"site_name":            body.OptString("site_name", 1, 100),
		"custom_css":           body.OptString("custom_css", 0, customCSSMaxLength),
		"primary_color":        body.color("primary_color"),
		"secondary_color":      body.color("secondary_color"),
		"primary_color_dark":   body.color("primary_color_dark"),
		"secondary_color_dark": body.color("secondary_color_dark"),
	}
	llmsTxt := body.OptBool("llms_txt")
	if err := p.err(); err != nil {
		return err
	}
	if !user.IsAdmin() {
		return errorf(http.StatusForbidden, "Only admins can update site configuration")
	}
	for _, key := range siteConfigKeys {
		if v := values[key]; v != nil {
			if err := s.db.SetSetting(r.Context(), key, *v); err != nil {
				return err
			}
		}
	}
	if llmsTxt != nil {
		if err := s.db.SetSetting(r.Context(), "llms_txt", *llmsTxt); err != nil {
			return err
		}
	}
	config, err := s.loadSiteConfig(r.Context())
	if err != nil {
		return err
	}
	slog.Info("Site configuration updated", "user", user.Username)
	writeJSON(w, http.StatusOK, config)
	return nil
}

const (
	customCSSPath      = "/_custom.css"
	customCSSMaxLength = 100_000
	// Room for the custom CSS, with its characters escaped in JSON
	maxConfigJSONBody = 512 << 10
)

// customCSS sends the custom CSS. With the current version in the URL,
// browsers cache it until it changes.
func (s *Server) customCSS(w http.ResponseWriter, r *http.Request) error {
	config, err := s.loadSiteConfig(r.Context())
	if err != nil {
		return err
	}
	h := w.Header()
	version := customCSSVersion(config.CustomCSS)
	if r.URL.Query().Get("v") == version {
		h.Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		h.Set("Cache-Control", "no-cache")
	}
	serveBytes(w, r, []byte(config.CustomCSS), "text/css; charset=utf-8")
	return nil
}

// getIcon sends the site icon: the custom icon if there is one, otherwise the default.
func (s *Server) getIcon(w http.ResponseWriter, r *http.Request) error {
	upload, err := s.siteIcon(r.Context())
	if err != nil {
		return err
	}
	// Without this, browsers cache the icon heuristically and keep showing
	// the old one after it is changed, until a hard reload
	w.Header().Set("Cache-Control", "no-cache")
	if upload == nil {
		serveBytes(w, r, s.defaultIcon, "image/svg+xml")
		return nil
	}
	return s.serveFile(w, r, filepath.Join(s.settings.UploadsDir, upload.StoragePath), upload.ContentType, "", "")
}

// removeOldIcon deletes the upload of an icon that's been replaced or removed.
// The icon has already been changed, so failing to delete it is only logged.
func (s *Server) removeOldIcon(r *http.Request, upload *store.Upload) {
	if upload == nil {
		return
	}
	if err := s.removeUpload(r, upload); err != nil {
		slog.Error("Deleting the old site icon failed", "id", upload.ID, "error", err)
	}
}

// uploadIcon replaces the site icon.
func (s *Server) uploadIcon(w http.ResponseWriter, r *http.Request) error {
	user, err := s.loggedInUser(w, r)
	if err != nil {
		return err
	}
	tooLarge := errorf(http.StatusBadRequest, "Icon size exceeds maximum of %dKB", s.settings.MaxIconSize/1024)
	if err := parseMultipart(w, r, s.settings.MaxIconSize+1<<20, tooLarge); err != nil {
		return err
	}
	defer removeFormFiles(r)
	p := &params{}
	file := formFields(r, p).formFile(r, "file")
	if err := p.err(); err != nil {
		return err
	}
	if !user.IsAdmin() {
		return errorf(http.StatusForbidden, "Only admins can upload site icon")
	}
	name := file.Filename
	if name == "" {
		name = "icon"
	}
	name = sanitizeFilename(name)
	extension := ""
	if i := strings.LastIndex(name, "."); i >= 0 {
		extension = strings.ToLower(name[i+1:])
	}
	if !slices.Contains(s.settings.AllowedIconExtensions, extension) {
		return errorf(http.StatusBadRequest, "File extension '%s' is not allowed. Allowed: %s",
			extension, strings.Join(s.settings.AllowedIconExtensions, ", "))
	}
	// The type comes from the extension, as the client's type isn't checked
	contentType := guessMediaType(name)
	if !strings.HasPrefix(contentType, "image/") {
		return errorf(http.StatusBadRequest, "File must be an image")
	}
	if file.Size > s.settings.MaxIconSize {
		return tooLarge
	}
	oldIcon, err := s.siteIcon(r.Context())
	if err != nil {
		return err
	}
	storagePath := generateStoragePath(extension)
	size, err := s.saveUploadedFile(file, storagePath, s.settings.MaxIconSize, tooLarge)
	if err != nil {
		return err
	}
	upload := &store.Upload{
		Filename:    "site-icon." + extension,
		ContentType: contentType,
		Size:        size,
		Public:      true,
		StoragePath: storagePath,
		CreatedByID: &user.ID,
	}
	if err := s.db.CreateUpload(r.Context(), upload); err != nil {
		os.Remove(filepath.Join(s.settings.UploadsDir, storagePath))
		return err
	}
	if err := s.db.SetSetting(r.Context(), "site_icon_upload_id", upload.ID); err != nil {
		// Keep the old icon
		if removeErr := s.removeUpload(r, upload); removeErr != nil {
			slog.Error("Deleting the new site icon failed", "id", upload.ID, "error", removeErr)
		}
		return err
	}
	// Only once the new icon is in place, so a failure leaves the old one
	s.removeOldIcon(r, oldIcon)
	slog.Info("Site icon uploaded", "user", user.Username)
	writeJSON(w, http.StatusCreated, map[string]any{
		"id": upload.ID, "content_type": upload.ContentType, "size": upload.Size,
	})
	return nil
}

// deleteIcon removes the custom site icon, reverting to the default.
func (s *Server) deleteIcon(w http.ResponseWriter, r *http.Request) error {
	user, err := s.loggedInUser(w, r)
	if err != nil {
		return err
	}
	if !user.IsAdmin() {
		return errorf(http.StatusForbidden, "Only admins can delete site icon")
	}
	oldIcon, err := s.siteIcon(r.Context())
	if err != nil {
		return err
	}
	if err := s.db.DeleteSetting(r.Context(), "site_icon_upload_id"); err != nil {
		return err
	}
	s.removeOldIcon(r, oldIcon)
	slog.Info("Site icon removed", "user", user.Username)
	w.WriteHeader(http.StatusNoContent)
	return nil
}
