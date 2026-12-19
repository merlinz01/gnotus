package server

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/merlinz01/gnotus/internal/store"
)

type uploadResponse struct {
	ID          int64    `json:"id"`
	Filename    string   `json:"filename"`
	ContentType string   `json:"content_type"`
	Size        int64    `json:"size"`
	Public      bool     `json:"public"`
	DocID       *int64   `json:"doc_id"`
	CreatedByID *int64   `json:"created_by_id"`
	CreatedAt   jsonTime `json:"created_at"`
	UpdatedAt   jsonTime `json:"updated_at"`
}

func newUploadResponse(u *store.Upload) uploadResponse {
	return uploadResponse{
		ID: u.ID, Filename: u.Filename, ContentType: u.ContentType, Size: u.Size, Public: u.Public,
		DocID: u.DocID, CreatedByID: u.CreatedByID, CreatedAt: jsonTime(u.CreatedAt), UpdatedAt: jsonTime(u.UpdatedAt),
	}
}

// sanitizeFilename replaces runs of characters other than word characters,
// hyphens and dots with hyphens.
func sanitizeFilename(name string) string {
	var b strings.Builder
	replacing := false
	for _, r := range name {
		if r == '_' || r == '-' || r == '.' || unicode.IsLetter(r) || unicode.IsNumber(r) {
			b.WriteRune(r)
			replacing = false
		} else if !replacing {
			b.WriteByte('-')
			replacing = true
		}
	}
	return b.String()
}

// generateStoragePath generates a unique name for an uploaded file in the uploads directory.
func generateStoragePath(extension string) string {
	b := make([]byte, 16)
	rand.Read(b)
	return hex.EncodeToString(b) + "." + extension
}

// The media types of common file extensions, which mime.TypeByExtension would
// get from the system's files, which the Docker image doesn't have
var mediaTypes = map[string]string{
	"jpg": "image/jpeg", "jpeg": "image/jpeg", "png": "image/png", "gif": "image/gif",
	"bmp": "image/bmp", "webp": "image/webp", "svg": "image/svg+xml", "ico": "image/vnd.microsoft.icon",
	"mp4": "video/mp4", "webm": "video/webm", "mp3": "audio/mpeg", "pdf": "application/pdf",
	"txt": "text/plain", "md": "text/markdown", "csv": "text/csv", "json": "application/json",
	"zip": "application/zip", "avif": "image/avif",
}

// Other media types that browsers send for files with these extensions
var mediaTypeAliases = map[string][]string{
	"image/vnd.microsoft.icon": {"image/x-icon"},
	"text/markdown":            {"text/x-markdown"},
	"text/csv":                 {"application/vnd.ms-excel"},
	"application/zip":          {"application/x-zip-compressed"},
	"audio/mpeg":               {"audio/mp3"},
}

// contentTypeMatches tells whether a client's content type fits the media type
// guessed from the extension. Parameters like charset are ignored, and
// application/octet-stream fits anything, as browsers send it for files they
// don't know.
func contentTypeMatches(contentType, guessed string) bool {
	t := mediaType(contentType)
	return t == guessed || t == "application/octet-stream" || slices.Contains(mediaTypeAliases[guessed], t)
}

// guessMediaType guesses the media type of a file from its extension.
func guessMediaType(filename string) string {
	_, ext, ok := strings.CutLast(filename, ".")
	if !ok {
		return ""
	}
	ext = strings.ToLower(ext)
	if t, ok := mediaTypes[ext]; ok {
		return t
	}
	t, _, _ := strings.Cut(mime.TypeByExtension("."+ext), ";")
	return strings.TrimSpace(t)
}

// formatMB formats a size in megabytes, like "10" or "2.5".
func formatMB(size int64) string {
	return strconv.FormatFloat(float64(size)/(1024*1024), 'f', -1, 64)
}

func (s *Server) fileTooLarge() error {
	return errorf(http.StatusBadRequest, "File size exceeds the maximum limit of %s MB", formatMB(s.settings.MaxUploadSize))
}

// parseMultipart parses a multipart or URL-encoded form of at most maxSize
// bytes. The caller must remove the temporary files with removeFormFiles.
func parseMultipart(w http.ResponseWriter, r *http.Request, maxSize int64, tooLarge error) error {
	extendDeadlines(w)
	r.Body = http.MaxBytesReader(w, r.Body, maxSize)
	err := r.ParseMultipartForm(1 << 20)
	if errors.Is(err, http.ErrNotMultipart) {
		err = r.ParseForm()
	}
	if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
		return tooLarge
	}
	if err != nil {
		return errorf(http.StatusBadRequest, "There was an error parsing the body")
	}
	return nil
}

