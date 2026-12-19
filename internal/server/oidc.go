package server

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"github.com/merlinz01/gnotus/internal/signer"
	"github.com/merlinz01/gnotus/internal/store"
)

const (
	oidcLoginPath    = "/_oidc/login"
	oidcCallbackPath = "/_oidc/callback"
	// The cookie that keeps the login's state while the user is at the
	// provider. Only the callback needs it.
	oidcCookie     = "gnotus_oidc"
	oidcCookiePath = "/_oidc/"
	oidcLoginTime  = 10 * time.Minute
)

// oidcClient talks to the OpenID Connect provider, which it discovers on the
// first login, so the server starts even if the provider is down.
type oidcClient struct {
	mu       sync.Mutex
	provider *oidc.Provider
	// HTTP client for requests to the provider; tests replace it
	httpClient *http.Client
}

func (s *Server) oidcProvider() (*oidc.Provider, error) {
	s.oidc.mu.Lock()
	defer s.oidc.mu.Unlock()
	if s.oidc.provider == nil {
		provider, err := oidc.NewProvider(oidc.ClientContext(context.Background(), s.oidcHTTPClient()),
			s.settings.OIDCIssuer)
		if err != nil {
			return nil, err
		}
		s.oidc.provider = provider
	}
	return s.oidc.provider, nil
}

func (s *Server) oidcHTTPClient() *http.Client {
	if s.oidc.httpClient != nil {
		return s.oidc.httpClient
	}
	return &http.Client{Timeout: 10 * time.Second}
}

func (s *Server) oauth2Config(provider *oidc.Provider) *oauth2.Config {
	return &oauth2.Config{
		ClientID:     s.settings.OIDCClientID,
		ClientSecret: s.settings.OIDCClientSecret,
		Endpoint:     provider.Endpoint(),
		RedirectURL:  s.settings.BaseURL + oidcCallbackPath,
		Scopes:       []string{oidc.ScopeOpenID, "profile", "email"},
	}
}

// oidcLoginState is kept in the state cookie during a login.
type oidcLoginState struct {
	State    string `json:"state"`
	Nonce    string `json:"nonce"`
	Verifier string `json:"verifier"`
	Next     string `json:"next"`
}

func (s *Server) oidcSigner() *signer.Signer {
	return signer.New(s.settings.SessionSecretKey, "gnotus.oidc")
}

func (s *Server) oidcCookieAttrs() string {
	// Lax, so the browser sends it when the provider sends the user back
	attrs := "; Path=" + oidcCookiePath + "; HttpOnly; SameSite=Lax"
	if s.settings.SessionHTTPSOnly {
		attrs += "; Secure"
	}
	return attrs
}

