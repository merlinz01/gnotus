package store

import (
	"encoding/json"
	"time"
)

// Role is a user's role.
type Role int

const (
	RoleUser   Role = 1
	RoleAdmin  Role = 2
	RoleViewer Role = 3
)

// Valid reports whether the role is one of the defined roles.
func (r Role) Valid() bool {
	return r == RoleUser || r == RoleAdmin || r == RoleViewer
}

// Name gets the role's display name.
func (r Role) Name() string {
	switch r {
	case RoleUser:
		return "User"
	case RoleAdmin:
		return "Admin"
	case RoleViewer:
		return "Viewer"
	}
	return ""
}

// Roles lists the roles in the order they're shown.
var Roles = []Role{RoleUser, RoleAdmin, RoleViewer}

// CanEdit reports whether the role may edit documents and manage uploads and share links.
func (r Role) CanEdit() bool { return r == RoleAdmin || r == RoleUser }

// IsAdmin reports whether the role may manage users and site settings.
func (r Role) IsAdmin() bool { return r == RoleAdmin }

// User is a user account.
type User struct {
	ID           int64
	Username     string
	PasswordHash string
	Role         Role
	IsActive     bool
	// SessionVersion is increased to end the user's sessions
	SessionVersion int64
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

func (u *User) CanEdit() bool { return u != nil && u.Role.CanEdit() }
func (u *User) IsAdmin() bool { return u != nil && u.Role.IsAdmin() }

// Subtitle is a heading of a document, linked to by its hash.
type Subtitle struct {
	Title string `json:"title"`
	Hash  string `json:"hash"`
}

// Doc is a document. The home page is the document without a parent.
type Doc struct {
	ID          int64
	ParentID    *int64
	Title       string
	Slug        string
	URLPath     string
	Public      bool
	Subtitles   []Subtitle
	Markdown    string
	HTML        string
	Summary     *string
	UpdatedByID *int64
	Order       int
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// IsHome reports whether the document is the home page.
func (d *Doc) IsHome() bool { return d.ParentID == nil }

func (d *Doc) subtitlesJSON() (string, error) {
	subtitles := d.Subtitles
	if subtitles == nil {
		subtitles = []Subtitle{}
	}
	b, err := json.Marshal(subtitles)
	return string(b), err
}

// Revision is a saved version of a document's content.
type Revision struct {
	ID          int64
	DocID       int64
	Markdown    string
	HTML        string
	CreatedByID *int64
	CreatedAt   time.Time
	// The creator, if loaded and not deleted
	CreatedBy *User
}

// Upload is an uploaded file, stored in the uploads directory.
type Upload struct {
	ID          int64
	Filename    string
	ContentType string
	Size        int64
	Public      bool
	StoragePath string
	CreatedByID *int64
	DocID       *int64
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// ShareLink is a link that gives access to a document without logging in.
type ShareLink struct {
	ID             int64
	Token          string
	DocID          int64
	CreatedByID    *int64
	ExpiresAt      *time.Time
	LastAccessedAt *time.Time
	AccessCount    int
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// IsExpired reports whether the link has expired.
func (l *ShareLink) IsExpired(now time.Time) bool {
	return l.ExpiresAt != nil && now.After(*l.ExpiresAt)
}
