package server

import (
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/merlinz01/gnotus/internal/password"
	"github.com/merlinz01/gnotus/internal/store"
)

const (
	usernameMinLength = 3
	usernameMaxLength = 50
	passwordMinLength = 8
)

// CheckNewUser checks a new user's username and password with the same rules
// as the API, for creating users outside it.
func CheckNewUser(username, password string) error {
	p := &params{}
	p.checkLength("username", username, usernameMinLength, usernameMaxLength)
	p.checkLength("password", password, passwordMinLength, 0)
	return p.err()
}

type userResponse struct {
	ID        int64      `json:"id"`
	Username  string     `json:"username"`
	Role      store.Role `json:"role"`
	IsActive  bool       `json:"is_active"`
	CreatedAt jsonTime   `json:"created_at"`
	UpdatedAt jsonTime   `json:"updated_at"`
}

func newUserResponse(u *store.User) userResponse {
	return userResponse{
		ID:        u.ID,
		Username:  u.Username,
		Role:      u.Role,
		IsActive:  u.IsActive,
		CreatedAt: jsonTime(u.CreatedAt),
		UpdatedAt: jsonTime(u.UpdatedAt),
	}
}

// role gets a role field, which must be one of the roles.
func (f *fields) role(name string, required bool) *store.Role {
	v, ok := f.get(name, required)
	if !ok || (!required && v.isNull()) {
		return nil
	}
	n, ok := f.p.parseInt(name, v)
	role := store.Role(n)
	if ok && role.Valid() {
		return &role
	}
	if ok {
		f.p.add(name, "must be 1, 2 or 3")
	}
	return nil
}

// keepAnAdmin returns an error if the user is the only active admin,
// so the change would leave no one able to manage the users and settings.
func (s *Server) keepAnAdmin(r *http.Request, user *store.User, change string) error {
	if !user.IsAdmin() || !user.IsActive {
		return nil
	}
	n, err := s.db.OtherActiveAdmins(r.Context(), user.ID)
	if err != nil {
		return err
	}
	if n == 0 {
		return errorf(http.StatusBadRequest, "Cannot %s the only active admin", change)
	}
	return nil
}

// checkPassword checks a user's password, upgrading the hash if it was made
// with other parameters.
func (s *Server) checkPassword(r *http.Request, user *store.User, pw string) bool {
	ok, needsRehash := password.Check(user.PasswordHash, pw)
	if ok && needsRehash {
		if err := s.db.SetPasswordHash(r.Context(), user, password.Hash(pw)); err != nil {
			slog.Error("Updating password hash failed", "user", user.Username, "error", err)
		}
	}
	return ok
}

// login logs in a user with username and password.
func (s *Server) login(w http.ResponseWriter, r *http.Request) error {
	start := time.Now()
	p := &params{}
	body := readJSON(r, p)
	username := body.String("username", 0, 0)
	pw := body.String("password", 0, 0)
	if err := p.err(); err != nil {
		return err
	}
	user, err := s.db.UserByUsername(r.Context(), username)
	reason := ""
	switch {
	case err == store.ErrNotFound:
		reason = "User does not exist"
	case err != nil:
		return err
	case !user.IsActive:
		reason = "User account is deactivated"
	case !s.checkPassword(r, user, pw):
		reason = "Invalid password"
	}
	if reason != "" {
		slog.Error("Login failed", "user", username, "reason", reason)
		// Take the same time whatever the reason, so it can't be told from the timing
		select {
		case <-time.After(time.Second - time.Since(start)):
		case <-r.Context().Done():
		}
		return errorf(http.StatusUnauthorized, "Invalid credentials")
	}
	sess := getSession(r)
	sess.UserID = user.ID
	sess.Version = user.SessionVersion
	sess.modified = true
	slog.Info("User logged in", "user", user.Username)
	// Get a new CSRF token for the session
	s.deleteCSRFCookie(w.Header())
	writeJSON(w, http.StatusOK, map[string]any{"user": newUserResponse(user)})
	return nil
}

// getCurrentUser gets the logged-in user.
func (s *Server) getCurrentUser(w http.ResponseWriter, r *http.Request) error {
	user, err := s.loggedInUser(w, r)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, newUserResponse(user))
	return nil
}

// logout logs out the user.
func (s *Server) logout(w http.ResponseWriter, r *http.Request) error {
	sess := getSession(r)
	slog.Info("User logged out", "user_id", sess.UserID)
	sess.UserID = 0
	sess.Version = 0
	sess.modified = true
	s.deleteCSRFCookie(w.Header())
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) createUser(w http.ResponseWriter, r *http.Request) error {
	current, err := s.loggedInUser(w, r)
	if err != nil {
		return err
	}
	p := &params{}
	body := readJSON(r, p)
	username := body.String("username", usernameMinLength, usernameMaxLength)
	role := body.role("role", true)
	pw := body.String("password", passwordMinLength, 0)
	isActive := body.OptBool("is_active")
	if err := p.err(); err != nil {
		return err
	}
	if !current.IsAdmin() {
		return errorf(http.StatusForbidden, "Only admins can create new users")
	}
	if taken, err := s.db.UsernameTaken(r.Context(), username, 0); err != nil {
		return err
	} else if taken {
		return errorf(http.StatusBadRequest, "Username already exists")
	}
	user := &store.User{
		Username:     username,
		PasswordHash: password.Hash(pw),
		Role:         *role,
		IsActive:     isActive == nil || *isActive,
	}
	if err := s.db.CreateUser(r.Context(), user); err != nil {
		return err
	}
	slog.Info("User created", "user", user.Username, "by", current.Username)
	writeJSON(w, http.StatusCreated, newUserResponse(user))
	return nil
}

