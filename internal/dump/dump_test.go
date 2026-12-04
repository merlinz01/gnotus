package dump

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/merlinz01/gnotus/internal/store"
)

// The time of the database's changes, and how it's written in the dump
var (
	dumpTime    = time.Date(2025, 6, 14, 22, 50, 45, 397159000, time.UTC)
	dumpTimeISO = "2025-06-14T22:50:45.397159+00:00"
)

// dumpSetup opens a database without documents, with an admin user.
func dumpSetup(t *testing.T) (*store.DB, *store.User) {
	t.Helper()
	ctx := context.Background()
	db, err := store.Open(filepath.Join(t.TempDir(), "x.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`DELETE FROM "docs"`); err != nil {
		t.Fatal(err)
	}
	db.Now = func() time.Time { return dumpTime }
	admin := &store.User{Username: "admin", PasswordHash: "admin_password", Role: store.RoleAdmin, IsActive: true}
	if err := db.CreateUser(ctx, admin); err != nil {
		t.Fatal(err)
	}
	return db, admin
}

func dumpCreateDoc(t *testing.T, db *store.DB, d *store.Doc) *store.Doc {
	t.Helper()
	if err := db.CreateDoc(context.Background(), d); err != nil {
		t.Fatal(err)
	}
	return d
}

// dumpCreateDocs creates a document with a child document updated by the user.
func dumpCreateDocs(t *testing.T, db *store.DB, user *store.User) (*store.Doc, *store.Doc) {
	t.Helper()
	doc1 := dumpCreateDoc(t, db, &store.Doc{
		Title: "Test Doc 1", Slug: "test-doc-1", URLPath: "/test-doc-1", Public: true,
		Markdown: "This is a test document.",
	})
	doc2 := dumpCreateDoc(t, db, &store.Doc{
		ParentID: &doc1.ID, Title: "Test Doc 2", Slug: "test-doc-2", URLPath: "/test-doc-1/test-doc-2",
		Public: true, Markdown: "This is another test document.", UpdatedByID: &user.ID,
	})
	return doc1, doc2
}

func dumpExpectDoc1(doc1 *store.Doc) string {
	return fmt.Sprintf(`---
id: %d
title: "Test Doc 1"
slug: test-doc-1
urlpath: /test-doc-1
public: True
parent_id:
created_at: %s
updated_at: %s
updated_by_id:
updated_by_username: ""
order: 0
---

# Test Doc 1

This is a test document.`, doc1.ID, dumpTimeISO, dumpTimeISO)
}

func dumpExpectDoc2(doc1, doc2 *store.Doc, user *store.User) string {
	return fmt.Sprintf(`---
id: %d
title: "Test Doc 2"
slug: test-doc-2
urlpath: /test-doc-1/test-doc-2
public: True
parent_id: %d
created_at: %s
updated_at: %s
updated_by_id: %d
updated_by_username: "%s"
order: 0
---

# Test Doc 2

This is another test document.`, doc2.ID, doc1.ID, dumpTimeISO, dumpTimeISO, user.ID, user.Username)
}

func dumpExpectRevision(r *store.Revision, user *store.User, createdAt string) string {
	return fmt.Sprintf(`---
id: %d
doc_id: %d
created_at: %s
created_by_id: %d
created_by_username: "%s"
---

%s`, r.ID, r.DocID, createdAt, user.ID, user.Username, r.Markdown)
}

// dumpReadFile reads a file of a directory dump, failing the test if it doesn't exist.
func dumpReadFile(t *testing.T, dir, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name)))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func dumpExpectContent(t *testing.T, name, got, want string) {
	t.Helper()
	if got != want {
		t.Fatalf("%s is\n%s\nwant\n%s", name, got, want)
	}
}

func dumpExpectMissing(t *testing.T, dir, name string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(name))); !os.IsNotExist(err) {
		t.Fatalf("%s exists: %v", name, err)
	}
}

