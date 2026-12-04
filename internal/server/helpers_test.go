package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/textproto"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/merlinz01/gnotus/internal/config"
	"github.com/merlinz01/gnotus/internal/markdown"
	"github.com/merlinz01/gnotus/internal/password"
	"github.com/merlinz01/gnotus/internal/store"
)

func TestMain(m *testing.M) {
	// Keep the request and error logs out of the test output
	slog.SetDefault(slog.New(slog.DiscardHandler))
	os.Exit(m.Run())
}

// testEnv is a server with its own database and uploads directory.
type testEnv struct {
	t        *testing.T
	srv      *Server
	db       *store.DB
	settings *config.Settings
	ts       *httptest.Server
}

const testSessionCookie = "session"

// newTestEnv starts a server for a test. The database starts without any
// documents, so tests create the home page they need. The settings can be
// changed before the server is created.
func newTestEnv(t *testing.T, configure ...func(*config.Settings)) *testEnv {
	t.Helper()
	dir := t.TempDir()
	settings := config.Defaults()
	settings.DBURL = "sqlite://" + filepath.Join(dir, "gnotus.db")
	settings.UploadsDir = filepath.Join(dir, "uploads")
	settings.DisableSearch = true
	settings.SessionCookie = testSessionCookie
	settings.SessionHTTPSOnly = false
	settings.LogLevel = "ERROR"
	for _, fn := range configure {
		fn(settings)
	}
	if err := settings.Validate(); err != nil {
		t.Fatal(err)
	}
	path, err := settings.SQLitePath()
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := db.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`DELETE FROM "docs"`); err != nil {
		t.Fatal(err)
	}
	srv, err := New(settings, db)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)
	return &testEnv{t: t, srv: srv, db: db, settings: settings, ts: ts}
}

// createUser adds a user. The password is hashed unless it's empty, in
// which case the hash is invalid, like the Python tests' users without passwords.
func (e *testEnv) createUser(username, pw string, role store.Role) *store.User {
	e.t.Helper()
	hash := username + "_password"
	if pw != "" {
		hash = password.Hash(pw)
	}
	u := &store.User{Username: username, PasswordHash: hash, Role: role, IsActive: true}
	if err := e.db.CreateUser(context.Background(), u); err != nil {
		e.t.Fatal(err)
	}
	return u
}

// The users of the Python tests' fixtures, without usable passwords
func (e *testEnv) admin() *store.User  { return e.createUser("admin", "", store.RoleAdmin) }
func (e *testEnv) user() *store.User   { return e.createUser("user", "", store.RoleUser) }
func (e *testEnv) viewer() *store.User { return e.createUser("viewer", "", store.RoleViewer) }

// insertDoc adds a document as given, without rendering its Markdown.
// The URL path is computed from the parent and slug if it's empty.
func (e *testEnv) insertDoc(d *store.Doc) *store.Doc {
	e.t.Helper()
	ctx := context.Background()
	if d.URLPath == "" {
		switch {
		case d.ParentID == nil:
			d.URLPath = "/"
		default:
			parent, err := e.db.DocByID(ctx, *d.ParentID)
			if err != nil {
				e.t.Fatal(err)
			}
			d.URLPath = strings.TrimSuffix(parent.URLPath, "/") + "/" + d.Slug
			if parent.IsHome() {
				d.URLPath = "/" + d.Slug
			}
		}
	}
	if d.Subtitles == nil {
		d.Subtitles = []store.Subtitle{}
	}
	if err := e.db.CreateDoc(ctx, d); err != nil {
		e.t.Fatal(err)
	}
	e.srv.InvalidateCaches()
	return d
}

// createHome adds the home page.
func (e *testEnv) createHome() *store.Doc {
	return e.insertDoc(&store.Doc{Title: "Home", Public: true})
}

// createDoc adds a document under the parent, rendering its Markdown.
func (e *testEnv) createDoc(parent *store.Doc, title, slug string, public bool, md string) *store.Doc {
	e.t.Helper()
	d := &store.Doc{ParentID: &parent.ID, Title: title, Slug: slug, Public: public, Markdown: md}
	html, subtitles := markdown.Render(md)
	d.HTML = html
	for _, s := range subtitles {
		d.Subtitles = append(d.Subtitles, store.Subtitle(s))
	}
	return e.insertDoc(d)
}