// userFromPath gets the user identified in the request path.
func (s *Server) userFromPath(r *http.Request) (*store.User, error) {
	id, err := pathInt(r, "user_id")
	if err != nil {
		return nil, err
	}
	user, err := s.db.UserByID(r.Context(), id)
	if err == store.ErrNotFound {
		return nil, errorf(http.StatusNotFound, "User not found")
	}
	return user, err
}

func (s *Server) updateUser(w http.ResponseWriter, r *http.Request) error {
	current, err := s.loggedInUser(w, r)
	if err != nil {
		return err
	}
	p := &params{}
	if _, err := pathInt(r, "user_id"); err != nil {
		p.errs = append(p.errs, err.(validationErrors)...)
	}
	body := readJSON(r, p)
	username := body.OptString("username", usernameMinLength, usernameMaxLength)
	role := body.role("role", false)
	isActive := body.OptBool("is_active")
	if err := p.err(); err != nil {
		return err
	}
	user, err := s.userFromPath(r)
	if err != nil {
		return err
	}
	if !current.IsAdmin() && user.ID != current.ID {
		return errorf(http.StatusForbidden, "Only admins can update other users")
	}
	if username != nil {
		if taken, err := s.db.UsernameTaken(r.Context(), *username, user.ID); err != nil {
			return err
		} else if taken {
			return errorf(http.StatusBadRequest, "Username already exists")
		}
		user.Username = *username
	}
	if role != nil {
		if !current.IsAdmin() {
			return errorf(http.StatusForbidden, "Only admins can change user roles")
		}
		if *role != store.RoleAdmin {
			if err := s.keepAnAdmin(r, user, "change the role of"); err != nil {
				return err
			}
		}
	}
	deactivated := false
	if isActive != nil {
		if !current.IsAdmin() {
			return errorf(http.StatusForbidden, "Only admins can change user active status")
		}
		if !*isActive {
			if err := s.keepAnAdmin(r, user, "deactivate"); err != nil {
				return err
			}
		}
		deactivated = user.IsActive && !*isActive
	}
	if role != nil {
		user.Role = *role
	}
	if isActive != nil {
		user.IsActive = *isActive
	}
	if err := s.db.SaveUser(r.Context(), user); err != nil {
		return err
	}
	if deactivated {
		// So that reactivating the user doesn't bring back their old sessions
		if err := s.db.EndSessions(r.Context(), user); err != nil {
			return err
		}
	}
	slog.Info("User updated", "user", user.Username, "by", current.Username)
	writeJSON(w, http.StatusOK, newUserResponse(user))
	return nil
}

func (s *Server) changePassword(w http.ResponseWriter, r *http.Request) error {
	current, err := s.loggedInUser(w, r)
	if err != nil {
		return err
	}
	p := &params{}
	if _, err := pathInt(r, "user_id"); err != nil {
		p.errs = append(p.errs, err.(validationErrors)...)
	}
	body := readJSON(r, p)
	oldPassword := body.String("old_password", 0, 0)
	newPassword := body.String("new_password", passwordMinLength, 0)
	if err := p.err(); err != nil {
		return err
	}
	user, err := s.userFromPath(r)
	if err != nil {
		return err
	}
	if !current.IsAdmin() && user.ID != current.ID {
		return errorf(http.StatusForbidden, "Only admins can change other users' passwords")
	}
	// Admins can reset passwords without the old password
	adminReset := oldPassword == "" && current.IsAdmin()
	if !adminReset && !s.checkPassword(r, user, oldPassword) {
		return errorf(http.StatusBadRequest, "Old password is incorrect")
	}
	// Changing the password logs the user out everywhere,
	// except in this session if it's their own
	if err := s.db.ChangePassword(r.Context(), user, password.Hash(newPassword)); err != nil {
		return err
	}
	if user.ID == current.ID {
		sess := getSession(r)
		sess.Version = user.SessionVersion
		sess.modified = true
	}
	slog.Info("Password changed", "user", user.Username, "by", current.Username)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// endSessions logs a user out everywhere, as when they've lost a device.
// An admin ending their own sessions stays logged in where they did it.
func (s *Server) endSessions(w http.ResponseWriter, r *http.Request) error {
	current, err := s.loggedInUser(w, r)
	if err != nil {
		return err
	}
	if _, err := pathInt(r, "user_id"); err != nil {
		return err
	}
	if !current.IsAdmin() {
		return errorf(http.StatusForbidden, "Only admins can end users' sessions")
	}
	user, err := s.userFromPath(r)
	if err != nil {
		return err
	}
	if err := s.db.EndSessions(r.Context(), user); err != nil {
		return err
	}
	if user.ID == current.ID {
		sess := getSession(r)
		sess.Version = user.SessionVersion
		sess.modified = true
	}
	slog.Info("Sessions ended", "user", user.Username, "by", current.Username)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) deleteUser(w http.ResponseWriter, r *http.Request) error {
	current, err := s.loggedInUser(w, r)
	if err != nil {
		return err
	}
	if _, err := pathInt(r, "user_id"); err != nil {
		return err
	}
	if !current.IsAdmin() {
		return errorf(http.StatusForbidden, "Only admins can delete users")
	}
	user, err := s.userFromPath(r)
	if err != nil {
		return err
	}
	if err := s.keepAnAdmin(r, user, "delete"); err != nil {
		return err
	}
	if err := s.db.DeleteUser(r.Context(), user.ID); err != nil {
		return err
	}
	slog.Info("User deleted", "user", user.Username, "id", strconv.FormatInt(user.ID, 10), "by", current.Username)
	w.WriteHeader(http.StatusNoContent)
	return nil
}
