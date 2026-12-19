package server

import (
	"net/http"
	"strings"
	"time"

	"github.com/merlinz01/gnotus/internal/markdown"
	"github.com/merlinz01/gnotus/internal/store"
)

// pageContext gets the template context shared by all pages.
func (s *Server) pageContext(r *http.Request, user *store.User, tree *docTree, path string) (map[string]any, error) {
	config, err := s.loadSiteConfig(r.Context())
	if err != nil {
		return nil, err
	}
	sidebarCookie, _ := r.Cookie("sidebar_open")
	ctx := map[string]any{
		"config":          config,
		"site_name":       config.SiteName,
		"theme_style":     themeStyle(config),
		"custom_css_url":  customCSSURL(config),
		"user":            user,
		"is_admin":        user.IsAdmin(),
		"can_edit":        user.CanEdit(),
		"outline_html":    tree.outlineHTML(path, openPaths(path)),
		"outline_version": tree.outlineVersion(user),
		"current_path":    path,
		"sidebar_open":    sidebarCookie != nil && sidebarCookie.Value == "1",
		"base_url":        s.settings.BaseURL,
	}
	if tree.home != nil {
		ctx["outline"] = tree.home
	}
	return ctx, nil
}

// basePage gets the user, the document tree and the template context for a page.
func (s *Server) basePage(w http.ResponseWriter, r *http.Request, path string) (*store.User, *docTree, map[string]any, error) {
	user, err := s.currentUser(w, r)
	if err != nil {
		return nil, nil, nil, err
	}
	tree, err := s.loadDocTree(r.Context(), user)
	if err != nil {
		return nil, nil, nil, err
	}
	ctx, err := s.pageContext(r, user, tree, path)
	return user, tree, ctx, err
}

// messageResponse renders a page that only shows an error message.
func (s *Server) messageResponse(w http.ResponseWriter, r *http.Request, ctx map[string]any, title, message string, status int) error {
	ctx["page_title"] = title
	ctx["message"] = message
	return s.pageResponse(w, r, "message.html", ctx, status)
}

const notFoundMessage = "The document you are looking for does not exist, or you do not have permission to view it."

// quoteAll percent-encodes a string for a query parameter, like Python's
// urllib.parse.quote with no safe characters.
func quoteAll(s string) string {
	return strings.ReplaceAll(quote(s), "/", "%2F")
}

// removeQueryParam removes a parameter from a query string, keeping the others' order.
func removeQueryParam(rawQuery, name string) string {
	var kept []string
	for part := range strings.SplitSeq(rawQuery, "&") {
		key, _, _ := strings.Cut(part, "=")
		if part == "" || key == name {
			continue
		}
		kept = append(kept, part)
	}
	return strings.Join(kept, "&")
}

// loginRedirect redirects to the login page, returning to the current page afterwards.
func loginRedirect(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	if query := removeQueryParam(r.URL.RawQuery, partialParam); query != "" {
		path += "?" + query
	}
	redirect(w, "/_login?next="+quoteAll(path), http.StatusSeeOther)
}

// restrictedPage gets the user, document tree and context for a page that
// requires a role the check accepts. If the user may not see the page, the
// response is sent and ok is false.
func (s *Server) restrictedPage(w http.ResponseWriter, r *http.Request, allowed func(store.Role) bool) (
	user *store.User, tree *docTree, ctx map[string]any, ok bool, err error) {
	user, tree, ctx, err = s.basePage(w, r, r.URL.Path)
	if err != nil {
		return nil, nil, nil, false, err
	}
	if user == nil {
		loginRedirect(w, r)
		return nil, nil, nil, false, nil
	}
	if !allowed(user.Role) {
		err = s.messageResponse(w, r, ctx, "Forbidden", "You do not have permission to view this page.",
			http.StatusForbidden)
		return nil, nil, nil, false, err
	}
	return user, tree, ctx, true, nil
}

func (s *Server) staticFile(w http.ResponseWriter, r *http.Request) error {
	asset, err := s.staticAsset(r.PathValue("name"))
	if err != nil {
		return err
	}
	if asset == nil {
		return errorf(http.StatusNotFound, "Not Found")
	}
	h := w.Header()
	h.Set("ETag", `"`+asset.version+`"`)
	if r.URL.Query().Get("v") == asset.version {
		h.Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		h.Set("Cache-Control", "no-cache")
	}
	if etagMatches(r, h.Get("ETag")) {
		w.WriteHeader(http.StatusNotModified)
		return nil
	}
	h.Set("Content-Type", asset.mediaType)
	h.Set("Content-Length", itoa(len(asset.content)))
	w.WriteHeader(http.StatusOK)
	w.Write(asset.content)
	return nil
}

func (s *Server) sidebarPartial(w http.ResponseWriter, r *http.Request) error {
	path := r.URL.Query().Get("path")
	if _, ok := r.URL.Query()["path"]; !ok {
		path = "/"
	}
	_, _, ctx, err := s.basePage(w, r, path)
	if err != nil {
		return err
	}
	content, err := s.renderTemplate("sidebar.html", ctx)
	if err != nil {
		return err
	}
	htmlResponse(w, r, content, http.StatusOK, true, false)
	return nil
}