// dumpOpenZip opens a zip file, returning its files' names and contents.
func dumpOpenZip(t *testing.T, path string) ([]string, map[string]string) {
	t.Helper()
	zr, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	var names []string
	files := map[string]string{}
	for _, f := range zr.File {
		names = append(names, f.Name)
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		files[f.Name] = string(data)
	}
	return names, files
}

func dumpExpectInZip(t *testing.T, names []string, name string, want bool) {
	t.Helper()
	if slices.Contains(names, name) != want {
		t.Fatalf("%s in zip is %v, want %v: %q", name, !want, want, names)
	}
}

func TestDumpDocs(t *testing.T) {
	db, admin := dumpSetup(t)
	doc1, doc2 := dumpCreateDocs(t, db, admin)
	dir := t.TempDir()
	if err := ToDir(t.Context(), db, dir, Options{}); err != nil {
		t.Fatal(err)
	}
	dumpExpectContent(t, "test-doc-1.md", dumpReadFile(t, dir, "test-doc-1.md"), dumpExpectDoc1(doc1))
	dumpExpectContent(t, "test-doc-1/test-doc-2.md", dumpReadFile(t, dir, "test-doc-1/test-doc-2.md"),
		dumpExpectDoc2(doc1, doc2, admin))
}

func TestDumpDocsWithRevisions(t *testing.T) {
	db, admin := dumpSetup(t)
	doc1 := dumpCreateDoc(t, db, &store.Doc{
		Title: "Test Doc 1", Slug: "test-doc-1", URLPath: "/test-doc-1", Public: true,
		Markdown: "This is a test document.",
	})
	rev1 := &store.Revision{DocID: doc1.ID, Markdown: "This is a test revision.", CreatedByID: &admin.ID}
	if err := db.CreateRevision(t.Context(), rev1); err != nil {
		t.Fatal(err)
	}
	rev2Time := dumpTime.Add(time.Second)
	db.Now = func() time.Time { return rev2Time }
	rev2 := &store.Revision{DocID: doc1.ID, Markdown: "This is an another test revision.", CreatedByID: &admin.ID}
	if err := db.CreateRevision(t.Context(), rev2); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := ToDir(t.Context(), db, dir, Options{IncludeRevisions: true}); err != nil {
		t.Fatal(err)
	}
	dumpExpectContent(t, "test-doc-1.md", dumpReadFile(t, dir, "test-doc-1.md"), dumpExpectDoc1(doc1))
	if info, err := os.Stat(filepath.Join(dir, "test-doc-1__revisions")); err != nil || !info.IsDir() {
		t.Fatalf("no revisions directory: %v", err)
	}
	name := "test-doc-1__revisions/20250614225045.md"
	dumpExpectContent(t, name, dumpReadFile(t, dir, name), dumpExpectRevision(rev1, admin, dumpTimeISO))
	name = "test-doc-1__revisions/20250614225046.md"
	dumpExpectContent(t, name, dumpReadFile(t, dir, name),
		dumpExpectRevision(rev2, admin, "2025-06-14T22:50:46.397159+00:00"))
}

func TestDumpDocsToZip(t *testing.T) {
	db, admin := dumpSetup(t)
	doc1, doc2 := dumpCreateDocs(t, db, admin)
	zipPath := filepath.Join(t.TempDir(), "dump.zip")
	if err := ToZip(t.Context(), db, zipPath, Options{}); err != nil {
		t.Fatal(err)
	}
	names, files := dumpOpenZip(t, zipPath)
	dumpExpectInZip(t, names, "test-doc-1.md", true)
	dumpExpectInZip(t, names, "test-doc-1/test-doc-2.md", true)
	dumpExpectContent(t, "test-doc-1.md", files["test-doc-1.md"], dumpExpectDoc1(doc1))
	dumpExpectContent(t, "test-doc-1/test-doc-2.md", files["test-doc-1/test-doc-2.md"],
		dumpExpectDoc2(doc1, doc2, admin))
}

