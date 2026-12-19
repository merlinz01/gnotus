package server

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/merlinz01/gnotus/internal/markdown"
	"github.com/merlinz01/gnotus/internal/store"
)

type docResponse struct {
	ID          int64            `json:"id"`
	ParentID    *int64           `json:"parent_id"`
	Title       string           `json:"title"`
	Slug        string           `json:"slug"`
	Public      bool             `json:"public"`
	URLPath     string           `json:"urlpath"`
	CreatedAt   jsonTime         `json:"created_at"`
	UpdatedAt   jsonTime         `json:"updated_at"`
	UpdatedByID *int64           `json:"updated_by_id"`
	Markdown    string           `json:"markdown"`
	HTML        string           `json:"html"`
	Subtitles   []store.Subtitle `json:"subtitles"`
}

func newDocResponse(d *store.Doc) docResponse {
	subtitles := d.Subtitles
	if subtitles == nil {
		subtitles = []store.Subtitle{}
	}
	return docResponse{
		ID: d.ID, ParentID: d.ParentID, Title: d.Title, Slug: d.Slug, Public: d.Public,
		URLPath: d.URLPath, CreatedAt: jsonTime(d.CreatedAt), UpdatedAt: jsonTime(d.UpdatedAt),
		UpdatedByID: d.UpdatedByID, Markdown: d.Markdown, HTML: d.HTML, Subtitles: subtitles,
	}
}

// updateContent renders the document's Markdown and updates the content derived from it.
func updateContent(d *store.Doc) {
	html, subtitles := markdown.Render(d.Markdown)
	d.HTML = html
	summary := markdown.Summarize(html, 160)
	d.Summary = &summary
	d.Subtitles = make([]store.Subtitle, len(subtitles))
	for i, st := range subtitles {
		d.Subtitles[i] = store.Subtitle(st)
	}
}

var slugRE = regexp.MustCompile(`^[a-zA-Z0-9\-_]+$`)

func validateSlug(slug string) error {
	if slug == "" || !slugRE.MatchString(slug) {
		return errorf(http.StatusBadRequest,
			"Invalid URL slug. Only alphanumeric characters, hyphens, and underscores allowed.")
	}
	if len(slug) > 100 {
		return errorf(http.StatusBadRequest, "URL slug must be 100 characters or less.")
	}
	return nil
}

// validateTopLevelSlug checks that a top-level document's slug doesn't give
// it a URL used by the app.
func validateTopLevelSlug(slug string) error {
	if strings.HasPrefix(slug, "_") || slug == "api" {
		return errorf(http.StatusBadRequest,
			"The URL slug '%s' is reserved and can't be used at the top level.", slug)
	}
	return nil
}

// docFromPath gets the document identified in the request path.
func (s *Server) docFromPath(r *http.Request) (*store.Doc, error) {
	id, err := pathInt(r, "doc_id")
	if err != nil {
		return nil, err
	}
	doc, err := s.db.DocByID(r.Context(), id)
	if err == store.ErrNotFound {
		return nil, errorf(http.StatusNotFound, "Document not found")
	}
	return doc, err
}

