package server

import (
	"crypto/rand"
	"encoding/base64"
	"log/slog"
	"net/http"
	"time"

	"github.com/merlinz01/gnotus/internal/store"
)

type shareLinkResponse struct {
	ID             int64     `json:"id"`
	Token          string    `json:"token"`
	DocID          int64     `json:"doc_id"`
	CreatedByID    *int64    `json:"created_by_id"`
	ExpiresAt      *jsonTime `json:"expires_at"`
	LastAccessedAt *jsonTime `json:"last_accessed_at"`
	AccessCount    int       `json:"access_count"`
	CreatedAt      jsonTime  `json:"created_at"`
	UpdatedAt      jsonTime  `json:"updated_at"`
}

func newShareLinkResponse(l *store.ShareLink) shareLinkResponse {
	return shareLinkResponse{
		ID: l.ID, Token: l.Token, DocID: l.DocID, CreatedByID: l.CreatedByID,
		ExpiresAt: optionalTime(l.ExpiresAt), LastAccessedAt: optionalTime(l.LastAccessedAt),
		AccessCount: l.AccessCount, CreatedAt: jsonTime(l.CreatedAt), UpdatedAt: jsonTime(l.UpdatedAt),
	}
}

// newShareToken generates a token with 256 bits of randomness.
func newShareToken() string {
	b := make([]byte, 32)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func (s *Server) createShareLink(w http.ResponseWriter, r *http.Request) error {
	user, err := s.loggedInUser(w, r)
	if err != nil {
		return err
	}
	p := &params{}
	body := readJSON(r, p)
	docID := body.Int("doc_id")
	expiration := "7days"
	if v, ok := body.values["expiration"]; ok {
		if v.isNull() {
			expiration = ""
		} else {
			expiration, _ = body.Literal("expiration", false, "7days", "30days", "never")
		}
	}
	if err := p.err(); err != nil {
		return err
	}
	if !user.CanEdit() {
		return errorf(http.StatusForbidden, "You do not have permission to create share links")
	}
	doc, err := s.db.DocByID(r.Context(), docID)
	if err == store.ErrNotFound {
		return errorf(http.StatusNotFound, "Document not found")
	} else if err != nil {
		return err
	}
	var expiresAt *time.Time
	switch expiration {
	case "7days":
		t := time.Now().UTC().Add(7 * 24 * time.Hour).Truncate(time.Microsecond)
		expiresAt = &t
	case "30days":
		t := time.Now().UTC().Add(30 * 24 * time.Hour).Truncate(time.Microsecond)
		expiresAt = &t
	}
	link := &store.ShareLink{
		Token:       newShareToken(),
		DocID:       doc.ID,
		CreatedByID: &user.ID,
		ExpiresAt:   expiresAt,
	}
	if err := s.db.CreateShareLink(r.Context(), link); err != nil {
		return err
	}
	slog.Info("Share link created", "doc", doc.Title, "user", user.Username)
	writeJSON(w, http.StatusCreated, newShareLinkResponse(link))
	return nil
}

// listShareLinks lists the share links of a document. Admins see all links;
// other users only see the links they created.
func (s *Server) listShareLinks(w http.ResponseWriter, r *http.Request) error {
	user, err := s.loggedInUser(w, r)
	if err != nil {
		return err
	}
	p := &params{}
	docID := queryFields(r, p).Int("doc_id")
	if err := p.err(); err != nil {
		return err
	}
	if !user.CanEdit() {
		return errorf(http.StatusForbidden, "You do not have permission to view share links")
	}
	if _, err := s.db.DocByID(r.Context(), docID); err == store.ErrNotFound {
		return errorf(http.StatusNotFound, "Document not found")
	} else if err != nil {
		return err
	}
	var createdBy *int64
	if !user.IsAdmin() {
		createdBy = &user.ID
	}
	links, err := s.db.DocShareLinks(r.Context(), docID, createdBy)
	if err != nil {
		return err
	}
	response := make([]shareLinkResponse, len(links))
	for i, l := range links {
		response[i] = newShareLinkResponse(l)
	}
	writeJSON(w, http.StatusOK, response)
	return nil
}

// deleteShareLink revokes a share link. Admins can delete any link; other
// users only the links they created.
func (s *Server) deleteShareLink(w http.ResponseWriter, r *http.Request) error {
	user, err := s.loggedInUser(w, r)
	if err != nil {
		return err
	}
	id, err := pathInt(r, "link_id")
	if err != nil {
		return err
	}
	if !user.CanEdit() {
		return errorf(http.StatusForbidden, "You do not have permission to delete share links")
	}
	link, err := s.db.ShareLinkByID(r.Context(), id)
	if err == store.ErrNotFound ||
		(err == nil && !user.IsAdmin() && (link.CreatedByID == nil || *link.CreatedByID != user.ID)) {
		return errorf(http.StatusNotFound, "Share link not found")
	} else if err != nil {
		return err
	}
	if err := s.db.DeleteShareLink(r.Context(), link.ID); err != nil {
		return err
	}
	slog.Info("Share link deleted", "doc_id", link.DocID, "user", user.Username)
	w.WriteHeader(http.StatusNoContent)
	return nil
}
