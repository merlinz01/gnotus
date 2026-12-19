package server

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"net"
	"net/http"
	"net/url"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/merlinz01/gnotus/internal/store"
)

// hookWriter runs functions that change the headers just before they're written.
type hookWriter struct {
	http.ResponseWriter
	hooks   []func(status int, h http.Header)
	written bool
	status  int
	size    int64
}

func (w *hookWriter) WriteHeader(status int) {
	if w.written {
		return
	}
	w.written = true
	w.status = status
	// The innermost middleware's hook runs first, like Starlette's send wrappers
	for _, v := range slices.Backward(w.hooks) {
		v(status, w.Header())
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *hookWriter) Write(b []byte) (int, error) {
	if !w.written {
		w.WriteHeader(http.StatusOK)
	}
	n, err := w.ResponseWriter.Write(b)
	w.size += int64(n)
	return n, err
}

func (w *hookWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// onWriteHeader adds a hook to the response writer, which must have been
// wrapped by the outermost middleware.
func onWriteHeader(w http.ResponseWriter, hook func(status int, h http.Header)) {
	hw := w.(*hookWriter)
	hw.hooks = append(hw.hooks, hook)
}

// logRequests wraps the response writer for the other middleware, logs
// requests and recovers from panics.
func (s *Server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		hw := &hookWriter{ResponseWriter: w}
		defer func() {
			if v := recover(); v != nil {
				if v == http.ErrAbortHandler {
					panic(v)
				}
				slog.Error("Panic while handling request", "method", r.Method, "path", logURI(r.URL),
					"panic", v, "stack", string(debug.Stack()))
				if !hw.written {
					http.Error(hw, "Internal Server Error", http.StatusInternalServerError)
				}
			}
			if r.URL.Path == healthPath && hw.status == http.StatusOK {
				// Health checks would fill the log
				return
			}
			slog.Info("Request", "client", s.clientIP(r), "method", r.Method, "path", logURI(r.URL),
				"status", hw.status, "size", hw.size, "duration", time.Since(start).Round(time.Microsecond))
		}()
		next.ServeHTTP(hw, r)
		if !hw.written {
			hw.WriteHeader(http.StatusOK)
		}
	})
}

// logURI gets the request URI for logs, without share link tokens,
// which give anyone who has them access to a document.
func logURI(u *url.URL) string {
	const redacted = "REDACTED"
	logged := *u
	if rest, ok := strings.CutPrefix(u.Path, "/_share/"); ok && rest != "" {
		logged.Path, logged.RawPath = "/_share/"+redacted, ""
	}
	secrets := []string{"share_token"}
	if u.Path == oidcCallbackPath {
		// The code gets the provider's tokens for the user
		secrets = append(secrets, "code", "state")
	}
	query := u.Query()
	changed := false
	for _, name := range secrets {
		for i := range query[name] {
			query[name][i] = redacted
			changed = true
		}
	}
	if changed {
		logged.RawQuery = query.Encode()
	}
	return logged.RequestURI()
}

