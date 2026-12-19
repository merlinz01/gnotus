package server

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"html/template"
	"io/fs"
	"net/http"
	"path"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	// Query parameter that selects the partial rendering of a page
	partialParam = "_partial"
	embedParam   = "embed"
	themeParam   = "theme"
)

// templates are the parsed page templates.
type templates struct {
	// The templates shared by the pages, which other templates include
	base *template.Template
	// Each page's template, which defines its "head_meta" and "main" blocks
	pages map[string]*template.Template
}

func (s *Server) templateFuncs() template.FuncMap {
	return template.FuncMap{
		"icon":            icon,
		"static_url":      s.staticURL,
		"safe":            func(s string) template.HTML { return template.HTML(s) },
		"isoformat":       isoformat,
		"format_date":     formatDate,
		"format_datetime": formatDateTime,
		"format_size":     formatSize,
		"urlencode":       quote,
		"has_prefix":      strings.HasPrefix,
		"add":             func(a, b int) int { return a + b },
		"indent":          func(depth int) string { return strings.Repeat("   ", depth) },
		"eq_id": func(id int64, selected *int64) bool {
			return selected != nil && *selected == id
		},
		"dict": func(kv ...any) (map[string]any, error) {
			if len(kv)%2 != 0 {
				return nil, fmt.Errorf("dict needs pairs of keys and values")
			}
			m := map[string]any{}
			for i := 0; i < len(kv); i += 2 {
				m[fmt.Sprint(kv[i])] = kv[i+1]
			}
			return m, nil
		},
		"sidebar_actions": func() []sidebarAction { return sidebarActions },
	}
}

type sidebarAction struct{ Path, Title string }

var sidebarActions = []sidebarAction{
	{"/_new", "Create new document"},
	{"/_admin", "Administration"},
}

// loadTemplates parses the templates. Files that define a "main" block are
// pages; the others are shared, and named by their path.
func (s *Server) loadTemplates() (*templates, error) {
	base := template.New("").Funcs(s.templateFuncs())
	pageSources := map[string]string{}
	err := fs.WalkDir(s.templatesFS, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || path.Ext(p) != ".html" {
			return err
		}
		data, err := fs.ReadFile(s.templatesFS, p)
		if err != nil {
			return err
		}
		if strings.Contains(string(data), `{{ define "main" -}}`) {
			pageSources[p] = string(data)
			return nil
		}
		_, err = base.New(p).Parse(string(data))
		return err
	})
	if err != nil {
		return nil, err
	}
	t := &templates{base: base, pages: map[string]*template.Template{}}
	for name, src := range pageSources {
		page, err := base.Clone()
		if err != nil {
			return nil, err
		}
		if _, err := page.New(name).Parse(src); err != nil {
			return nil, fmt.Errorf("parsing %s: %w", name, err)
		}
		t.pages[name] = page
	}
	return t, nil
}

// getTemplates gets the templates, reloading them in development.
func (s *Server) getTemplates() (*templates, error) {
	if s.settings.DevDir == "" {
		return s.templates, nil
	}
	return s.loadTemplates()
}

func (s *Server) renderTemplate(name string, data any) (string, error) {
	t, err := s.getTemplates()
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	if err := t.base.ExecuteTemplate(&buf, name, data); err != nil {
		return "", err
	}
	return buf.String(), nil
}

func (s *Server) renderBlock(page, block string, data any) (template.HTML, error) {
	t, err := s.getTemplates()
	if err != nil {
		return "", err
	}
	tmpl, ok := t.pages[page]
	if !ok {
		return "", fmt.Errorf("unknown page template %s", page)
	}
	var buf bytes.Buffer
	if err := tmpl.ExecuteTemplate(&buf, block, data); err != nil {
		return "", err
	}
	return template.HTML(strings.TrimSpace(buf.String())), nil
}

func isPartial(r *http.Request) bool { return r.URL.Query().Get(partialParam) == "1" }

// isEmbed reports whether to show just the page's content, for embedding in other sites.
func isEmbed(r *http.Request) bool { return r.URL.Query().Get(embedParam) == "1" }

// embedColorMode gets the color mode of an embedded page: "light", "dark",
// or "auto" to follow the system setting, which is the default.
func embedColorMode(r *http.Request) string {
	if mode := r.URL.Query().Get(themeParam); mode == "light" || mode == "dark" {
		return mode
	}
	return "auto"
}

// pageResponse renders a page template's head_meta and main blocks into
// either the full page layout, the partial used for client-side navigation,
// or the layout for embedding.
func (s *Server) pageResponse(w http.ResponseWriter, r *http.Request, page string, ctx map[string]any, status int) error {
	embed := isEmbed(r)
	ctx["embed"] = embed
	var err error
	if ctx["head_meta"], err = s.renderBlock(page, "head_meta", ctx); err != nil {
		return err
	}
	if ctx["main"], err = s.renderBlock(page, "main", ctx); err != nil {
		return err
	}
	if embed {
		ctx["color_mode"] = embedColorMode(r)
		content, err := s.renderTemplate("embed.html", ctx)
		if err != nil {
			return err
		}
		htmlResponse(w, r, content, status, false, true)
		return nil
	}
	partialHTML, err := s.renderTemplate("partial.html", ctx)
	if err != nil {
		return err
	}
	if isPartial(r) {
		htmlResponse(w, r, partialHTML, status, true, false)
		return nil
	}
	// Only successful pages are cached by the client
	ctx["partial_etag"] = ""
	if status == http.StatusOK {
		ctx["partial_etag"] = etag(partialHTML)
	}
	content, err := s.renderTemplate("layout.html", ctx)
	if err != nil {
		return err
	}
	htmlResponse(w, r, content, status, false, false)
	return nil
}

