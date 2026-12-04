// Package server serves the Gnotus pages and API.
package server

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"

	gnotus "github.com/merlinz01/gnotus"
	"github.com/merlinz01/gnotus/internal/config"
	"github.com/merlinz01/gnotus/internal/search"
	"github.com/merlinz01/gnotus/internal/signer"
	"github.com/merlinz01/gnotus/internal/store"
)

//go:embed templates
var embeddedTemplates embed.FS

// Server serves the pages and API.
type Server struct {
	settings *config.Settings
	db       *store.DB
	search   *search.Client

	sessionSigner *signer.Signer
	csrfSigner    *signer.Signer

	templatesFS fs.FS
	staticFS    fs.FS
	defaultIcon []byte

	templates *templates
	assets    assetCache
	trees     treeCache

	// RateLimiter counts the requests that change data, per client.
	RateLimiter *RateLimiter

	handler http.Handler
}

// New creates a server.
func New(settings *config.Settings, db *store.DB) (*Server, error) {
	s := &Server{
		settings:      settings,
		db:            db,
		search:        search.New(settings.MeilisearchURL, settings.MeilisearchAPIKey, settings.MeilisearchIndexName),
		sessionSigner: signer.New(settings.SessionSecretKey, "itsdangerous.Signer"),
		csrfSigner:    signer.New(settings.CSRFSecretKey, "csrftoken"),
		assets:        assetCache{assets: map[string]*staticAsset{}},
		trees:         treeCache{trees: map[bool]*docTree{}},
		RateLimiter:   newRateLimiter(),
	}
	var err error
	if settings.DevDir != "" {
		s.templatesFS = os.DirFS(filepath.Join(settings.DevDir, "internal", "server", "templates"))
		s.staticFS = os.DirFS(filepath.Join(settings.DevDir, "app", "static"))
		if s.defaultIcon, err = os.ReadFile(filepath.Join(settings.DevDir, "icon.svg")); err != nil {
			return nil, err
		}
	} else {
		if s.templatesFS, err = fs.Sub(embeddedTemplates, "templates"); err != nil {
			return nil, err
		}
		if s.staticFS, err = fs.Sub(gnotus.Static, "app/static"); err != nil {
			return nil, err
		}
		s.defaultIcon = gnotus.Icon
	}
	if s.templates, err = s.loadTemplates(); err != nil {
		return nil, fmt.Errorf("loading templates: %w", err)
	}
	// Check that the static assets load, so problems are found at startup
	for name := range assetTypes {
		if _, err := s.staticAsset(name); err != nil {
			return nil, fmt.Errorf("loading static asset %s: %w", name, err)
		}
	}
	s.handler = s.routes()
	return s, nil
}

// ServeHTTP handles a request.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.handler.ServeHTTP(w, r)
}

// InvalidateCaches forgets the cached document trees.
func (s *Server) InvalidateCaches() {
	s.invalidateDocTrees()
}