// clientIP gets the address of the client. If the proxy headers are trusted,
// it is the last address in the X-Forwarded-For header, which the proxy in
// front of the server added; the earlier ones came from the client, which can
// put anything there.
func (s *Server) clientIP(r *http.Request) string {
	if s.settings.TrustProxyHeaders {
		if values := r.Header.Values("X-Forwarded-For"); len(values) > 0 {
			last := values[len(values)-1]
			if i := strings.LastIndexByte(last, ','); i >= 0 {
				last = last[i+1:]
			}
			if ip := strings.TrimSpace(last); ip != "" {
				return ip
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func contentSecurityPolicy(frameAncestors string) string {
	// Same-origin scripts, styles, images, fonts and connections only.
	// Inline styles are allowed for the configurable site colors,
	// and data URIs for images.
	return "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; " +
		"img-src 'self' data:; connect-src 'self'; font-src 'self'; " +
		"object-src 'none'; frame-ancestors " + frameAncestors + "; base-uri 'self'; " +
		"form-action 'self';"
}

// SecurityHeaders are added to every response.
var SecurityHeaders = map[string]string{
	// Only allow HTTPS for one year. Preloading would need includeSubDomains,
	// which could break other sites on the same domain.
	"Strict-Transport-Security": "max-age=31536000",
	"Content-Security-Policy":   contentSecurityPolicy("'none'"),
	// Other sites get only the origin, not the path or a share link's token
	"Referrer-Policy": "strict-origin-when-cross-origin",
	// Pages opened from other sites can't reach this window, and the reverse
	"Cross-Origin-Opener-Policy":        "same-origin",
	"X-Content-Type-Options":            "nosniff",
	"X-Frame-Options":                   "DENY",
	"X-Permitted-Cross-Domain-Policies": "none",
	"X-Download-Options":                "noopen",
	// Turn off old browsers' XSS filters, which could be used to break pages;
	// the CSP protects against XSS instead
	"X-Xss-Protection": "0",
}

// isEmbeddable reports whether the request is for a page that may be
// embedded in other sites: the ?embed=1 versions of the document pages,
// which have no actions, but not the app's other pages or shared links,
// so they can't be used for clickjacking.
func isEmbeddable(r *http.Request) bool {
	if r.URL.Query().Get(embedParam) != "1" {
		return false
	}
	path := r.URL.Path
	return !strings.HasPrefix(path, "/_") && !strings.HasPrefix(path, "/api/") && path != "/api"
}

// securityHeaders adds the security headers to every response,
// unless the handler has set them.
func (s *Server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		embeddable := len(s.settings.FrameAncestors) > 0 && isEmbeddable(r)
		onWriteHeader(w, func(_ int, h http.Header) {
			for name, value := range SecurityHeaders {
				if embeddable && name == "X-Frame-Options" {
					// It can only allow the same origin, and the CSP takes precedence anyway
					continue
				}
				if embeddable && name == "Content-Security-Policy" {
					value = contentSecurityPolicy(strings.Join(
						append([]string{"'self'"}, s.settings.FrameAncestors...), " "))
				}
				if h.Get(name) == "" {
					h.Set(name, value)
				}
			}
		})
		next.ServeHTTP(w, r)
	})
}

// Paths exempt from rate limiting
var rateLimitExempt = map[string]bool{
	"/api/auth/logout": true,
	// Sent while typing in the editor, which only editors can do
	"/api/docs/preview": true,
}

// RateLimiter keeps sliding-window request counts per client in memory.
// The counts aren't shared between processes, so run a single process.
type RateLimiter struct {
	mu        sync.Mutex
	hits      map[string][]time.Time
	lastPrune time.Time
	// Now gets the current time; tests may replace it.
	Now func() time.Time
}

func newRateLimiter() *RateLimiter {
	return &RateLimiter{hits: map[string][]time.Time{}, lastPrune: time.Now(), Now: time.Now}
}

// Hit counts a request from the client, returning 0 if it's allowed, or the
// number of seconds until it would be if it's over the limit.
func (rl *RateLimiter) Hit(key string, limit int, window time.Duration) int {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	now := rl.Now()
	cutoff := now.Add(-window)
	if now.Sub(rl.lastPrune) > window {
		rl.prune(cutoff, now)
	}
	hits := rl.hits[key]
	for len(hits) > 0 && !hits[0].After(cutoff) {
		hits = hits[1:]
	}
	if len(hits) >= limit {
		rl.hits[key] = hits
		// Retry once enough of the counted requests have left the window
		oldest := hits[len(hits)-limit]
		return max(1, int(math.Ceil(oldest.Add(window).Sub(now).Seconds())))
	}
	rl.hits[key] = append(hits, now)
	return 0
}

func (rl *RateLimiter) prune(cutoff, now time.Time) {
	for key, hits := range rl.hits {
		if len(hits) == 0 || !hits[len(hits)-1].After(cutoff) {
			delete(rl.hits, key)
		}
	}
	rl.lastPrune = now
}

// Reset forgets the counts.
func (rl *RateLimiter) Reset() {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	rl.hits = map[string][]time.Time{}
}

// Count gets the number of counted requests of all clients.
func (rl *RateLimiter) Count() int {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	n := 0
	for _, hits := range rl.hits {
		n += len(hits)
	}
	return n
}

// rateLimit limits each client IP address to a number of API requests that
// change data within a sliding window, responding with 429 Too Many Requests beyond that.
func (s *Server) rateLimit(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		if s.settings.RateLimitRequests > 0 && r.Method != http.MethodGet &&
			strings.HasPrefix(path, "/api/") && !rateLimitExempt[path] {
			retryAfter := s.RateLimiter.Hit(s.clientIP(r), s.settings.RateLimitRequests,
				time.Duration(s.settings.RateLimitWindow)*time.Second)
			if retryAfter > 0 {
				w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
				writeError(w, http.StatusTooManyRequests, "Too many requests")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

const (
	csrfCookie = "csrftoken"
	csrfHeader = "X-Csrftoken"
)

// Requests for these can't use the CSRF token, so they don't get the cookie
var noTokenDestinations = []string{"style", "script", "image", "font"}

func (s *Server) newCSRFToken() string {
	b := make([]byte, 128)
	rand.Read(b)
	token, err := s.csrfSigner.Dumps(base64.RawURLEncoding.EncodeToString(b))
	if err != nil {
		panic(err)
	}
	return token
}

func (s *Server) csrfTokensMatch(a, b string) bool {
	var da, db string
	if s.csrfSigner.Loads(a, &da) != nil || s.csrfSigner.Loads(b, &db) != nil {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(da), []byte(db)) == 1
}

func (s *Server) csrfCookieAttrs() string {
	attrs := "; Path=/; SameSite=" + s.settings.CSRFCookieSameSite
	if s.settings.CSRFCookieDomain != "" {
		attrs += "; Domain=" + s.settings.CSRFCookieDomain
	}
	if s.settings.SessionHTTPSOnly {
		attrs += "; Secure"
	}
	return attrs
}

// deleteCSRFCookie makes the client drop its CSRF token, so it gets a new one.
func (s *Server) deleteCSRFCookie(h http.Header) {
	h.Add("Set-Cookie", csrfCookie+`=""; Max-Age=0`+s.csrfCookieAttrs())
}

// csrf checks that requests that change data and come with the session
// cookie also send the token from the CSRF cookie in a header, which other
// sites can't read. Responses to requests without the cookie set it.
func (s *Server) csrf(next http.Handler) http.Handler {
	safeMethods := []string{http.MethodGet, http.MethodHead, http.MethodOptions, http.MethodTrace}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, _ := r.Cookie(csrfCookie)
		_, sessionErr := r.Cookie(s.settings.SessionCookie)
		if !slices.Contains(safeMethods, r.Method) && sessionErr == nil {
			submitted := r.Header.Get(csrfHeader)
			if cookie == nil || cookie.Value == "" || submitted == "" ||
				!s.csrfTokensMatch(cookie.Value, submitted) {
				s.deleteCSRFCookie(w.Header())
				writeError(w, http.StatusForbidden, "CSRF token is missing or invalid")
				return
			}
		}
		// Embedded pages don't change anything, and browsers reject the cookie
		// in other sites anyway, logging an error each time
		if cookie == nil && !slices.Contains(noTokenDestinations, r.Header.Get("Sec-Fetch-Dest")) &&
			r.URL.Query().Get(embedParam) != "1" {
			onWriteHeader(w, func(_ int, h http.Header) {
				h.Add("Set-Cookie", csrfCookie+"="+s.newCSRFToken()+s.csrfCookieAttrs())
			})
		}
		next.ServeHTTP(w, r)
	})
}

// session is the data kept in the signed session cookie.
type session struct {
	UserID int64
	// The user's session version when they logged in; the session ends when
	// it's increased. Sessions from before it was added have 0.
	Version int64
	// Whether the session was changed and must be saved
	modified bool
}

type sessionKey struct{}

func getSession(r *http.Request) *session {
	return r.Context().Value(sessionKey{}).(*session)
}

// sessions keeps the logged-in user in a signed cookie, compatibly with
// Starlette's SessionMiddleware.
func (s *Server) sessions(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sess := &session{}
		hadSession := false
		if c, err := r.Cookie(s.settings.SessionCookie); err == nil {
			if data, err := s.sessionSigner.UnsignTimestamped(c.Value,
				time.Duration(s.settings.SessionMaxAge)*time.Second, time.Now()); err == nil {
				if decoded, err := base64.StdEncoding.DecodeString(data); err == nil {
					var values map[string]any
					if json.Unmarshal(decoded, &values) == nil {
						hadSession = true
						if id, ok := values["user_id"].(float64); ok {
							sess.UserID = int64(id)
						}
						if v, ok := values["session_version"].(float64); ok {
							sess.Version = int64(v)
						}
					}
				}
			}
		}
		flags := "httponly; samesite=" + s.settings.SessionSameSite
		if s.settings.SessionHTTPSOnly {
			flags += "; secure"
		}
		onWriteHeader(w, func(_ int, h http.Header) {
			if !sess.modified {
				return
			}
			if sess.UserID != 0 {
				data := base64.StdEncoding.EncodeToString(
					fmt.Appendf(nil, `{"user_id": %d, "session_version": %d}`, sess.UserID, sess.Version))
				h.Add("Set-Cookie", fmt.Sprintf("%s=%s; path=/; Max-Age=%d; %s",
					s.settings.SessionCookie, s.sessionSigner.SignTimestamped(data, time.Now()),
					s.settings.SessionMaxAge, flags))
			} else if hadSession {
				h.Add("Set-Cookie", fmt.Sprintf(
					"%s=null; path=/; expires=Thu, 01 Jan 1970 00:00:00 GMT; %s",
					s.settings.SessionCookie, flags))
			}
		})
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), sessionKey{}, sess)))
	})
}

