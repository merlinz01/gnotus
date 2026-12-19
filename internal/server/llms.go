package server

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/merlinz01/gnotus/internal/dump"
	"github.com/merlinz01/gnotus/internal/store"
)

// llmsTxt describes the site and links to the Markdown of its public
// documents, in the format of https://llmstxt.org, if an admin turned it on.
func (s *Server) llmsTxt(w http.ResponseWriter, r *http.Request) error {
	config, err := s.loadSiteConfig(r.Context())
	if err != nil {
		return err
	}
	if !config.LLMsTxt {
		return errorf(http.StatusNotFound, "Not Found")
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n", oneLine(config.SiteName))
	home, err := s.db.HomeDoc(r.Context())
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	if home != nil && home.Public {
		summary, err := s.docSummary(r, home)
		if err != nil {
			return err
		}
		if summary = oneLine(summary); summary != "" {
			fmt.Fprintf(&b, "\n> %s\n", summary)
		}
		b.WriteString("\n## Documents\n\n")
		fmt.Fprintf(&b, "- [%s](%s%s.md)\n", markdownLinkText(home.Title), s.settings.BaseURL, home.URLPath)
		if err := s.writeLLMsTree(r, &b, home.ID, 0); err != nil {
			return err
		}
		b.WriteString("\n## Optional\n\n")
		fmt.Fprintf(&b, "- [Full text](%s/llms-full.txt): All of the documents above in one file\n",
			s.settings.BaseURL)
	}
	w.Header().Set("Cache-Control", "no-cache")
	serveBytes(w, r, []byte(b.String()), "text/plain; charset=utf-8")
	return nil
}

// writeLLMsTree lists the public children of a document and theirs, indented
// by depth. Like in the navigation tree, public documents under private ones
// are left out.
func (s *Server) writeLLMsTree(r *http.Request, b *strings.Builder, parentID int64, depth int) error {
	docs, err := s.db.ChildDocs(r.Context(), &parentID, true)
	if err != nil {
		return err
	}
	for _, doc := range docs {
		fmt.Fprintf(b, "%s- [%s](%s%s.md)", strings.Repeat("  ", depth),
			markdownLinkText(doc.Title), s.settings.BaseURL, doc.URLPath)
		summary, err := s.docSummary(r, doc)
		if err != nil {
			return err
		}
		if summary = oneLine(summary); summary != "" {
			fmt.Fprintf(b, ": %s", summary)
		}
		b.WriteString("\n")
		if err := s.writeLLMsTree(r, b, doc.ID, depth+1); err != nil {
			return err
		}
	}
	return nil
}

// llmsFullTxt has the Markdown of all the public documents, if llms.txt is on.
func (s *Server) llmsFullTxt(w http.ResponseWriter, r *http.Request) error {
	config, err := s.loadSiteConfig(r.Context())
	if err != nil {
		return err
	}
	if !config.LLMsTxt {
		return errorf(http.StatusNotFound, "Not Found")
	}
	content, err := dump.SingleFile(r.Context(), s.db, true)
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-cache")
	serveBytes(w, r, []byte(content), "text/plain; charset=utf-8")
	return nil
}

// oneLine joins the lines of text with spaces.
func oneLine(text string) string { return strings.Join(strings.Fields(text), " ") }

var linkTextEscaper = strings.NewReplacer(`\`, `\\`, "[", `\[`, "]", `\]`)

// markdownLinkText escapes text for the text of a Markdown link.
func markdownLinkText(text string) string { return linkTextEscaper.Replace(text) }