func (s *Server) routes() http.Handler {
	rt := &router{notFound: func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "Not Found")
	}}
	get := []string{http.MethodGet}
	post := []string{http.MethodPost}
	put := []string{http.MethodPut}
	del := []string{http.MethodDelete}
	// Pages also answer HEAD requests, like a static file server
	page := []string{http.MethodGet, http.MethodHead}

	// API
	rt.handle(post, pattern("/api/auth/login"), api(s.login))
	rt.handle(get, pattern("/api/auth/user"), api(s.getCurrentUser))
	rt.handle(post, pattern("/api/auth/logout"), api(s.logout))

	rt.handle(post, pattern("/api/users/"), api(s.createUser))
	rt.handle(put, pattern("/api/users/{user_id}"), api(s.updateUser))
	rt.handle(post, pattern("/api/users/{user_id}/change-password"), api(s.changePassword))
	rt.handle(del, pattern("/api/users/{user_id}"), api(s.deleteUser))

	rt.handle(post, pattern("/api/docs/"), api(s.createDoc))
	rt.handle(put, pattern("/api/docs/{doc_id}"), api(s.updateDoc))
	rt.handle(post, pattern("/api/docs/{doc_id}/move"), api(s.moveDoc))
	rt.handle(post, pattern("/api/docs/{doc_id}/restore_revision"), api(s.restoreRevision))
	rt.handle(del, pattern("/api/docs/{doc_id}"), api(s.deleteDoc))
	rt.handle(post, pattern("/api/docs/preview"), api(s.previewDoc))
	rt.handle(post, pattern("/api/docs/search"), api(s.searchDocs))
	rt.handle(post, pattern("/api/docs/reindex"), api(s.reindexDocs))

	rt.handle(post, pattern("/api/sharelinks/"), api(s.createShareLink))
	rt.handle(get, pattern("/api/sharelinks/"), api(s.listShareLinks))
	rt.handle(del, pattern("/api/sharelinks/{link_id}"), api(s.deleteShareLink))

	rt.handle(put, pattern("/api/config"), api(s.updateConfig))
	rt.handle(get, pattern("/api/icon"), api(s.getIcon))
	rt.handle(post, pattern("/api/icon"), api(s.uploadIcon))
	rt.handle(del, pattern("/api/icon"), api(s.deleteIcon))

	rt.handle(post, pattern("/api/uploads/"), api(s.uploadFile))
	rt.handle(put, pattern("/api/uploads/{upload_id}"), api(s.updateUpload))
	rt.handle(del, pattern("/api/uploads/{upload_id}"), api(s.deleteUpload))
	rt.handle(get, pattern("/api/uploads/{upload_id}/download"), api(s.downloadUpload))
	rt.handle(get, pattern("/api/uploads/{upload_id}/download/{filename}"), api(s.downloadUpload))

	// Files that browsers and crawlers expect at the root of the site
	rt.handle(page, pattern("/robots.txt"), s.robotsTxt)
	rt.handle(page, pattern("/sitemap.xml"), api(s.sitemapXML))
	rt.handle(page, pattern("/favicon.ico"), api(s.getIcon))

	rt.handle(page, pattern("/_static/{name}"), api(s.staticFile))
	rt.handle(page, pattern("/_partial/sidebar"), api(s.sidebarPartial))
	rt.handle(page, pattern("/_login"), api(s.loginPage))
	rt.handle(page, pattern("/_logout"), api(s.logoutPage))
	rt.handle(page, pattern("/_share/{token}"), api(s.sharedDocPage))

	rt.handle(page, pattern("/_admin"), api(s.adminPage))
	rt.handle(page, pattern("/_users"), api(s.usersPage))
	rt.handle(page, pattern("/_uploads"), api(s.uploadsPage))
	rt.handle(page, pattern("/_settings"), api(s.settingsPage))
	rt.handle(page, pattern("/_search-index"), api(s.searchIndexPage))
	rt.handle(page, pattern("/_revisions/{doc_id:int}"), api(s.revisionsPage))
	rt.handle(page, pattern("/_partial/revision/{revision_id}"), api(s.revisionPartial))

	rt.handle(page, pattern("/_new"), api(s.newDocPage))
	rt.handle(page, pattern("/_edit/{doc_id:int}"), api(s.editDocPage))
	rt.handle(page, pattern("/_partial/attachments/{doc_id}"), api(s.attachmentsPartial))

	// Slugs can't contain dots, so this can't shadow a document page
	rt.handle(page, pagePath(".md"), api(s.docMarkdown))
	// Must come last, since it matches any path
	rt.handle(page, pagePath(""), api(s.docPage))

	var h http.Handler = rt
	h = withUserCache(h)
	h = s.cors(h)
	h = s.sessions(h)
	h = s.csrf(h)
	h = s.rateLimit(h)
	h = s.securityHeaders(h)
	return s.logRequests(h)
}

// pagePath matches the paths of document pages with the suffix, which are
// any paths except those reserved for the API and static assets.
func pagePath(suffix string) matcher {
	return func(path string) (map[string]string, bool) {
		rest, ok := cutPrefixSuffix(path, "/", suffix)
		if !ok {
			return nil, false
		}
		for _, reserved := range []string{"api", "_static", "_partial"} {
			if rest == reserved || len(rest) > len(reserved) && rest[:len(reserved)+1] == reserved+"/" {
				return nil, false
			}
		}
		return map[string]string{"path": rest}, true
	}
}

func cutPrefixSuffix(s, prefix, suffix string) (string, bool) {
	if len(s) < len(prefix)+len(suffix) || s[:len(prefix)] != prefix || s[len(s)-len(suffix):] != suffix {
		return "", false
	}
	return s[len(prefix) : len(s)-len(suffix)], true
}

// Indexing errors are logged rather than failing the request, since the
// change is saved and the index can be rebuilt.
func (s *Server) indexDocs(ctx context.Context, docs ...*store.Doc) {
	if s.settings.DisableSearch || len(docs) == 0 {
		return
	}
	if err := s.search.IndexDocs(ctx, docs...); err != nil {
		slog.Error("Indexing documents failed", "error", err)
	}
}

func (s *Server) unindexDoc(ctx context.Context, id int64) {
	if s.settings.DisableSearch {
		return
	}
	if err := s.search.DeleteDoc(ctx, id); err != nil {
		slog.Error("Removing a document from the search index failed", "id", id, "error", err)
	}
}