// The methods allowed for cross-origin requests
const corsMethods = "DELETE, GET, HEAD, OPTIONS, PATCH, POST, PUT"

// cors allows requests with credentials from the configured origins, and
// without credentials from any origin if "*" is configured. Allowing
// credentials from any origin would let every site read the pages and API as
// the user.
func (s *Server) cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		listed := origin != "" && slices.Contains(s.settings.CORSOrigins, origin)
		allowed := listed || (origin != "" && slices.Contains(s.settings.CORSOrigins, "*"))
		allowOrigin := func(h http.Header) {
			if listed {
				h.Set("Access-Control-Allow-Origin", origin)
				h.Set("Access-Control-Allow-Credentials", "true")
			} else {
				h.Set("Access-Control-Allow-Origin", "*")
			}
		}
		if r.Method == http.MethodOptions && origin != "" && r.Header.Get("Access-Control-Request-Method") != "" {
			h := w.Header()
			h.Add("Vary", "Origin")
			if !allowed {
				h.Set("Content-Type", "text/plain; charset=utf-8")
				w.WriteHeader(http.StatusBadRequest)
				w.Write([]byte("Disallowed CORS origin"))
				return
			}
			allowOrigin(h)
			h.Set("Access-Control-Allow-Methods", corsMethods)
			if headers := r.Header.Get("Access-Control-Request-Headers"); headers != "" {
				h.Set("Access-Control-Allow-Headers", headers)
			}
			h.Set("Access-Control-Max-Age", "600")
			h.Set("Content-Type", "text/plain; charset=utf-8")
			w.Write([]byte("OK"))
			return
		}
		if allowed {
			h := w.Header()
			allowOrigin(h)
			h.Add("Vary", "Origin")
		}
		next.ServeHTTP(w, r)
	})
}

