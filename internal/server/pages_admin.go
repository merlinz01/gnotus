package server

import (
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/merlinz01/gnotus/internal/difflib"
	"github.com/merlinz01/gnotus/internal/search"
	"github.com/merlinz01/gnotus/internal/store"
)

func itoa(n int) string { return strconv.Itoa(n) }

var pageSizes = []int{1, 2, 5, 10, 20, 50, 100}

const defaultPageSize = 10

// pagination is the current page of a paginated list, from the page and size
// query parameters. A size of -1 shows all items.
type pagination struct {
	Page  int
	Size  int
	Total int
	Sizes []int
}

func newPagination(r *http.Request, total int) *pagination {
	param := func(name string, def int) int {
		if v, err := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get(name))); err == nil {
			return v
		}
		return def
	}
	size := param("size", defaultPageSize)
	if size != -1 && !slices.Contains(pageSizes, size) {
		size = defaultPageSize
	}
	return &pagination{Page: max(1, param("page", 1)), Size: size, Total: total, Sizes: pageSizes}
}

// Pages gets the number of pages.
func (p *pagination) Pages() int {
	if p.Size == -1 {
		if p.Total > 0 {
			return 1
		}
		return 0
	}
	return (p.Total + p.Size - 1) / p.Size
}

// URL gets the query string of a page.
func (p *pagination) URL(page int) string {
	return fmt.Sprintf("?page=%d&size=%d", page, p.Size)
}

// window gets the offset and limit of the current page; a limit of -1 is unlimited.
func (p *pagination) window() (offset, limit int) {
	if p.Size == -1 {
		return 0, -1
	}
	return (p.Page - 1) * p.Size, p.Size
}

func editorRole(r store.Role) bool { return r.CanEdit() }
func adminRole(r store.Role) bool  { return r.IsAdmin() }

func (s *Server) adminPage(w http.ResponseWriter, r *http.Request) error {
	_, _, ctx, ok, err := s.restrictedPage(w, r, editorRole)
	if !ok || err != nil {
		return err
	}
	return s.pageResponse(w, r, "admin/index.html", ctx, http.StatusOK)
}

func (s *Server) usersPage(w http.ResponseWriter, r *http.Request) error {
	_, _, ctx, ok, err := s.restrictedPage(w, r, adminRole)
	if !ok || err != nil {
		return err
	}
	total, err := s.db.CountUsers(r.Context())
	if err != nil {
		return err
	}
	pg := newPagination(r, total)
	offset, limit := pg.window()
	users, err := s.db.ListUsers(r.Context(), offset, limit)
	if err != nil {
		return err
	}
	ctx["users"] = users
	ctx["pagination"] = pg
	ctx["roles"] = store.Roles
	return s.pageResponse(w, r, "admin/users.html", ctx, http.StatusOK)
}

func (s *Server) uploadsPage(w http.ResponseWriter, r *http.Request) error {
	_, tree, ctx, ok, err := s.restrictedPage(w, r, editorRole)
	if !ok || err != nil {
		return err
	}
	total, err := s.db.CountUploads(r.Context())
	if err != nil {
		return err
	}
	pg := newPagination(r, total)
	offset, limit := pg.window()
	uploads, err := s.db.ListUploads(r.Context(), offset, limit)
	if err != nil {
		return err
	}
	options := slices.Clone(tree.ordered)
	slices.SortStableFunc(options, func(a, b *docNode) int {
		return strings.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title))
	})
	ctx["uploads"] = uploads
	ctx["pagination"] = pg
	ctx["doc_options"] = options
	ctx["doc_title"] = func(id *int64) string {
		if node, ok := tree.nodes[*id]; ok {
			return node.Title
		}
		return "#" + strconv.FormatInt(*id, 10)
	}
	return s.pageResponse(w, r, "admin/uploads.html", ctx, http.StatusOK)
}

func (s *Server) settingsPage(w http.ResponseWriter, r *http.Request) error {
	_, _, ctx, ok, err := s.restrictedPage(w, r, adminRole)
	if !ok || err != nil {
		return err
	}
	return s.pageResponse(w, r, "admin/settings.html", ctx, http.StatusOK)
}

// indexStatusView is the status of the search index as shown on the search index page.
type indexStatusView struct {
	search.IndexStatus
	Badge, Label, Hint string
}

func newIndexStatusView(status search.IndexStatus, docCount int) *indexStatusView {
	v := &indexStatusView{IndexStatus: status}
	switch {
	case status.Error != "":
		v.Badge, v.Label = "badge-error", "Unavailable"
		v.Hint = "Couldn't get the status of the index from Meilisearch: " + status.Error
	case !status.Exists:
		v.Badge, v.Label = "badge-warning", "Not created"
		v.Hint = "The index hasn't been created yet. Rebuild it to enable search."
	case !status.Configured:
		v.Badge, v.Label = "badge-warning", "Not set up"
		v.Hint = "The index is missing settings that search relies on. Rebuild it to fix searches."
	case status.IsIndexing:
		v.Badge, v.Label = "badge-info", "Indexing"
		v.Hint = "Meilisearch is processing changes to the index. Reload the page to see the result."
	case status.DocumentCount != docCount:
		v.Badge, v.Label = "badge-warning", "Out of date"
		v.Hint = "The number of indexed documents doesn't match. Rebuild the index to update it."
	default:
		v.Badge, v.Label = "badge-success", "Up to date"
	}
	return v
}