// removeFormFiles removes the temporary files of a multipart form.
func removeFormFiles(r *http.Request) {
	if r.MultipartForm != nil {
		r.MultipartForm.RemoveAll()
	}
}

// formFields gets the fields of a multipart or URL-encoded form.
func formFields(r *http.Request, p *params) *fields {
	f := &fields{p: p, values: map[string]value{}}
	for k, vs := range r.PostForm {
		if len(vs) > 0 {
			f.values[k] = value{str: vs[len(vs)-1], isForm: true}
		}
	}
	return f
}

// formFile gets a required file field.
func (f *fields) formFile(r *http.Request, name string) *multipart.FileHeader {
	if r.MultipartForm != nil {
		if files := r.MultipartForm.File[name]; len(files) > 0 {
			return files[len(files)-1]
		}
	}
	f.p.add(name, "is required")
	return nil
}

// saveUploadedFile copies an uploaded file to the uploads directory,
// returning its size.
func (s *Server) saveUploadedFile(fh *multipart.FileHeader, storagePath string, maxSize int64, tooLarge error) (int64, error) {
	src, err := fh.Open()
	if err != nil {
		return 0, err
	}
	defer src.Close()
	if err := os.MkdirAll(s.settings.UploadsDir, 0o755); err != nil {
		return 0, err
	}
	dest := filepath.Join(s.settings.UploadsDir, storagePath)
	out, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return 0, err
	}
	size, err := io.Copy(out, io.LimitReader(src, maxSize+1))
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if err == nil && size > maxSize {
		err = tooLarge
	}
	if err != nil {
		os.Remove(dest)
		return 0, err
	}
	return size, nil
}

func (s *Server) uploadFile(w http.ResponseWriter, r *http.Request) error {
	user, err := s.loggedInUser(w, r)
	if err != nil {
		return err
	}
	if err := parseMultipart(w, r, s.settings.MaxUploadSize+1<<20, s.fileTooLarge()); err != nil {
		return err
	}
	defer removeFormFiles(r)
	p := &params{}
	form := formFields(r, p)
	file := form.formFile(r, "file")
	filename := form.String("filename", 3, 255)
	public := form.Bool("public")
	docID := form.OptInt("doc_id")
	if err := p.err(); err != nil {
		return err
	}
	if !user.CanEdit() {
		return errorf(http.StatusForbidden, "You do not have permission to upload files")
	}
	filename = sanitizeFilename(filename)
	if maxLen := s.settings.MaxUploadFilenameLength; len([]rune(filename)) > maxLen {
		return errorf(http.StatusBadRequest, "Filename is too long. Maximum length is %d characters", maxLen)
	}
	extension := strings.ToLower(filename[strings.LastIndex(filename, ".")+1:])
	if !slices.Contains(s.settings.AllowedUploadFilenameExtensions, extension) {
		return errorf(http.StatusBadRequest, "File extension '%s' is not allowed. Allowed extensions are: %s",
			extension, strings.Join(s.settings.AllowedUploadFilenameExtensions, ", "))
	}
	contentType := file.Header.Get("Content-Type")
	if contentType == "" {
		return errorf(http.StatusBadRequest, "Content type is required")
	}
	guessed := guessMediaType(filename)
	if guessed != "" && !contentTypeMatches(contentType, guessed) {
		return errorf(http.StatusBadRequest, "Content type mismatch: expected '%s' for file '%s'", guessed, filename)
	}
	// The client's type isn't stored: when there's no guess it can't be
	// checked, and could be one like text/html that makes the file a page or
	// script of the site
	contentType = guessed
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	if file.Size > s.settings.MaxUploadSize {
		return s.fileTooLarge()
	}
	// Uploads attached to a document get its visibility
	if docID != nil {
		doc, err := s.db.DocByID(r.Context(), *docID)
		if err == store.ErrNotFound {
			return errorf(http.StatusBadRequest, "Document not found")
		} else if err != nil {
			return err
		}
		public = doc.Public
	}
	storagePath := generateStoragePath(extension)
	size, err := s.saveUploadedFile(file, storagePath, s.settings.MaxUploadSize, s.fileTooLarge())
	if err != nil {
		return err
	}
	upload := &store.Upload{
		Filename:    filename,
		ContentType: contentType,
		Size:        size,
		Public:      public,
		StoragePath: storagePath,
		CreatedByID: &user.ID,
		DocID:       docID,
	}
	if err := s.db.CreateUpload(r.Context(), upload); err != nil {
		os.Remove(filepath.Join(s.settings.UploadsDir, storagePath))
		return err
	}
	slog.Info("File uploaded", "filename", filename, "user", user.Username)
	writeJSON(w, http.StatusCreated, newUploadResponse(upload))
	return nil
}

