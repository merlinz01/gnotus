// Package dump exports the documents as Markdown files.
package dump

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/merlinz01/gnotus/internal/store"
)

// Options select what to dump.
type Options struct {
	PublicOnly         bool
	IncludeRevisions   bool
	IncludeAttachments bool
	UploadsDir         string
}

func isoformat(t interface{ Format(string) string }) string {
	s := t.Format("2006-01-02T15:04:05.000000-07:00")
	// Like Python, leave out the fraction when it's zero
	return strings.Replace(s, ".000000", "", 1)
}

// docPath gets the path of a document's file without the extension,
// relative to the dump's root.
func docPath(d *store.Doc) string {
	p := strings.TrimPrefix(d.URLPath, "/")
	if p == "" {
		return "index"
	}
	return p
}

func docContent(d *store.Doc, updatedBy *store.User) string {
	var b strings.Builder
	b.WriteString("---\n")
	fmt.Fprintf(&b, "id: %d\n", d.ID)
	fmt.Fprintf(&b, "title: %q\n", d.Title)
	fmt.Fprintf(&b, "slug: %s\n", d.Slug)
	fmt.Fprintf(&b, "urlpath: %s\n", d.URLPath)
	fmt.Fprintf(&b, "public: %s\n", pyBool(d.Public))
	if d.ParentID != nil {
		fmt.Fprintf(&b, "parent_id: %d\n", *d.ParentID)
	} else {
		b.WriteString("parent_id:\n")
	}
	fmt.Fprintf(&b, "created_at: %s\n", isoformat(d.CreatedAt.UTC()))
	fmt.Fprintf(&b, "updated_at: %s\n", isoformat(d.UpdatedAt.UTC()))
	username := ""
	if updatedBy != nil {
		fmt.Fprintf(&b, "updated_by_id: %d\n", updatedBy.ID)
		username = updatedBy.Username
	} else {
		b.WriteString("updated_by_id:\n")
	}
	fmt.Fprintf(&b, "updated_by_username: %q\n", username)
	fmt.Fprintf(&b, "order: %d\n", d.Order)
	b.WriteString("---\n\n")
	fmt.Fprintf(&b, "# %s\n\n", d.Title)
	b.WriteString(d.Markdown)
	return b.String()
}

func revisionContent(r *store.Revision) string {
	var b strings.Builder
	b.WriteString("---\n")
	fmt.Fprintf(&b, "id: %d\n", r.ID)
	fmt.Fprintf(&b, "doc_id: %d\n", r.DocID)
	fmt.Fprintf(&b, "created_at: %s\n", isoformat(r.CreatedAt.UTC()))
	username := ""
	if r.CreatedBy != nil {
		fmt.Fprintf(&b, "created_by_id: %d\n", r.CreatedBy.ID)
		username = r.CreatedBy.Username
	} else {
		b.WriteString("created_by_id: \n")
	}
	fmt.Fprintf(&b, "created_by_username: %q\n", username)
	b.WriteString("---\n\n")
	b.WriteString(r.Markdown)
	return b.String()
}

func pyBool(b bool) string {
	if b {
		return "True"
	}
	return "False"
}

// writer writes the files of a dump.
type writer interface {
	WriteFile(name string, content []byte) error
	CopyFile(name, source string) error
}