// reloadDoc gets the document's current state from the database.
func (e *testEnv) reloadDoc(id int64) *store.Doc {
	e.t.Helper()
	d, err := e.db.DocByID(context.Background(), id)
	if err != nil {
		e.t.Fatalf("reloading document %d: %v", id, err)
	}
	return d
}

// testClient makes requests to the test server with a cookie jar, sending
// a valid CSRF token like a browser running the app's script would.
type testClient struct {
	env    *testEnv
	jar    *cookiejar.Jar
	client *http.Client
	// Headers sent with every request
	headers http.Header
}

func (e *testEnv) client() *testClient {
	jar, _ := cookiejar.New(nil)
	c := &testClient{env: e, jar: jar, headers: http.Header{}}
	c.client = &http.Client{Jar: jar}
	token := e.srv.newCSRFToken()
	c.setCookie(csrfCookie, token)
	c.headers.Set(csrfHeader, token)
	return c
}

func (c *testClient) baseURL() *url.URL {
	u, _ := url.Parse(c.env.ts.URL)
	return u
}

func (c *testClient) setCookie(name, value string) {
	c.jar.SetCookies(c.baseURL(), []*http.Cookie{{Name: name, Value: value, Path: "/"}})
}

func (c *testClient) deleteCookie(name string) {
	c.jar.SetCookies(c.baseURL(), []*http.Cookie{{Name: name, Value: "", Path: "/", MaxAge: -1}})
}

// cookie gets the value of a cookie, or "" if it isn't set.
func (c *testClient) cookie(name string) string {
	for _, ck := range c.jar.Cookies(c.baseURL()) {
		if ck.Name == name {
			return ck.Value
		}
	}
	return ""
}

// clearCookies removes all cookies, including the CSRF token's.
func (c *testClient) clearCookies() {
	c.jar, _ = cookiejar.New(nil)
	c.client.Jar = c.jar
}

// loginAs makes the client's session that of the user, or logs out for nil.
func (c *testClient) loginAs(u *store.User) *testClient {
	if u == nil {
		c.deleteCookie(testSessionCookie)
		return c
	}
	data := base64.StdEncoding.EncodeToString([]byte(fmt.Sprintf(`{"user_id": %d}`, u.ID)))
	c.setCookie(testSessionCookie, c.env.srv.sessionSigner.SignTimestamped(data, time.Now()))
	return c
}

// testResponse is a response with its body read.
type testResponse struct {
	*http.Response
	Body []byte
	t    *testing.T
}

func (r *testResponse) Text() string { return string(r.Body) }

// JSON decodes the body.
func (r *testResponse) JSON() any {
	r.t.Helper()
	var v any
	if err := json.Unmarshal(r.Body, &v); err != nil {
		r.t.Fatalf("response isn't JSON: %v\n%s", err, r.Body)
	}
	return v
}

// Object decodes the body as a JSON object.
func (r *testResponse) Object() map[string]any {
	r.t.Helper()
	m, ok := r.JSON().(map[string]any)
	if !ok {
		r.t.Fatalf("response isn't a JSON object: %s", r.Body)
	}
	return m
}

// List decodes the body as a JSON array.
func (r *testResponse) List() []any {
	r.t.Helper()
	l, ok := r.JSON().([]any)
	if !ok {
		r.t.Fatalf("response isn't a JSON array: %s", r.Body)
	}
	return l
}

// Detail gets the "detail" of an error response.
func (r *testResponse) Detail() any {
	r.t.Helper()
	return r.Object()["detail"]
}

// expectStatus fails the test unless the response has the status.
func (r *testResponse) expectStatus(status int) *testResponse {
	r.t.Helper()
	if r.StatusCode != status {
		r.t.Fatalf("%s %s: status %d, want %d\n%s", r.Request.Method, r.Request.URL.RequestURI(),
			r.StatusCode, status, truncate(r.Body, 2000))
	}
	return r
}

func truncate(b []byte, n int) string {
	if len(b) > n {
		return string(b[:n]) + "..."
	}
	return string(b)
}

// multipartFile is a file field of a multipart form.
type multipartFile struct {
	Field, Filename, ContentType string
	Content                      []byte
}

