package server

import (
	"context"
	"embed"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/merlinz01/gnotus/internal/config"
	"github.com/merlinz01/gnotus/internal/password"
	"github.com/merlinz01/gnotus/internal/store"
)

//go:embed sample
var sampleFiles embed.FS

// SampleUser is a user of the sample data.
type SampleUser struct {
	Username string
	Role     store.Role
	IsActive bool
}

var sampleUsers = []SampleUser{
	{"admin", store.RoleAdmin, true},
	{"editor", store.RoleUser, true},
	{"viewer", store.RoleViewer, true},
	{"former", store.RoleUser, false},
}

// sampleDoc is a document of the sample data. Its content is in
// sample/<path>.md, by the last of the authors. Earlier authors wrote earlier
// versions, in sample/<path>.<n>.md, from 1.
type sampleDoc struct {
	path    string
	title   string
	public  bool
	authors []string
}

var sampleDocs = []sampleDoc{
	{"", "Home", true, []string{"admin"}},
	{"getting-started", "Getting started", true, []string{"admin"}},
	{"getting-started/installation", "Installation", true, []string{"editor", "admin"}},
	{"getting-started/configuration", "Configuration", true, []string{"admin"}},
	{"getting-started/faq", "Frequently asked questions", true, []string{"editor"}},
	{"handbook", "Team handbook", false, []string{"admin"}},
	{"handbook/onboarding", "Onboarding", false, []string{"former", "editor"}},
	{"handbook/meetings", "Meetings", false, []string{"editor"}},
	{"handbook/meetings/kick-off", "Kick-off meeting", false, []string{"editor"}},
	{"handbook/meetings/release-planning", "Release planning meeting", false, []string{"editor", "admin"}},
	{"handbook/policies", "Policies", false, []string{"admin"}},
	{"projects", "Projects", false, []string{"editor"}},
	{"projects/website-redesign", "Website redesign", false, []string{"editor", "admin", "editor"}},
	{"projects/greenhouse-sensors", "Greenhouse sensors", false, []string{"editor"}},
	{"release-notes", "Release notes", true, []string{"admin"}},
	{"release-notes/3-1", "Version 3.1", true, []string{"admin"}},
	{"release-notes/3-2", "Version 3.2", true, []string{"editor", "admin"}},
}

// sampleUploads are files in sample/uploads attached to sample documents,
// which link to them with {{upload:<filename>}} in place of their ID.
var sampleUploads = []struct{ doc, filename, contentType string }{
	{"projects/website-redesign", "homepage-mockup.png", "image/png"},
	{"handbook/meetings/release-planning", "agenda.txt", "text/plain"},
}

// The site name of the sample data
const sampleSiteName = "Larkspur Studio (fictional sample)"

// The private document that the sample share link is for
const sampleSharedDoc = "handbook/meetings/release-planning"

// SampleData is what CreateSampleData made.
type SampleData struct {
	Users        []SampleUser
	ShareLinkURL string
}

// CreateSampleData fills a new database with users, documents and their
// history, uploads and a share link, for trying out and testing Gnotus.
// The users all have the given password.
func CreateSampleData(ctx context.Context, settings *config.Settings, db *store.DB, pw string) (*SampleData, error) {
	if n, err := db.CountUsers(ctx); err != nil {
		return nil, err
	} else if n > 0 {
		return nil, fmt.Errorf("the database already has users")
	}
	// Spread the history over the past few weeks
	oldNow := db.Now
	clock := oldNow().Add(-30 * 24 * time.Hour)
	db.Now = func() time.Time {
		clock = clock.Add(7*time.Hour + 13*time.Minute)
		if now := oldNow(); clock.After(now) {
			clock = now
		}
		return clock
	}
	defer func() { db.Now = oldNow }()

	hash := password.Hash(pw)
	users := map[string]*store.User{}
	for _, u := range sampleUsers {
		user := &store.User{Username: u.Username, PasswordHash: hash, Role: u.Role, IsActive: u.IsActive}
		if err := db.CreateUser(ctx, user); err != nil {
			return nil, err
		}
		users[u.Username] = user
	}

	// Shown on every page, so nobody takes the sample for real
	if err := db.SetSetting(ctx, "site_name", sampleSiteName); err != nil {
		return nil, err
	}

	docs := map[string]*store.Doc{}
	order := map[string]int{}
	for _, sd := range sampleDocs {
		doc, err := createSampleDoc(ctx, settings, db, sd, docs, order, users)
		if err != nil {
			return nil, fmt.Errorf("creating %q: %w", sd.title, err)
		}
		docs[sd.path] = doc
	}

	link := &store.ShareLink{Token: newShareToken(), DocID: docs[sampleSharedDoc].ID, CreatedByID: &users["editor"].ID}
	if err := db.CreateShareLink(ctx, link); err != nil {
		return nil, err
	}
	return &SampleData{Users: sampleUsers, ShareLinkURL: settings.BaseURL + "/_share/" + link.Token}, nil
}