// uploadFromPath gets the upload identified in the request path.
func (s *Server) uploadFromPath(r *http.Request) (*store.Upload, error) {
	id, err := pathInt(r, "upload_id")
	if err != nil {
		return nil, err
	}
	upload, err := s.db.UploadByID(r.Context(), id)
	if err == store.ErrNotFound {
		return nil, errorf(http.StatusNotFound, "Upload not found")
	}
	return upload, err
}

func (s *Server) updateUpload(w http.ResponseWriter, r *http.Request) error {
	user, err := s.loggedInUser(w, r)
	if err != nil {
		return err
	}
	p := &params{}
	if _, err := pathInt(r, "upload_id"); err != nil {
		p.errs = append(p.errs, err.(validationErrors)...)
	}
	body := readJSON(r, p)
	filename := body.OptString("filename", 3, 255)
	public := body.OptBool("public")
	docID := body.OptInt("doc_id")
	if err := p.err(); err != nil {
		return err
	}
	upload, err := s.uploadFromPath(r)
	if err != nil {
		return err
	}
	if !user.CanEdit() {
		return errorf(http.StatusForbidden, "You do not have permission to update uploads")
	}
	if public != nil {
		upload.Public = *public
	}
	if filename != nil {
		name := sanitizeFilename(*filename)
		if maxLen := s.settings.MaxUploadFilenameLength; len([]rune(name)) > maxLen {
			return errorf(http.StatusBadRequest, "Filename is too long. Maximum length is %d characters", maxLen)
		}
		extension := func(n string) string { return strings.ToLower(n[strings.LastIndex(n, ".")+1:]) }
		if extension(upload.Filename) != extension(name) {
			return errorf(http.StatusBadRequest, "File extension cannot be changed")
		}
		upload.Filename = name
	}
	if docID != nil {
		if *docID == 0 {
			// 0 removes the upload from its document
			upload.DocID = nil
		} else {
			doc, err := s.db.DocByID(r.Context(), *docID)
			if err == store.ErrNotFound {
				return errorf(http.StatusBadRequest, "Document not found")
			} else if err != nil {
				return err
			}
			upload.DocID = &doc.ID
			// Uploads attached to a document get its visibility
			upload.Public = doc.Public
		}
	}
	if err := s.db.SaveUpload(r.Context(), upload); err != nil {
		return err
	}
	slog.Info("Upload updated", "id", upload.ID, "user", user.Username)
	writeJSON(w, http.StatusOK, newUploadResponse(upload))
	return nil
}