func etag(content string) string {
	sum := sha256.Sum256([]byte(content))
	return `"` + hex.EncodeToString(sum[:])[:32] + `"`
}

// etagMatches checks whether the request's If-None-Match header matches the
// ETag. Weak validators and suffixes added by compressing proxies are accepted.
func etagMatches(r *http.Request, etag string) bool {
	header := r.Header.Get("If-None-Match")
	if header == "" {
		return false
	}
	tag := strings.Trim(etag, `"`)
	for candidate := range strings.SplitSeq(header, ",") {
		candidate = strings.Trim(strings.TrimPrefix(strings.TrimSpace(candidate), "W/"), `"`)
		if candidate == "*" || strings.HasPrefix(candidate, tag) {
			return true
		}
	}
	return false
}

// htmlResponse sends HTML that browsers revalidate on every use.
func htmlResponse(w http.ResponseWriter, r *http.Request, content string, status int, partial, embed bool) {
	tag := etag(content)
	h := w.Header()
	h.Set("ETag", tag)
	h.Set("Cache-Control", "private, no-cache")
	if partial {
		h.Set("X-Gnotus-Partial", "1")
	}
	if partial || embed {
		h.Set("X-Robots-Tag", "noindex")
	}
	if status == http.StatusOK && etagMatches(r, tag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Content-Length", fmt.Sprint(len(content)))
	w.WriteHeader(status)
	w.Write([]byte(content))
}

// staticAsset is a file served at /_static/<name>.
type staticAsset struct {
	content   []byte
	mediaType string
	version   string
	loadedAt  time.Time
}

// The static assets, by name, with their media types
var assetTypes = map[string]string{
	"gnotus.css": "text/css; charset=utf-8",
	"app.js":     "text/javascript; charset=utf-8",
	"theme.js":   "text/javascript; charset=utf-8",
	"embed.js":   "text/javascript; charset=utf-8",
	"dates.js":   "text/javascript; charset=utf-8",
}

var cssImportRE = regexp.MustCompile(`(?m)^@import\s+['"]([^'"]+)['"]\s*;\s*$`)

// bundleCSS inlines the relative @import rules of a stylesheet, recursively.
func bundleCSS(fsys fs.FS, name string, depth int) ([]byte, error) {
	if depth > 20 {
		return nil, fmt.Errorf("CSS imports nested too deeply at %s", name)
	}
	css, err := fs.ReadFile(fsys, name)
	if err != nil {
		return nil, err
	}
	var importErr error
	result := cssImportRE.ReplaceAllFunc(css, func(match []byte) []byte {
		target := path.Join(path.Dir(name), string(cssImportRE.FindSubmatch(match)[1]))
		bundled, err := bundleCSS(fsys, target, depth+1)
		if err != nil {
			importErr = err
		}
		return bundled
	})
	return result, importErr
}

type assetCache struct {
	mu     sync.Mutex
	assets map[string]*staticAsset
}

// staticAsset gets a static asset by name, reloading it in development.
func (s *Server) staticAsset(name string) (*staticAsset, error) {
	mediaType, ok := assetTypes[name]
	if !ok {
		return nil, nil
	}
	s.assets.mu.Lock()
	defer s.assets.mu.Unlock()
	cached := s.assets.assets[name]
	// How often to check for changes in development, since every page links to the assets
	if cached != nil && (s.settings.DevDir == "" || time.Since(cached.loadedAt) < time.Second) {
		return cached, nil
	}
	var content []byte
	var err error
	if name == "gnotus.css" {
		content, err = bundleCSS(s.staticFS, "css/index.css", 0)
	} else {
		content, err = fs.ReadFile(s.staticFS, name)
	}
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(content)
	asset := &staticAsset{
		content:   content,
		mediaType: mediaType,
		version:   hex.EncodeToString(sum[:])[:12],
		loadedAt:  time.Now(),
	}
	s.assets.assets[name] = asset
	return asset, nil
}

// staticURL gets the cache-busting URL of a static asset.
func (s *Server) staticURL(name string) (string, error) {
	asset, err := s.staticAsset(name)
	if err != nil {
		return "", err
	}
	if asset == nil {
		return "", fmt.Errorf("unknown static asset: %s", name)
	}
	return "/_static/" + name + "?v=" + asset.version, nil
}

var monthNames = [...]string{"January", "February", "March", "April", "May", "June", "July",
	"August", "September", "October", "November", "December"}

// formatDate formats a date like "January 5, 2026".
// Dates are localized in the browser; this is the fallback.
func formatDate(t time.Time) string {
	return fmt.Sprintf("%s %d, %d", monthNames[t.Month()-1], t.Day(), t.Year())
}

// formatDateTime formats a date and time like "January 5, 2026, 14:30 UTC".
// Dates are localized in the browser; this is the fallback.
func formatDateTime(t time.Time) string {
	t = t.UTC()
	return fmt.Sprintf("%s, %02d:%02d UTC", formatDate(t), t.Hour(), t.Minute())
}

// formatSize formats a file size like "1.50 MB".
func formatSize(size int64) string {
	if size < 1024 {
		return fmt.Sprintf("%d B", size)
	}
	f := float64(size)
	unit := ""
	for _, unit = range []string{"KB", "MB", "GB"} {
		f /= 1024
		if f < 1024 {
			break
		}
	}
	return fmt.Sprintf("%.2f %s", f, unit)
}

// quote percent-encodes a string for a URL path like Python's urllib.parse.quote.
func quote(s string) string {
	const hexDigits = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' ||
			c == '_' || c == '.' || c == '-' || c == '~' || c == '/' {
			b.WriteByte(c)
		} else {
			b.WriteByte('%')
			b.WriteByte(hexDigits[c>>4])
			b.WriteByte(hexDigits[c&15])
		}
	}
	return b.String()
}