func dump(ctx context.Context, db *store.DB, w writer, opts Options) error {
	docs, err := db.AllDocs(ctx, opts.PublicOnly)
	if err != nil {
		return err
	}
	users := map[int64]*store.User{}
	for _, d := range docs {
		var updatedBy *store.User
		if d.UpdatedByID != nil {
			if u, ok := users[*d.UpdatedByID]; ok {
				updatedBy = u
			} else if u, err := db.UserByID(ctx, *d.UpdatedByID); err == nil {
				users[u.ID] = u
				updatedBy = u
			} else if err != store.ErrNotFound {
				return err
			}
		}
		base := docPath(d)
		if err := w.WriteFile(base+".md", []byte(docContent(d, updatedBy))); err != nil {
			return err
		}
		if opts.IncludeRevisions {
			revisions, err := db.AllRevisions(ctx, d.ID)
			if err != nil {
				return err
			}
			for _, r := range revisions {
				name := base + "__revisions/" + r.CreatedAt.UTC().Format("20060102150405") + ".md"
				if err := w.WriteFile(name, []byte(revisionContent(r))); err != nil {
					return err
				}
			}
		}
		if opts.IncludeAttachments {
			uploads, err := db.DocUploads(ctx, d.ID)
			if err != nil {
				return err
			}
			for _, u := range uploads {
				name := base + "__attachments/" + u.Filename
				if err := w.CopyFile(name, filepath.Join(opts.UploadsDir, u.StoragePath)); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

type dirWriter struct{ root string }

func (w dirWriter) path(name string) (string, error) {
	p := filepath.Join(w.root, filepath.FromSlash(path.Clean("/"+name)))
	return p, os.MkdirAll(filepath.Dir(p), 0o755)
}

func (w dirWriter) WriteFile(name string, content []byte) error {
	p, err := w.path(name)
	if err != nil {
		return err
	}
	return os.WriteFile(p, content, 0o644)
}

func (w dirWriter) CopyFile(name, source string) error {
	p, err := w.path(name)
	if err != nil {
		return err
	}
	src, err := os.Open(source)
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := os.Create(p)
	if err != nil {
		return err
	}
	if _, err := io.Copy(dst, src); err != nil {
		dst.Close()
		return err
	}
	if err := dst.Close(); err != nil {
		return err
	}
	if info, err := src.Stat(); err == nil {
		_ = os.Chtimes(p, info.ModTime(), info.ModTime()) // Keeping the time is optional
	}
	return nil
}

// ToDir dumps the documents to Markdown files in a directory.
func ToDir(ctx context.Context, db *store.DB, dir string, opts Options) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return dump(ctx, db, dirWriter{dir}, opts)
}

type zipWriter struct{ zw *zip.Writer }

func (w zipWriter) WriteFile(name string, content []byte) error {
	f, err := w.zw.Create(name)
	if err != nil {
		return err
	}
	_, err = f.Write(content)
	return err
}

func (w zipWriter) CopyFile(name, source string) error {
	src, err := os.Open(source)
	if err != nil {
		return err
	}
	defer src.Close()
	f, err := w.zw.Create(name)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, src)
	return err
}

// ToZip dumps the documents to Markdown files in a zip file.
func ToZip(ctx context.Context, db *store.DB, zipPath string, opts Options) error {
	f, err := os.Create(zipPath)
	if err != nil {
		return err
	}
	zw := zip.NewWriter(f)
	if err := dump(ctx, db, zipWriter{zw}, opts); err != nil {
		zw.Close()
		f.Close()
		return err
	}
	if err := zw.Close(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// ToSingleFile dumps all documents to a single Markdown file in the order of
// the document tree, for LLMs.
func ToSingleFile(ctx context.Context, db *store.DB, filePath string, publicOnly bool) error {
	content, err := SingleFile(ctx, db, publicOnly)
	if err != nil {
		return err
	}
	return os.WriteFile(filePath, []byte(content), 0o644)
}

// SingleFile gets all documents as a single Markdown file in the order of the
// document tree, for LLMs.
func SingleFile(ctx context.Context, db *store.DB, publicOnly bool) (string, error) {
	siteName := "Gnotus"
	if _, err := db.GetSetting(ctx, "site_name", &siteName); err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("# ")
	b.WriteString(siteName)
	b.WriteString("\n\n")
	var writeTree func(parentID *int64) error
	writeTree = func(parentID *int64) error {
		docs, err := db.ChildDocs(ctx, parentID, publicOnly)
		if err != nil {
			return err
		}
		for _, d := range docs {
			b.WriteString(strings.Repeat("=", 80))
			fmt.Fprintf(&b, "\n<!-- path: %s -->\n\n# %s\n\n", d.URLPath, d.Title)
			b.WriteString(d.Markdown)
			b.WriteString("\n\n")
			if err := writeTree(&d.ID); err != nil {
				return err
			}
		}
		return nil
	}
	if err := writeTree(nil); err != nil {
		return "", err
	}
	return b.String(), nil
}