func (s *Server) deleteUpload(w http.ResponseWriter, r *http.Request) error {
	user, err := s.loggedInUser(w, r)
	if err != nil {
		return err
	}
	upload, err := s.uploadFromPath(r)
	if err != nil {
		return err
	}
	if !user.CanEdit() {
		return errorf(http.StatusForbidden, "You do not have permission to delete uploads")
	}
	if err := s.removeUpload(r, upload); err != nil {
		return err
	}
	slog.Info("Upload deleted", "id", upload.ID, "user", user.Username)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// removeUpload deletes an upload's record and file.
func (s *Server) removeUpload(r *http.Request, upload *store.Upload) error {
	if err := s.db.DeleteUpload(r.Context(), upload.ID); err != nil {
		return err
	}
	err := os.Remove(filepath.Join(s.settings.UploadsDir, upload.StoragePath))
	if err != nil && !os.IsNotExist(err) {
		slog.Error("Deleting uploaded file failed", "error", err)
	}
	return nil
}

var shareRefererRE = regexp.MustCompile(`/_share/([a-zA-Z0-9_-]+)`)

// downloadUpload sends an upload's file. Access is granted if the user is
// logged in, the upload is public, it belongs to a public document, or a valid
// share link of its document is given, with the share_token query parameter
// or in the Referer header.
func (s *Server) downloadUpload(w http.ResponseWriter, r *http.Request) error {
	user, err := s.currentUser(w, r)
	if err != nil {
		return err
	}
	p := &params{}
	if _, err := pathInt(r, "upload_id"); err != nil {
		p.errs = append(p.errs, err.(validationErrors)...)
	}
	query := queryFields(r, p)
	download := query.OptBool("download")
	shareToken := query.OptString("share_token", 0, 0)
	if err := p.err(); err != nil {
		return err
	}
	upload, err := s.uploadFromPath(r)
	if err != nil {
		return err
	}
	if filename := r.PathValue("filename"); filename != "" && filename != upload.Filename {
		return errorf(http.StatusBadRequest, "Incorrect filename")
	}
	token := ""
	if shareToken != nil {
		token = *shareToken
	}
	if token == "" {
		if m := shareRefererRE.FindStringSubmatch(r.Header.Get("Referer")); m != nil {
			token = m[1]
		}
	}
	var doc *store.Doc
	if upload.DocID != nil {
		if doc, err = s.db.DocByID(r.Context(), *upload.DocID); err != nil && err != store.ErrNotFound {
			return err
		}
	}
	hasAccess := user != nil || upload.Public || (doc != nil && doc.Public)
	if !hasAccess && token != "" && doc != nil {
		link, err := s.db.ShareLinkByToken(r.Context(), token)
		if err != nil && err != store.ErrNotFound {
			return err
		}
		if link != nil && link.DocID == doc.ID && !link.IsExpired(time.Now()) {
			hasAccess = true
			if err := s.db.RecordShareLinkAccess(r.Context(), link); err != nil {
				return err
			}
		}
	}
	if !hasAccess {
		return errorf(http.StatusNotFound, "Upload not found")
	}
	disposition := "attachment"
	if download != nil && !*download {
		disposition = "inline"
	}
	return s.serveFile(w, r, filepath.Join(s.settings.UploadsDir, upload.StoragePath),
		upload.ContentType, disposition, upload.Filename)
}

// serveFile sends a file, supporting conditional and range requests.
// The disposition and filename are optional.
func (s *Server) serveFile(w http.ResponseWriter, r *http.Request, path, contentType, disposition, filename string) error {
	extendDeadlines(w)
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		slog.Error("Uploaded file is missing", "path", path)
		return errorf(http.StatusNotFound, "Upload not found")
	} else if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	h := w.Header()
	if !isInlineSafe(contentType) {
		// Other types, like HTML or JavaScript, could run as part of the site
		contentType = "application/octet-stream"
		if disposition == "inline" {
			disposition = "attachment"
		}
	}
	h.Set("Content-Type", mediaTypeWithCharset(contentType))
	// Keeps files like SVG images from running scripts when opened.
	// Chrome won't show PDFs with it.
	if mediaType(contentType) != "application/pdf" {
		h.Set("Content-Security-Policy", contentSecurityPolicy("'none'")+" sandbox;")
	}
	if disposition != "" {
		if quoted := quote(filename); quoted != filename {
			h.Set("Content-Disposition", fmt.Sprintf("%s; filename*=utf-8''%s", disposition, quoted))
		} else {
			h.Set("Content-Disposition", fmt.Sprintf(`%s; filename="%s"`, disposition, filename))
		}
	}
	h.Set("ETag", fmt.Sprintf(`"%x-%x"`, info.ModTime().UnixNano(), info.Size()))
	http.ServeContent(w, r, "", info.ModTime(), f)
	return nil
}

// The server's timeouts for reading a whole request, and for writing the
// response. They are short so that slow clients can't
// hold connections open; requests that send or receive files have longer.
const (
	ReadTimeout  = 30 * time.Second
	WriteTimeout = time.Minute
	fileTimeout  = 10 * time.Minute
)

// extendDeadlines gives a request that sends or receives a file, which may
// be slow, fileTimeout from now to finish, in place of the server's timeouts.
func extendDeadlines(w http.ResponseWriter) {
	rc := http.NewResponseController(w)
	deadline := time.Now().Add(fileTimeout)
	// Not supported by test recorders, which don't have deadlines anyway
	_ = rc.SetReadDeadline(deadline)
	_ = rc.SetWriteDeadline(deadline)
}

// mediaType gets the lowercase media type of a content type, without parameters.
func mediaType(contentType string) string {
	t, _, _ := strings.Cut(contentType, ";")
	return strings.ToLower(strings.TrimSpace(t))
}

// isInlineSafe reports whether files of the content type can be served as
// that type, and shown in the browser, without being able to run scripts in the site.
func isInlineSafe(contentType string) bool {
	t := mediaType(contentType)
	for _, prefix := range []string{"image/", "video/", "audio/"} {
		if strings.HasPrefix(t, prefix) {
			return true
		}
	}
	return t == "application/pdf" || t == "text/plain"
}

// mediaTypeWithCharset adds the charset to text media types, like Starlette.
func mediaTypeWithCharset(t string) string {
	if strings.HasPrefix(t, "text/") && !strings.Contains(t, "charset") {
		return t + "; charset=utf-8"
	}
	return t
}

// serveBytes sends content from memory, supporting conditional requests.
func serveBytes(w http.ResponseWriter, r *http.Request, content []byte, contentType string) {
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("ETag", etag(string(content)))
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(content))
}
