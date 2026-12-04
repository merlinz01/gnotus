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

// pyRepr quotes a string like Python's repr().
func pyRepr(s string) string {
	q := "'"
	if strings.Contains(s, "'") && !strings.Contains(s, `"`) {
		q = `"`
	}
	r := strings.NewReplacer(`\`, `\\`, "\n", `\n`, "\r", `\r`, "\t", `\t`, q, `\`+q)
	return q + r.Replace(s) + q
}

// color gets an optional hex color field.
func (f *fields) color(name string) *string {
	s := f.OptString(name, 0, 0)
	if s != nil && !hexColorRE.MatchString(*s) {
		f.p.add("color", f.loc(name), pyRepr(*s)+" is not a hex color such as #4A90E2", *s,
			map[string]any{"value": pyRepr(*s)})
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
	body := readJSON(r, p)
	values := map[string]*string{
		"site_name":            body.OptString("site_name", 0, 0),
		"primary_color":        body.color("primary_color"),
		"secondary_color":      body.color("secondary_color"),
		"primary_color_dark":   body.color("primary_color_dark"),
		"secondary_color_dark": body.color("secondary_color_dark"),
	}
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
	config, err := s.loadSiteConfig(r.Context())
	if err != nil {
		return err
	}
	slog.Info("Site configuration updated", "user", user.Username)
	writeJSON(w, http.StatusOK, config)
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

// deleteCustomIcon deletes the custom icon's upload if there is one.
func (s *Server) deleteCustomIcon(r *http.Request) error {
	upload, err := s.siteIcon(r.Context())
	if err != nil || upload == nil {
		return err
	}
	return s.removeUpload(r, upload)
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
	contentType := file.Header.Get("Content-Type")
	if !strings.HasPrefix(contentType, "image/") {
		return errorf(http.StatusBadRequest, "File must be an image")
	}
	if file.Size > s.settings.MaxIconSize {
		return tooLarge
	}
	storagePath := generateStoragePath(extension)
	size, err := s.saveUploadedFile(file, storagePath, s.settings.MaxIconSize, tooLarge)
	if err != nil {
		return err
	}
	// Replace the old icon once the new one is saved
	if err := s.deleteCustomIcon(r); err != nil {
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
		return err
	}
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
	if err := s.deleteCustomIcon(r); err != nil {
		return err
	}
	if err := s.db.DeleteSetting(r.Context(), "site_icon_upload_id"); err != nil {
		return err
	}
	slog.Info("Site icon removed", "user", user.Username)
	w.WriteHeader(http.StatusNoContent)
	return nil
}