func (s *Server) createDoc(w http.ResponseWriter, r *http.Request) error {
	user, err := s.loggedInUser(w, r)
	if err != nil {
		return err
	}
	p := &params{}
	body := readJSON(r, p)
	parentID := body.Int("parent_id")
	title := body.String("title", 0, 0)
	slug := body.String("slug", 0, 0)
	public := body.OptBool("public")
	if err := p.err(); err != nil {
		return err
	}
	if !user.CanEdit() {
		return errorf(http.StatusForbidden, "You do not have permission to create documents")
	}
	ctx := r.Context()
	parent, err := s.db.DocByID(ctx, parentID)
	if err == store.ErrNotFound {
		return errorf(http.StatusBadRequest, "Parent document not found")
	} else if err != nil {
		return err
	}
	if err := validateSlug(slug); err != nil {
		return err
	}
	urlpath := parent.URLPath + "/" + slug
	if parent.IsHome() {
		if err := validateTopLevelSlug(slug); err != nil {
			return err
		}
		urlpath = "/" + slug
	}
	if taken, err := s.db.SlugTaken(ctx, parent.ID, slug, 0); err != nil {
		return err
	} else if taken {
		return errorf(http.StatusBadRequest, "A sibling document with slug '%s' already exists", slug)
	}
	doc := &store.Doc{
		ParentID:    &parent.ID,
		Title:       title,
		Slug:        slug,
		URLPath:     urlpath,
		Public:      public != nil && *public,
		Subtitles:   []store.Subtitle{},
		UpdatedByID: &user.ID,
	}
	if err := s.db.CreateDoc(ctx, doc); err != nil {
		return err
	}
	s.invalidateDocTrees()
	s.indexDocs(ctx, doc)
	slog.Info("Document created", "title", doc.Title, "user", user.Username)
	writeJSON(w, http.StatusCreated, newDocResponse(doc))
	return nil
}

func (s *Server) updateDoc(w http.ResponseWriter, r *http.Request) error {
	user, err := s.loggedInUser(w, r)
	if err != nil {
		return err
	}
	p := &params{}
	if _, err := pathInt(r, "doc_id"); err != nil {
		p.errs = append(p.errs, err.(validationErrors)...)
	}
	body := readJSON(r, p)
	parentID := body.OptInt("parent_id")
	title := body.OptString("title", 0, 0)
	slug := body.OptString("slug", 0, 0)
	newMarkdown := body.OptString("markdown", 0, 0)
	public := body.OptBool("public")
	if err := p.err(); err != nil {
		return err
	}
	ctx := r.Context()
	doc, err := s.docFromPath(r)
	if err != nil {
		return err
	}
	if !user.CanEdit() {
		return errorf(http.StatusForbidden, "You do not have permission to update this document")
	}
	if doc.IsHome() && (parentID != nil || slug != nil) {
		return errorf(http.StatusForbidden, "Cannot move or rename the home page")
	}
	needsURLPathUpdate := false
	if parentID != nil {
		parent, err := s.db.DocByID(ctx, *parentID)
		if err == store.ErrNotFound {
			return errorf(http.StatusBadRequest, "Parent document not found")
		} else if err != nil {
			return err
		}
		if parent.ID == doc.ID {
			return errorf(http.StatusBadRequest, "Cannot set a document as its own parent")
		}
		if descendant, err := s.db.IsAncestor(ctx, doc.ID, parent.ID); err != nil {
			return err
		} else if descendant {
			return errorf(http.StatusBadRequest, "Cannot set a document as a child of its own descendant")
		}
		if doc.ParentID == nil || *doc.ParentID != parent.ID {
			needsURLPathUpdate = true
		}
		doc.ParentID = &parent.ID
	}
	if title != nil {
		doc.Title = *title
	}
	if slug != nil {
		if err := validateSlug(*slug); err != nil {
			return err
		}
		if *slug != doc.Slug {
			doc.Slug = *slug
			needsURLPathUpdate = true
		}
	}
	// Moved or renamed, so the slug must be free among the new siblings
	if needsURLPathUpdate {
		parent, err := s.db.DocByID(ctx, *doc.ParentID)
		if err != nil {
			return err
		}
		if parent.IsHome() {
			if err := validateTopLevelSlug(doc.Slug); err != nil {
				return err
			}
		}
		if taken, err := s.db.SlugTaken(ctx, parent.ID, doc.Slug, doc.ID); err != nil {
			return err
		} else if taken {
			return errorf(http.StatusBadRequest, "A sibling document with slug '%s' already exists", doc.Slug)
		}
	}
	if newMarkdown != nil {
		doc.Markdown = *newMarkdown
	}
	if public != nil {
		doc.Public = *public
	}
	doc.UpdatedByID = &user.ID
	updateContent(doc)
	err = s.db.UpdateDoc(ctx, doc, store.UpdateDocOptions{
		UpdateURLPaths: needsURLPathUpdate,
		SaveRevision:   newMarkdown != nil,
		SyncUploads:    public != nil,
	})
	if err != nil {
		return err
	}
	s.invalidateDocTrees()
	s.indexDocs(ctx, doc)
	// The descendants' URL paths changed too
	if needsURLPathUpdate && !s.settings.DisableSearch {
		descendants, err := s.db.Descendants(ctx, doc.ID)
		if err != nil {
			slog.Error("Getting descendants to index failed", "error", err)
		}
		s.indexDocs(ctx, descendants...)
	}
	slog.Info("Document updated", "title", doc.Title, "user", user.Username)
	writeJSON(w, http.StatusOK, newDocResponse(doc))
	return nil
}