type userKey struct{}

type userCache struct {
	loaded bool
	user   *store.User
}

// withUserCache lets the user of a request be loaded once.
func withUserCache(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), userKey{}, &userCache{})))
	})
}

// currentUser gets the logged-in user, or nil.
func (s *Server) currentUser(w http.ResponseWriter, r *http.Request) (*store.User, error) {
	cache := r.Context().Value(userKey{}).(*userCache)
	if cache.loaded {
		return cache.user, nil
	}
	w.Header().Add("Vary", "Cookie")
	sess := getSession(r)
	if sess.UserID != 0 {
		user, err := s.db.UserByID(r.Context(), sess.UserID)
		if err != nil && err != store.ErrNotFound {
			return nil, err
		}
		if user != nil && user.IsActive && user.SessionVersion == sess.Version {
			cache.user = user
		} else {
			// The user was deleted or deactivated, or their sessions were
			// ended, as by changing their password, so this one ends
			sess.UserID = 0
			sess.modified = true
		}
	}
	cache.loaded = true
	return cache.user, nil
}

// loggedInUser gets the logged-in user, or an error if there's none.
func (s *Server) loggedInUser(w http.ResponseWriter, r *http.Request) (*store.User, error) {
	user, err := s.currentUser(w, r)
	if err != nil {
		return nil, err
	}
	if user == nil {
		return nil, errorf(http.StatusUnauthorized, "Not authenticated")
	}
	return user, nil
}