func (s *Server) searchIndexPage(w http.ResponseWriter, r *http.Request) error {
	_, _, ctx, ok, err := s.restrictedPage(w, r, adminRole)
	if !ok || err != nil {
		return err
	}
	docCount, err := s.db.CountDocs(r.Context())
	if err != nil {
		return err
	}
	ctx["doc_count"] = docCount
	ctx["search_disabled"] = s.settings.DisableSearch
	if !s.settings.DisableSearch {
		ctx["index"] = newIndexStatusView(s.search.Status(r.Context()), docCount)
	}
	return s.pageResponse(w, r, "admin/search_index.html", ctx, http.StatusOK)
}

func (s *Server) revisionsPage(w http.ResponseWriter, r *http.Request) error {
	_, _, ctx, ok, err := s.restrictedPage(w, r, editorRole)
	if !ok || err != nil {
		return err
	}
	id, _ := strconv.ParseInt(r.PathValue("doc_id"), 10, 64)
	doc, err := s.db.DocByID(r.Context(), id)
	if err == store.ErrNotFound {
		return s.messageResponse(w, r, ctx, "Not Found", "The document you are looking for does not exist.",
			http.StatusNotFound)
	} else if err != nil {
		return err
	}
	total, err := s.db.CountRevisions(r.Context(), doc.ID)
	if err != nil {
		return err
	}
	pg := newPagination(r, total)
	offset, limit := pg.window()
	revisions, err := s.db.ListRevisions(r.Context(), doc.ID, offset, limit)
	if err != nil {
		return err
	}
	ctx["doc"] = doc
	ctx["revisions"] = revisions
	ctx["pagination"] = pg
	return s.pageResponse(w, r, "admin/revisions.html", ctx, http.StatusOK)
}

// diffPart is a part of a diff: text that was "added", "removed", or kept ("").
type diffPart struct {
	Kind string
	Text string
}

// diffTokens splits text into words, runs of whitespace and individual
// punctuation characters.
func diffTokens(text string) []string {
	var tokens []string
	kind := func(r rune) int {
		switch {
		case r == '_' || unicode.IsLetter(r) || unicode.IsNumber(r):
			return 1
		case unicode.IsSpace(r):
			return 2
		}
		return 3
	}
	start, prev := 0, 0
	for i, r := range text {
		k := kind(r)
		if i > start && (k != prev || k == 3) {
			tokens = append(tokens, text[start:i])
			start = i
		}
		prev = k
	}
	if start < len(text) {
		tokens = append(tokens, text[start:])
	}
	return tokens
}

// wordDiff compares two texts word by word.
func wordDiff(old, new string) []diffPart {
	a, b := diffTokens(old), diffTokens(new)
	var parts []diffPart
	for _, op := range difflib.Opcodes(a, b) {
		if op.Tag == "equal" {
			parts = append(parts, diffPart{"", strings.Join(b[op.J1:op.J2], "")})
			continue
		}
		if op.I2 > op.I1 {
			parts = append(parts, diffPart{"removed", strings.Join(a[op.I1:op.I2], "")})
		}
		if op.J2 > op.J1 {
			parts = append(parts, diffPart{"added", strings.Join(b[op.J1:op.J2], "")})
		}
	}
	return parts
}

// revisionPartial gets the details of a revision, shown in a dialog on the revisions page.
func (s *Server) revisionPartial(w http.ResponseWriter, r *http.Request) error {
	id, err := pathInt(r, "revision_id")
	if err != nil {
		return err
	}
	user, err := s.currentUser(w, r)
	if err != nil {
		return err
	}
	if !user.CanEdit() {
		w.WriteHeader(http.StatusForbidden)
		return nil
	}
	revision, err := s.db.RevisionByID(r.Context(), id)
	if err == store.ErrNotFound {
		w.WriteHeader(http.StatusNotFound)
		return nil
	} else if err != nil {
		return err
	}
	previous, err := s.db.PreviousRevision(r.Context(), revision)
	if err != nil && err != store.ErrNotFound {
		return err
	}
	ctx := map[string]any{"revision": revision, "has_diff": previous != nil}
	if previous != nil {
		ctx["diff"] = wordDiff(previous.Markdown, revision.Markdown)
	}
	content, err := s.renderTemplate("admin/revision.html", ctx)
	if err != nil {
		return err
	}
	htmlResponse(w, r, content, http.StatusOK, true, false)
	return nil
}