// createSampleDoc adds a sample document, its uploads and its versions.
func createSampleDoc(ctx context.Context, settings *config.Settings, db *store.DB, sd sampleDoc,
	docs map[string]*store.Doc, order map[string]int, users map[string]*store.User) (*store.Doc, error) {
	var doc *store.Doc
	if sd.path == "" {
		home, err := db.HomeDoc(ctx)
		if err != nil {
			return nil, err
		}
		doc = home
		doc.Title = sd.title
		doc.Public = sd.public
	} else {
		parentPath, slug := "", sd.path
		if i := strings.LastIndex(sd.path, "/"); i >= 0 {
			parentPath, slug = sd.path[:i], sd.path[i+1:]
		}
		parent, ok := docs[parentPath]
		if !ok {
			return nil, fmt.Errorf("no parent %q", parentPath)
		}
		if err := validateSlug(slug); err != nil {
			return nil, err
		}
		urlpath := parent.URLPath + "/" + slug
		if parent.IsHome() {
			if err := validateTopLevelSlug(slug); err != nil {
				return nil, err
			}
			urlpath = "/" + slug
		}
		doc = &store.Doc{
			ParentID: &parent.ID, Title: sd.title, Slug: slug, URLPath: urlpath, Public: sd.public,
			Subtitles: []store.Subtitle{}, UpdatedByID: &users[sd.authors[0]].ID, Order: order[parentPath],
		}
		order[parentPath]++
		if err := db.CreateDoc(ctx, doc); err != nil {
			return nil, err
		}
	}

	// The documents link to their uploads with {{upload:<filename>}} in place of the ID
	var replacements []string
	for _, su := range sampleUploads {
		if su.doc != sd.path {
			continue
		}
		content, err := sampleFiles.ReadFile("sample/uploads/" + su.filename)
		if err != nil {
			return nil, err
		}
		upload, err := createSampleUpload(ctx, settings, db, doc, su.filename, su.contentType, content)
		if err != nil {
			return nil, err
		}
		replacements = append(replacements, "{{upload:"+su.filename+"}}", strconv.FormatInt(upload.ID, 10))
	}
	replacer := strings.NewReplacer(replacements...)

	name := sd.path
	if name == "" {
		name = "home"
	}
	for i, author := range sd.authors {
		file := fmt.Sprintf("sample/%s.%d.md", name, i+1)
		if i == len(sd.authors)-1 {
			file = "sample/" + name + ".md"
		}
		content, err := sampleFiles.ReadFile(file)
		if err != nil {
			return nil, err
		}
		doc.Markdown = replacer.Replace(string(content))
		doc.UpdatedByID = &users[author].ID
		updateContent(doc)
		if err := db.UpdateDoc(ctx, doc, store.UpdateDocOptions{SaveRevision: true}); err != nil {
			return nil, err
		}
	}
	return doc, nil
}

// createSampleUpload saves a file attached to a sample document.
func createSampleUpload(ctx context.Context, settings *config.Settings, db *store.DB, doc *store.Doc,
	filename, contentType string, content []byte) (*store.Upload, error) {
	if err := os.MkdirAll(settings.UploadsDir, 0o755); err != nil {
		return nil, err
	}
	storagePath := generateStoragePath(filename[strings.LastIndex(filename, ".")+1:])
	if err := os.WriteFile(filepath.Join(settings.UploadsDir, storagePath), content, 0o644); err != nil {
		return nil, err
	}
	upload := &store.Upload{
		Filename: filename, ContentType: contentType, Size: int64(len(content)), Public: doc.Public,
		StoragePath: storagePath, CreatedByID: doc.UpdatedByID, DocID: &doc.ID,
	}
	if err := db.CreateUpload(ctx, upload); err != nil {
		os.Remove(filepath.Join(settings.UploadsDir, storagePath))
		return nil, err
	}
	return upload, nil
}