// multipartBody is a multipart form with fields and files.
type multipartBody struct {
	Fields map[string]string
	Files  []multipartFile
}

func (m multipartBody) encode() (io.Reader, string) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for k, v := range m.Fields {
		w.WriteField(k, v)
	}
	for _, f := range m.Files {
		h := textproto.MIMEHeader{}
		h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="%s"; filename="%s"`, f.Field, f.Filename))
		if f.ContentType != "" {
			h.Set("Content-Type", f.ContentType)
		}
		part, _ := w.CreatePart(h)
		part.Write(f.Content)
	}
	w.Close()
	return &buf, w.FormDataContentType()
}

// reqOpt changes a request.
type reqOpt func(*http.Request)

// withHeader sets a header of the request.
func withHeader(name, value string) reqOpt {
	return func(r *http.Request) { r.Header.Set(name, value) }
}

// noRedirect marks the request so that redirects aren't followed.
var noRedirect reqOpt = func(r *http.Request) { r.Header.Set("X-Test-No-Redirect", "1") }

// do makes a request. The body may be nil, a string or []byte (sent as is),
// url.Values (sent as a URL-encoded form), multipartBody, or anything else,
// which is sent as JSON. Redirects are followed unless noRedirect is given.
func (c *testClient) do(method, path string, body any, opts ...reqOpt) *testResponse {
	c.env.t.Helper()
	var reader io.Reader
	contentType := ""
	switch b := body.(type) {
	case nil:
	case string:
		reader = strings.NewReader(b)
	case []byte:
		reader = bytes.NewReader(b)
	case url.Values:
		reader, contentType = strings.NewReader(b.Encode()), "application/x-www-form-urlencoded"
	case multipartBody:
		reader, contentType = b.encode()
	default:
		data, err := json.Marshal(b)
		if err != nil {
			c.env.t.Fatal(err)
		}
		reader, contentType = bytes.NewReader(data), "application/json"
	}
	req, err := http.NewRequest(method, c.env.ts.URL+path, reader)
	if err != nil {
		c.env.t.Fatal(err)
	}
	maps.Copy(req.Header, c.headers)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	for _, opt := range opts {
		opt(req)
	}
	client := c.client
	if req.Header.Get("X-Test-No-Redirect") != "" {
		req.Header.Del("X-Test-No-Redirect")
		client = &http.Client{Jar: c.jar, CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}}
	}
	resp, err := client.Do(req)
	if err != nil {
		c.env.t.Fatal(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		c.env.t.Fatal(err)
	}
	return &testResponse{Response: resp, Body: data, t: c.env.t}
}

func (c *testClient) get(path string, opts ...reqOpt) *testResponse {
	c.env.t.Helper()
	return c.do(http.MethodGet, path, nil, opts...)
}

func (c *testClient) post(path string, body any, opts ...reqOpt) *testResponse {
	c.env.t.Helper()
	return c.do(http.MethodPost, path, body, opts...)
}

func (c *testClient) put(path string, body any, opts ...reqOpt) *testResponse {
	c.env.t.Helper()
	return c.do(http.MethodPut, path, body, opts...)
}

func (c *testClient) delete(path string, opts ...reqOpt) *testResponse {
	c.env.t.Helper()
	return c.do(http.MethodDelete, path, nil, opts...)
}

// collapseSpace replaces runs of whitespace with single spaces, and removes
// whitespace between tags, for comparing HTML regardless of its formatting.
func collapseSpace(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	return strings.ReplaceAll(s, "> <", "><")
}

// assertContains fails the test unless the HTML contains the snippet,
// ignoring differences in whitespace.
func assertContains(t *testing.T, html, snippet string) {
	t.Helper()
	if !strings.Contains(collapseSpace(html), collapseSpace(snippet)) {
		t.Fatalf("response doesn't contain %q:\n%s", snippet, truncate([]byte(html), 4000))
	}
}

// assertNotContains fails the test if the HTML contains the snippet,
// ignoring differences in whitespace.
func assertNotContains(t *testing.T, html, snippet string) {
	t.Helper()
	if strings.Contains(collapseSpace(html), collapseSpace(snippet)) {
		t.Fatalf("response contains %q:\n%s", snippet, truncate([]byte(html), 4000))
	}
}