func TestDumpDocsToZipWithRevisions(t *testing.T) {
	db, admin := dumpSetup(t)
	doc1 := dumpCreateDoc(t, db, &store.Doc{
		Title: "Test Doc 1", Slug: "test-doc-1", URLPath: "/test-doc-1", Public: true,
		Markdown: "This is a test document.",
	})
	rev1 := &store.Revision{DocID: doc1.ID, Markdown: "This is a test revision.", CreatedByID: &admin.ID}
	if err := db.CreateRevision(t.Context(), rev1); err != nil {
		t.Fatal(err)
	}
	zipPath := filepath.Join(t.TempDir(), "dump.zip")
	if err := ToZip(t.Context(), db, zipPath, Options{IncludeRevisions: true}); err != nil {
		t.Fatal(err)
	}
	names, files := dumpOpenZip(t, zipPath)
	dumpExpectInZip(t, names, "test-doc-1.md", true)
	revisionPath := "test-doc-1__revisions/20250614225045.md"
	dumpExpectInZip(t, names, revisionPath, true)
	dumpExpectContent(t, revisionPath, files[revisionPath], dumpExpectRevision(rev1, admin, dumpTimeISO))
}

// dumpCreatePublicAndPrivate creates a public and a private document.
func dumpCreatePublicAndPrivate(t *testing.T, db *store.DB, publicMD, privateMD string) *store.Doc {
	t.Helper()
	doc := dumpCreateDoc(t, db, &store.Doc{
		Title: "Public Doc", Slug: "public-doc", URLPath: "/public-doc", Public: true, Markdown: publicMD,
	})
	dumpCreateDoc(t, db, &store.Doc{
		Title: "Private Doc", Slug: "private-doc", URLPath: "/private-doc", Public: false, Markdown: privateMD,
	})
	return doc
}

func dumpExpectPublicDoc(doc *store.Doc) string {
	return fmt.Sprintf(`---
id: %d
title: "Public Doc"
slug: public-doc
urlpath: /public-doc
public: True
parent_id:
created_at: %s
updated_at: %s
updated_by_id:
updated_by_username: ""
order: 0
---

# Public Doc

This is a public document.`, doc.ID, dumpTimeISO, dumpTimeISO)
}

func TestDumpDocsPublicOnly(t *testing.T) {
	db, _ := dumpSetup(t)
	doc1 := dumpCreatePublicAndPrivate(t, db, "This is a public document.", "This is a private document.")
	dir := t.TempDir()
	if err := ToDir(t.Context(), db, dir, Options{PublicOnly: true}); err != nil {
		t.Fatal(err)
	}
	dumpExpectMissing(t, dir, "private-doc.md")
	dumpExpectContent(t, "public-doc.md", dumpReadFile(t, dir, "public-doc.md"), dumpExpectPublicDoc(doc1))
}

func TestDumpDocsToZipPublicOnly(t *testing.T) {
	db, _ := dumpSetup(t)
	doc1 := dumpCreatePublicAndPrivate(t, db, "This is a public document.", "This is a private document.")
	zipPath := filepath.Join(t.TempDir(), "dump.zip")
	if err := ToZip(t.Context(), db, zipPath, Options{PublicOnly: true}); err != nil {
		t.Fatal(err)
	}
	names, files := dumpOpenZip(t, zipPath)
	dumpExpectInZip(t, names, "public-doc.md", true)
	dumpExpectInZip(t, names, "private-doc.md", false)
	dumpExpectContent(t, "public-doc.md", files["public-doc.md"], dumpExpectPublicDoc(doc1))
}

// dumpCreateAttachment creates a document with an uploaded image in the uploads directory.
func dumpCreateAttachment(t *testing.T, db *store.DB, user *store.User, uploadsDir, storagePath string, content []byte) {
	t.Helper()
	doc := dumpCreateDoc(t, db, &store.Doc{
		Title: "Test Doc", Slug: "test-doc", URLPath: "/test-doc", Public: true,
		Markdown: "This is a test document.",
	})
	if err := os.MkdirAll(uploadsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(uploadsDir, storagePath), content, 0o644); err != nil {
		t.Fatal(err)
	}
	upload := &store.Upload{
		Filename: "image.png", ContentType: "image/png", Size: int64(len(content)), Public: true,
		StoragePath: storagePath, CreatedByID: &user.ID, DocID: &doc.ID,
	}
	if err := db.CreateUpload(t.Context(), upload); err != nil {
		t.Fatal(err)
	}
}

