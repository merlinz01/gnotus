package server

import (
	"encoding/xml"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/merlinz01/gnotus/internal/store"
)

func (s *Server) newDocPage(w http.ResponseWriter, r *http.Request) error {
	_, tree, ctx, ok, err := s.restrictedPage(w, r, editorRole)
	if !ok || err != nil {
		return err
	}
	// An invalid parent ID is ignored
	var parentID *int64
	if id, err := strconv.ParseInt(strings.TrimSpace(r.URL.Query().Get("parent")), 10, 64); err == nil {
		parentID = &id
	}
	ctx["parent_options"] = tree.flatten(nil)
	ctx["parent_id"] = parentID
	return s.pageResponse(w, r, "editor/new.html", ctx, http.StatusOK)
}

func (s *Server) editDocPage(w http.ResponseWriter, r *http.Request) error {
	_, tree, ctx, ok, err := s.restrictedPage(w, r, editorRole)
	if !ok || err != nil {
		return err
	}
	id, _ := strconv.ParseInt(r.PathValue("doc_id"), 10, 64)
	doc, err := s.db.DocByID(r.Context(), id)
	if err != nil && err != store.ErrNotFound {
		return err
	}
	node := tree.nodes[id]
	if doc == nil || node == nil {
		return s.messageResponse(w, r, ctx, "Not Found", "The document you are looking for does not exist.",
			http.StatusNotFound)
	}
	uploads, err := s.db.DocUploads(r.Context(), doc.ID)
	if err != nil {
		return err
	}
	// A document can't be moved under itself or its descendants
	exclude := tree.descendantIDs(node)
	exclude[doc.ID] = true
	ctx["doc"] = doc
	ctx["is_home"] = doc.IsHome()
	ctx["parent_options"] = tree.flatten(exclude)
	ctx["uploads"] = uploads
	return s.pageResponse(w, r, "editor/edit.html", ctx, http.StatusOK)
}

// attachmentsPartial gets the list of a document's attachments, shown in the editor.
func (s *Server) attachmentsPartial(w http.ResponseWriter, r *http.Request) error {
	docID, err := pathInt(r, "doc_id")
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
	uploads, err := s.db.DocUploads(r.Context(), docID)
	if err != nil {
		return err
	}
	content, err := s.renderTemplate("editor/attachments.html", map[string]any{"uploads": uploads})
	if err != nil {
		return err
	}
	htmlResponse(w, r, content, http.StatusOK, true, false)
	return nil
}

func (s *Server) robotsTxt(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Write([]byte("User-agent: *\n" +
		"Allow: /\n" +
		"Disallow: /api/\n" +
		"Allow: /api/icon\n" +
		"Allow: /api/uploads/\n" +
		"Disallow: /_partial/\n" +
		"\nSitemap: " + s.settings.BaseURL + "/sitemap.xml\n"))
}

func (s *Server) sitemapXML(w http.ResponseWriter, r *http.Request) error {
	docs, err := s.db.AllDocs(r.Context(), true)
	if err != nil {
		return err
	}
	var b strings.Builder
	b.WriteString(`<?xml version='1.0' encoding='utf-8'?>` + "\n")
	b.WriteString(`<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">`)
	for _, doc := range docs {
		b.WriteString("<url><loc>")
		_ = xml.EscapeText(&b, []byte(s.settings.BaseURL+doc.URLPath))
		b.WriteString("</loc><lastmod>")
		b.WriteString(isoformat(doc.UpdatedAt.Truncate(1e9)))
		b.WriteString("</lastmod></url>")
	}
	b.WriteString("</urlset>")
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.Write([]byte(b.String()))
	return nil
}

// docMarkdown gets the Markdown of a document, with its title and links to its children.
func (s *Server) docMarkdown(w http.ResponseWriter, r *http.Request) error {
	user, err := s.currentUser(w, r)
	if err != nil {
		return err
	}
	doc, err := s.db.DocByURLPath(r.Context(), "/"+r.PathValue("path"))
	if err == store.ErrNotFound || (err == nil && !doc.Public && user == nil) {
		return errorf(http.StatusNotFound, "Document not found")
	} else if err != nil {
		return err
	}
	children, err := s.db.ChildDocs(r.Context(), &doc.ID, user == nil)
	if err != nil {
		return err
	}
	var b strings.Builder
	b.WriteString("# ")
	b.WriteString(doc.Title)
	b.WriteString("\n")
	if len(children) > 0 {
		b.WriteString("\n")
		for _, child := range children {
			fmt.Fprintf(&b, "- [%s](%s)\n", child.Title, child.URLPath)
		}
	}
	b.WriteString("\n")
	b.WriteString(doc.Markdown)
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Write([]byte(b.String()))
	return nil
}