// safeNextPath gets the path to go to after logging in, allowing only local paths.
func safeNextPath(next string) string {
	// Browsers ignore some control characters and treat backslashes as slashes,
	// so "/\t/example.com" or "/\\example.com" would lead to another site
	if !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") || strings.HasPrefix(next, `/\`) {
		return "/"
	}
	for _, c := range next {
		if c < 0x20 || c == 0x7f {
			return "/"
		}
	}
	return next
}

func (s *Server) loginPage(w http.ResponseWriter, r *http.Request) error {
	next := safeNextPath(r.URL.Query().Get("next"))
	user, _, ctx, err := s.basePage(w, r, r.URL.Path)
	if err != nil {
		return err
	}
	if user != nil {
		redirect(w, next, http.StatusSeeOther)
		return nil
	}
	ctx["next"] = next
	if s.settings.OIDCEnabled() {
		ctx["oidc_name"] = s.settings.OIDCName
	}
	return s.pageResponse(w, r, "login.html", ctx, http.StatusOK)
}

func (s *Server) logoutPage(w http.ResponseWriter, r *http.Request) error {
	_, _, ctx, err := s.basePage(w, r, r.URL.Path)
	if err != nil {
		return err
	}
	return s.pageResponse(w, r, "logout.html", ctx, http.StatusOK)
}

func (s *Server) sharedDocPage(w http.ResponseWriter, r *http.Request) error {
	_, tree, ctx, err := s.basePage(w, r, r.URL.Path)
	if err != nil {
		return err
	}
	link, err := s.db.ShareLinkByToken(r.Context(), r.PathValue("token"))
	if err == store.ErrNotFound {
		return s.messageResponse(w, r, ctx, "Invalid Share Link",
			"This share link is invalid or has been revoked.", http.StatusNotFound)
	} else if err != nil {
		return err
	}
	if link.IsExpired(time.Now()) {
		return s.messageResponse(w, r, ctx, "Expired Share Link", "This share link has expired.", http.StatusGone)
	}
	if err := s.db.RecordShareLinkAccess(r.Context(), link); err != nil {
		return err
	}
	doc, err := s.db.DocByID(r.Context(), link.DocID)
	if err != nil {
		return err
	}
	// Private documents can be shared, but aren't in anonymous users' trees
	children, err := s.db.ChildDocs(r.Context(), &doc.ID, true)
	if err != nil {
		return err
	}
	ctx["doc"] = doc
	ctx["parents"] = tree.parents(doc.ParentID)
	ctx["children"] = children
	return s.pageResponse(w, r, "shared.html", ctx, http.StatusOK)
}

// docSummary gets a document's summary, computing it for documents saved
// before summaries were stored.
func (s *Server) docSummary(r *http.Request, doc *store.Doc) (string, error) {
	if doc.Summary == nil {
		summary := markdown.Summarize(doc.HTML, 160)
		doc.Summary = &summary
		if err := s.db.SetDocSummary(r.Context(), doc.ID, summary); err != nil {
			return "", err
		}
	}
	return *doc.Summary, nil
}

func (s *Server) docPage(w http.ResponseWriter, r *http.Request) error {
	path := r.PathValue("path")
	if strings.HasSuffix(path, "/") {
		// Stripping leading slashes too keeps "//example.com/" from leading to another site
		target := "/" + strings.Trim(path, "/")
		if r.URL.RawQuery != "" {
			target += "?" + r.URL.RawQuery
		}
		redirect(w, target, http.StatusPermanentRedirect)
		return nil
	}
	urlpath := "/" + path
	user, tree, ctx, err := s.basePage(w, r, urlpath)
	if err != nil {
		return err
	}
	if urlpath == "/" {
		// The tree only has the home page if the user may see it
		var home *store.Doc
		description := ""
		var sections []*docNode
		if tree.home != nil {
			sections = tree.home.Children
			home, err = s.db.DocByID(r.Context(), tree.home.ID)
			if err == store.ErrNotFound {
				home = nil
			} else if err != nil {
				return err
			} else if description, err = s.docSummary(r, home); err != nil {
				return err
			}
		}
		if home != nil {
			ctx["home"] = home
		}
		ctx["sections"] = sections
		ctx["description"] = description
		return s.pageResponse(w, r, "home.html", ctx, http.StatusOK)
	}
	doc, err := s.db.DocByURLPath(r.Context(), urlpath)
	if err != nil && err != store.ErrNotFound {
		return err
	}
	var node *docNode
	if doc != nil {
		node = tree.nodes[doc.ID]
	}
	if doc == nil || node == nil || (!doc.Public && user == nil) {
		return s.messageResponse(w, r, ctx, "Not Found", notFoundMessage, http.StatusNotFound)
	}
	description, err := s.docSummary(r, doc)
	if err != nil {
		return err
	}
	ctx["doc"] = doc
	ctx["parents"] = tree.parents(node.ParentID)
	ctx["children"] = node.Children
	ctx["description"] = description
	return s.pageResponse(w, r, "doc.html", ctx, http.StatusOK)
}