func TestDumpDocsWithAttachments(t *testing.T) {
	db, admin := dumpSetup(t)
	uploadsDir := filepath.Join(t.TempDir(), "uploads")
	dumpCreateAttachment(t, db, admin, uploadsDir, "test_attachment.png", []byte("fake image content"))
	dir := t.TempDir()
	if err := ToDir(t.Context(), db, dir, Options{IncludeAttachments: true, UploadsDir: uploadsDir}); err != nil {
		t.Fatal(err)
	}
	dumpReadFile(t, dir, "test-doc.md")
	dumpExpectContent(t, "test-doc__attachments/image.png",
		dumpReadFile(t, dir, "test-doc__attachments/image.png"), "fake image content")
}

func TestDumpDocsToZipWithAttachments(t *testing.T) {
	db, admin := dumpSetup(t)
	uploadsDir := filepath.Join(t.TempDir(), "uploads")
	dumpCreateAttachment(t, db, admin, uploadsDir, "test_attachment_zip.png", []byte("fake image content for zip"))
	zipPath := filepath.Join(t.TempDir(), "dump.zip")
	if err := ToZip(t.Context(), db, zipPath, Options{IncludeAttachments: true, UploadsDir: uploadsDir}); err != nil {
		t.Fatal(err)
	}
	names, files := dumpOpenZip(t, zipPath)
	dumpExpectInZip(t, names, "test-doc.md", true)
	dumpExpectInZip(t, names, "test-doc__attachments/image.png", true)
	dumpExpectContent(t, "test-doc__attachments/image.png", files["test-doc__attachments/image.png"],
		"fake image content for zip")
}

func dumpExpectContains(t *testing.T, content string, snippets ...string) {
	t.Helper()
	for _, s := range snippets {
		if !strings.Contains(content, s) {
			t.Fatalf("dump doesn't contain %q:\n%s", s, content)
		}
	}
}

func TestDumpToSingleFile(t *testing.T) {
	db, _ := dumpSetup(t)
	dumpCreateDoc(t, db, &store.Doc{
		Title: "First Doc", Slug: "first-doc", URLPath: "/first-doc", Public: true,
		Markdown: "Content of first doc.",
	})
	dumpCreateDoc(t, db, &store.Doc{
		Title: "Second Doc", Slug: "second-doc", URLPath: "/second-doc", Public: true,
		Markdown: "Content of second doc.",
	})
	filePath := filepath.Join(t.TempDir(), "dump.md")
	if err := ToSingleFile(t.Context(), db, filePath, false); err != nil {
		t.Fatal(err)
	}
	content := dumpReadFile(t, filepath.Dir(filePath), "dump.md")
	if !strings.HasPrefix(content, "# Gnotus\n") {
		t.Fatalf("dump doesn't start with the site name:\n%s", content)
	}
	dumpExpectContains(t, content,
		"# First Doc", "<!-- path: /first-doc -->", "Content of first doc.",
		strings.Repeat("=", 80),
		"# Second Doc", "<!-- path: /second-doc -->", "Content of second doc.")
}

func TestDumpToSingleFilePublicOnly(t *testing.T) {
	db, _ := dumpSetup(t)
	dumpCreatePublicAndPrivate(t, db, "Public content.", "Private content.")
	filePath := filepath.Join(t.TempDir(), "dump.md")
	if err := ToSingleFile(t.Context(), db, filePath, true); err != nil {
		t.Fatal(err)
	}
	content := dumpReadFile(t, filepath.Dir(filePath), "dump.md")
	if !strings.HasPrefix(content, "# Gnotus\n") {
		t.Fatalf("dump doesn't start with the site name:\n%s", content)
	}
	dumpExpectContains(t, content, "# Public Doc", "Public content.")
	for _, s := range []string{"Private Doc", "Private content."} {
		if strings.Contains(content, s) {
			t.Fatalf("dump contains %q:\n%s", s, content)
		}
	}
}