func (s *Server) moveDoc(w http.ResponseWriter, r *http.Request) error {
	user, err := s.loggedInUser(w, r)
	if err != nil {
		return err
	}
	p := &params{}
	if _, err := pathInt(r, "doc_id"); err != nil {
		p.errs = append(p.errs, err.(validationErrors)...)
	}
	direction, _ := queryFields(r, p).Literal("direction", true, "up", "down")
	if err := p.err(); err != nil {
		return err
	}
	doc, err := s.docFromPath(r)
	if err != nil {
		return err
	}
	if doc.IsHome() {
		return errorf(http.StatusForbidden, "Cannot move the home page")
	}
	if !user.CanEdit() {
		return errorf(http.StatusForbidden, "You do not have permission to edit this document")
	}
	siblings, err := s.db.ChildDocs(r.Context(), doc.ParentID, false)
	if err != nil {
		return err
	}
	orders := map[int64]int{}
	for i, sibling := range siblings {
		orders[sibling.ID] = i
	}
	for i, sibling := range siblings {
		if sibling.ID != doc.ID {
			continue
		}
		other := i - 1
		if direction == "down" {
			other = i + 1
		}
		if other >= 0 && other < len(siblings) {
			orders[sibling.ID], orders[siblings[other].ID] = other, i
		}
		break
	}
	if err := s.db.SetDocOrders(r.Context(), orders); err != nil {
		return err
	}
	s.invalidateDocTrees()
	slog.Info("Document moved", "title", doc.Title, "direction", direction, "user", user.Username)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) restoreRevision(w http.ResponseWriter, r *http.Request) error {
	user, err := s.loggedInUser(w, r)
	if err != nil {
		return err
	}
	p := &params{}
	if _, err := pathInt(r, "doc_id"); err != nil {
		p.errs = append(p.errs, err.(validationErrors)...)
	}
	revisionID := queryFields(r, p).Int("revision_id")
	if err := p.err(); err != nil {
		return err
	}
	doc, err := s.docFromPath(r)
	if err != nil {
		return err
	}
	if !user.CanEdit() {
		return errorf(http.StatusForbidden, "You do not have permission to edit this document")
	}
	revision, err := s.db.RevisionByID(r.Context(), revisionID)
	if err == store.ErrNotFound || (err == nil && revision.DocID != doc.ID) {
		return errorf(http.StatusBadRequest, "Revision not found")
	} else if err != nil {
		return err
	}
	doc.Markdown = revision.Markdown
	doc.UpdatedByID = &user.ID
	updateContent(doc)
	if err := s.db.UpdateDoc(r.Context(), doc, store.UpdateDocOptions{SaveRevision: true}); err != nil {
		return err
	}
	s.indexDocs(r.Context(), doc)
	slog.Info("Document restored", "title", doc.Title, "revision", revisionID, "user", user.Username)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) deleteDoc(w http.ResponseWriter, r *http.Request) error {
	user, err := s.loggedInUser(w, r)
	if err != nil {
		return err
	}
	doc, err := s.docFromPath(r)
	if err != nil {
		return err
	}
	if doc.IsHome() {
		return errorf(http.StatusForbidden, "Cannot delete the home page")
	}
	if !user.CanEdit() {
		return errorf(http.StatusForbidden, "You do not have permission to delete this document")
	}
	descendants, err := s.db.Descendants(r.Context(), doc.ID)
	if err != nil {
		return err
	}
	if err := s.db.DeleteDoc(r.Context(), doc.ID); err != nil {
		return err
	}
	s.invalidateDocTrees()
	// The descendants are deleted with the document
	for _, d := range append(descendants, doc) {
		s.unindexDoc(r.Context(), d.ID)
	}
	slog.Info("Document deleted", "title", doc.Title, "user", user.Username)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// previewDoc renders Markdown the same way as document content, for previewing edits.
func (s *Server) previewDoc(w http.ResponseWriter, r *http.Request) error {
	user, err := s.loggedInUser(w, r)
	if err != nil {
		return err
	}
	p := &params{}
	source := readJSON(r, p).String("markdown", 0, 0)
	if err := p.err(); err != nil {
		return err
	}
	if !user.CanEdit() {
		return errorf(http.StatusForbidden, "You do not have permission to edit documents")
	}
	html, _ := markdown.Render(source)
	writeJSON(w, http.StatusOK, map[string]string{"html": html})
	return nil
}

func (s *Server) searchDocs(w http.ResponseWriter, r *http.Request) error {
	user, err := s.currentUser(w, r)
	if err != nil {
		return err
	}
	p := &params{}
	query := readJSON(r, p).String("query", 0, 0)
	if err := p.err(); err != nil {
		return err
	}
	if s.settings.DisableSearch {
		return errorf(http.StatusServiceUnavailable, "Search functionality is disabled")
	}
	query = strings.TrimSpace(query)
	if utf8.RuneCountInString(query) < 3 {
		writeJSON(w, http.StatusOK, map[string]any{"total": 0, "results": []any{}})
		return nil
	}
	results, err := s.search.Search(r.Context(), query, user == nil)
	if err != nil {
		slog.Error("Search failed", "error", err)
		return errorf(http.StatusBadGateway, "Search failed: %v", err)
	}
	username := "anonymous"
	if user != nil {
		username = user.Username
	}
	slog.Info("Search", "user", username, "query", query)
	writeJSON(w, http.StatusOK, map[string]any{"total": len(results), "results": results})
	return nil
}

// reindexDocs rebuilds the search index from all documents.
func (s *Server) reindexDocs(w http.ResponseWriter, r *http.Request) error {
	user, err := s.loggedInUser(w, r)
	if err != nil {
		return err
	}
	if !user.IsAdmin() {
		return errorf(http.StatusForbidden, "Only admins can rebuild the search index")
	}
	if s.settings.DisableSearch {
		return errorf(http.StatusServiceUnavailable, "Search functionality is disabled")
	}
	indexed, err := s.Reindex(r.Context())
	if err != nil {
		slog.Error("Rebuilding the search index failed", "error", err)
		return errorf(http.StatusBadGateway, "Failed to rebuild the search index: %v", err)
	}
	slog.Info("Search index rebuilt", "documents", indexed, "user", user.Username)
	writeJSON(w, http.StatusOK, map[string]int{"indexed": indexed})
	return nil
}

// Reindex replaces the search index with all documents, returning the number indexed.
func (s *Server) Reindex(ctx context.Context) (int, error) {
	if err := s.search.CreateOrUpdateIndex(ctx); err != nil {
		return 0, err
	}
	docs, err := s.db.AllDocs(ctx, false)
	if err != nil {
		return 0, err
	}
	if err := s.search.ReplaceAll(ctx, docs); err != nil {
		return 0, fmt.Errorf("indexing documents: %w", err)
	}
	return len(docs), nil
}