func randomString() string {
	b := make([]byte, 32)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// oidcLogin sends the user to the provider to log in.
func (s *Server) oidcLogin(w http.ResponseWriter, r *http.Request) error {
	if !s.settings.OIDCEnabled() {
		return errorf(http.StatusNotFound, "Not Found")
	}
	provider, err := s.oidcProvider()
	if err != nil {
		slog.Error("Couldn't reach the OpenID Connect provider", "error", err)
		return s.oidcFailed(w, r, http.StatusBadGateway,
			fmt.Sprintf("Logging in with %s isn't working right now. Please try again later.", s.settings.OIDCName))
	}
	state := oidcLoginState{
		State:    randomString(),
		Nonce:    randomString(),
		Verifier: oauth2.GenerateVerifier(),
		Next:     safeNextPath(r.URL.Query().Get("next")),
	}
	data, err := json.Marshal(state)
	if err != nil {
		return err
	}
	value := s.oidcSigner().SignTimestamped(base64.RawURLEncoding.EncodeToString(data), time.Now())
	h := w.Header()
	h.Add("Set-Cookie", fmt.Sprintf("%s=%s; Max-Age=%d%s", oidcCookie, value,
		int(oidcLoginTime.Seconds()), s.oidcCookieAttrs()))
	h.Set("Cache-Control", "no-store")
	url := s.oauth2Config(provider).AuthCodeURL(state.State, oidc.Nonce(state.Nonce),
		oauth2.S256ChallengeOption(state.Verifier))
	redirect(w, url, http.StatusSeeOther)
	return nil
}

// oidcLoginError is a reason the login failed, which the user is shown.
type oidcLoginError struct {
	status  int
	message string
	// Logged, not shown
	reason string
}

func (e *oidcLoginError) Error() string { return e.reason }

// oidcCallback logs in the user the provider sent back.
func (s *Server) oidcCallback(w http.ResponseWriter, r *http.Request) error {
	if !s.settings.OIDCEnabled() {
		return errorf(http.StatusNotFound, "Not Found")
	}
	// The state is for this one attempt
	w.Header().Add("Set-Cookie", oidcCookie+"=; Max-Age=0"+s.oidcCookieAttrs())
	w.Header().Set("Cache-Control", "no-store")
	user, next, username, err := s.oidcUser(r)
	if le, ok := errors.AsType[*oidcLoginError](err); ok {
		slog.Error("Login failed", "user", username, "reason", le.reason, "method", "oidc")
		return s.oidcFailed(w, r, le.status, le.message)
	} else if err != nil {
		return err
	}
	sess := getSession(r)
	sess.UserID = user.ID
	sess.Version = user.SessionVersion
	sess.modified = true
	slog.Info("User logged in", "user", user.Username, "method", "oidc")
	s.deleteCSRFCookie(w.Header())
	// The session cookie may be SameSite=Strict, and browsers don't send those
	// with the rest of the redirects that came from the provider, so this page
	// goes on to the next one itself
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	return oidcDoneTemplate.Execute(w, next)
}

var oidcDoneTemplate = template.Must(template.New("").Parse(`<!DOCTYPE html>
<html>
<head>
<meta charset="utf-8">
<meta http-equiv="refresh" content="0; url={{ . }}">
<title>Logged in</title>
</head>
<body><p>Logged in. <a href="{{ . }}">Continue</a></p></body>
</html>
`))

// oidcUser checks the provider's answer and gets the user it's for, the page
// to go to next and the username, if it got that far.
func (s *Server) oidcUser(r *http.Request) (*store.User, string, string, error) {
	name := s.settings.OIDCName
	tryAgain := &oidcLoginError{status: http.StatusBadRequest,
		message: "The login didn't work, as it took too long or was started in another browser. Please try again."}
	query := r.URL.Query()
	if e := query.Get("error"); e != "" {
		return nil, "", "", &oidcLoginError{status: http.StatusForbidden,
			message: fmt.Sprintf("%s didn't log you in.", name),
			reason:  "provider error: " + e + ": " + query.Get("error_description")}
	}
	c, err := r.Cookie(oidcCookie)
	if err != nil {
		tryAgain.reason = "no state cookie"
		return nil, "", "", tryAgain
	}
	data, err := s.oidcSigner().UnsignTimestamped(c.Value, oidcLoginTime, time.Now())
	var state oidcLoginState
	if err == nil {
		var decoded []byte
		if decoded, err = base64.RawURLEncoding.DecodeString(data); err == nil {
			err = json.Unmarshal(decoded, &state)
		}
	}
	if err != nil {
		tryAgain.reason = "invalid state cookie: " + err.Error()
		return nil, "", "", tryAgain
	}
	if subtle.ConstantTimeCompare([]byte(query.Get("state")), []byte(state.State)) != 1 {
		tryAgain.reason = "state mismatch"
		return nil, "", "", tryAgain
	}

	providerFailed := &oidcLoginError{status: http.StatusBadGateway,
		message: fmt.Sprintf("Logging in with %s isn't working right now. Please try again later.", name)}
	provider, err := s.oidcProvider()
	if err != nil {
		providerFailed.reason = "discovery: " + err.Error()
		return nil, "", "", providerFailed
	}
	ctx := context.WithValue(r.Context(), oauth2.HTTPClient, s.oidcHTTPClient())
	token, err := s.oauth2Config(provider).Exchange(ctx, query.Get("code"), oauth2.VerifierOption(state.Verifier))
	if err != nil {
		providerFailed.reason = "token exchange: " + err.Error()
		return nil, "", "", providerFailed
	}
	rawIDToken, _ := token.Extra("id_token").(string)
	idToken, err := provider.Verifier(&oidc.Config{ClientID: s.settings.OIDCClientID}).Verify(ctx, rawIDToken)
	if err != nil {
		providerFailed.reason = "ID token: " + err.Error()
		return nil, "", "", providerFailed
	}
	if subtle.ConstantTimeCompare([]byte(idToken.Nonce), []byte(state.Nonce)) != 1 {
		tryAgain.reason = "nonce mismatch"
		return nil, "", "", tryAgain
	}
	var claims map[string]any
	if err := idToken.Claims(&claims); err != nil {
		return nil, "", "", err
	}
	claim := s.settings.OIDCUsernameClaim
	username, _ := claims[claim].(string)
	// An unverified email address could be anyone's, as could the account it matches
	if claim == "email" && claims["email_verified"] != true && claims["email_verified"] != "true" {
		username = ""
	}

	user, err := s.db.UserByOIDCSubject(r.Context(), idToken.Issuer, idToken.Subject)
	linked := err == nil
	if err == store.ErrNotFound {
		if username == "" {
			return nil, "", "", &oidcLoginError{status: http.StatusForbidden,
				message: fmt.Sprintf("%s didn't give a username to log in with.", name),
				reason:  "no " + claim + " claim"}
		}
		user, err = s.db.UserByUsername(r.Context(), username)
		if err == store.ErrNotFound {
			return nil, "", username, &oidcLoginError{status: http.StatusForbidden,
				message: fmt.Sprintf("There's no account here for %s. Ask an admin to create one with that username.", username),
				reason:  "User does not exist"}
		}
	}
	if err != nil {
		return nil, "", username, err
	}
	if !user.IsActive {
		return nil, "", username, &oidcLoginError{status: http.StatusForbidden,
			message: "Your account is deactivated.", reason: "User account is deactivated"}
	}
	if !linked {
		// The first login links the account, so it keeps working if either username changes
		if _, err := s.db.OIDCSubject(r.Context(), user.ID, idToken.Issuer); err == nil {
			return nil, "", username, &oidcLoginError{status: http.StatusForbidden,
				message: fmt.Sprintf("The account %s is linked to a different %s account.", user.Username, name),
				reason:  "linked to another subject"}
		} else if err != store.ErrNotFound {
			return nil, "", username, err
		}
		if err := s.db.LinkOIDCSubject(r.Context(), user.ID, idToken.Issuer, idToken.Subject); err != nil {
			return nil, "", username, err
		}
		slog.Info("User linked to OpenID Connect account", "user", user.Username, "subject", idToken.Subject)
	}
	return user, state.Next, user.Username, nil
}

// oidcFailed shows why the login failed.
func (s *Server) oidcFailed(w http.ResponseWriter, r *http.Request, status int, message string) error {
	_, _, ctx, err := s.basePage(w, r, r.URL.Path)
	if err != nil {
		return err
	}
	return s.messageResponse(w, r, ctx, "Login failed", message, status)
}
