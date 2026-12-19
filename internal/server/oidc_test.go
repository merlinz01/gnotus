package server

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/merlinz01/gnotus/internal/config"
	"github.com/merlinz01/gnotus/internal/store"
)

const oidcTestClientID = "gnotus-test"

// oidcProvider is a fake OpenID Connect provider, which logs in whoever
// claims says, if the code is "good" and the PKCE verifier is right.
type oidcProvider struct {
	t      *testing.T
	ts     *httptest.Server
	key    *rsa.PrivateKey
	claims map[string]any
	// From the last authorization request
	nonce, challenge string
}

func newOIDCProvider(t *testing.T) *oidcProvider {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	p := &oidcProvider{t: t, key: key}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"issuer":                                p.ts.URL,
			"authorization_endpoint":                p.ts.URL + "/authorize",
			"token_endpoint":                        p.ts.URL + "/token",
			"jwks_uri":                              p.ts.URL + "/jwks",
			"id_token_signing_alg_values_supported": []string{"RS256"},
		})
	})
	mux.HandleFunc("GET /jwks", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"keys": []map[string]any{{
			"kty": "RSA", "kid": "test", "alg": "RS256", "use": "sig",
			"n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
			"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes()),
		}}})
	})
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		sum := sha256.Sum256([]byte(r.FormValue("code_verifier")))
		if r.FormValue("code") != "good" || base64.RawURLEncoding.EncodeToString(sum[:]) != p.challenge {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid_grant"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"access_token": "access", "token_type": "Bearer", "expires_in": 3600,
			"id_token": p.idToken(),
		})
	})
	p.ts = httptest.NewServer(mux)
	t.Cleanup(p.ts.Close)
	return p
}

// idToken signs an ID token with the claims.
func (p *oidcProvider) idToken() string {
	claims := map[string]any{
		"iss": p.ts.URL, "aud": oidcTestClientID, "nonce": p.nonce,
		"iat": time.Now().Unix(), "exp": time.Now().Add(time.Hour).Unix(),
	}
	for k, v := range p.claims {
		claims[k] = v
	}
	enc := func(v any) string {
		data, err := json.Marshal(v)
		if err != nil {
			p.t.Fatal(err)
		}
		return base64.RawURLEncoding.EncodeToString(data)
	}
	signed := enc(map[string]any{"alg": "RS256", "kid": "test", "typ": "JWT"}) + "." + enc(claims)
	sum := sha256.Sum256([]byte(signed))
	sig, err := rsa.SignPKCS1v15(rand.Reader, p.key, crypto.SHA256, sum[:])
	if err != nil {
		p.t.Fatal(err)
	}
	return signed + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func newOIDCEnv(t *testing.T) (*testEnv, *oidcProvider) {
	p := newOIDCProvider(t)
	env := newTestEnv(t, func(s *config.Settings) {
		s.OIDCIssuer = p.ts.URL
		s.OIDCClientID = oidcTestClientID
		s.OIDCName = "Test SSO"
	})
	return env, p
}

// startOIDCLogin starts a login with a client that doesn't follow redirects,
// giving the state the provider would send back.
func startOIDCLogin(env *testEnv, p *oidcProvider, next string) (*testClient, string) {
	env.t.Helper()
	c := env.client()
	c.client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp := c.get(oidcLoginPath + "?next=" + url.QueryEscape(next)).expectStatus(http.StatusSeeOther)
	location, err := url.Parse(resp.Header.Get("Location"))
	if err != nil {
		env.t.Fatal(err)
	}
	q := location.Query()
	if !strings.HasPrefix(location.String(), p.ts.URL+"/authorize?") || q.Get("client_id") != oidcTestClientID ||
		q.Get("redirect_uri") != env.settings.BaseURL+oidcCallbackPath || q.Get("code_challenge_method") != "S256" {
		env.t.Fatalf("redirected to %s", location)
	}
	p.nonce, p.challenge = q.Get("nonce"), q.Get("code_challenge")
	return c, q.Get("state")
}

// finishOIDCLogin comes back from the provider with the code.
func finishOIDCLogin(c *testClient, state, code string) *testResponse {
	c.env.t.Helper()
	return c.get(oidcCallbackPath + "?" + url.Values{"code": {code}, "state": {state}}.Encode())
}

func loggedInAs(c *testClient) string {
	c.env.t.Helper()
	resp := c.get("/api/auth/user")
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	name, _ := resp.Object()["username"].(string)
	return name
}

func TestOIDCLogin(t *testing.T) {
	env, p := newOIDCEnv(t)
	user := env.user()
	p.claims = map[string]any{"sub": "abc", "preferred_username": user.Username}

	assertContains(t, env.client().get("/_login?next=/a").Text(),
		`<a class="btn btn-primary auth-sso" href="/_oidc/login?next=%2fa">Log in with Test SSO</a>`)
	c, state := startOIDCLogin(env, p, "/some/page")
	resp := finishOIDCLogin(c, state, "good").expectStatus(http.StatusOK)
	assertContains(t, resp.Text(), `<meta http-equiv="refresh" content="0; url=/some/page">`)
	if got := loggedInAs(c); got != user.Username {
		t.Fatalf("logged in as %q", got)
	}
	// The state is used up
	finishOIDCLogin(c, state, "good").expectStatus(http.StatusBadRequest)

	// Linked to the account, so it works after the username changes at either end
	user.Username = "renamed"
	if err := env.db.SaveUser(t.Context(), user); err != nil {
		t.Fatal(err)
	}
	p.claims["preferred_username"] = "someone-else"
	c, state = startOIDCLogin(env, p, "/")
	finishOIDCLogin(c, state, "good").expectStatus(http.StatusOK)
	if got := loggedInAs(c); got != "renamed" {
		t.Fatalf("logged in as %q", got)
	}
}

func TestOIDCLoginFailures(t *testing.T) {
	env, p := newOIDCEnv(t)
	user := env.user()
	inactive := env.createUser("inactive", "", store.RoleUser)
	inactive.IsActive = false
	if err := env.db.SaveUser(t.Context(), inactive); err != nil {
		t.Fatal(err)
	}
	linked := env.createUser("linked", "", store.RoleUser)
	if err := env.db.LinkOIDCSubject(t.Context(), linked.ID, p.ts.URL, "linked-sub"); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name   string
		claims map[string]any
		// Changes to the callback
		state, code string
		status      int
		message     string
	}{
		{"unknown user", map[string]any{"sub": "1", "preferred_username": "nobody"}, "", "", http.StatusForbidden,
			"There&#39;s no account here for nobody."},
		{"no username", map[string]any{"sub": "1"}, "", "", http.StatusForbidden, "didn&#39;t give a username"},
		{"deactivated", map[string]any{"sub": "2", "preferred_username": "inactive"}, "", "", http.StatusForbidden,
			"Your account is deactivated."},
		{"linked to another subject", map[string]any{"sub": "3", "preferred_username": "linked"}, "", "",
			http.StatusForbidden, "The account linked is linked to a different Test SSO account."},
		{"wrong state", map[string]any{"sub": "1", "preferred_username": user.Username}, "forged", "",
			http.StatusBadRequest, "Please try again."},
		{"bad code", map[string]any{"sub": "1", "preferred_username": user.Username}, "", "bad",
			http.StatusBadGateway, "isn&#39;t working right now"},
		{"wrong nonce", map[string]any{"sub": "1", "preferred_username": user.Username, "nonce": "replayed"}, "", "",
			http.StatusBadRequest, "Please try again."},
		{"wrong audience", map[string]any{"sub": "1", "preferred_username": user.Username, "aud": "other-app"}, "", "",
			http.StatusBadGateway, "isn&#39;t working right now"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p.claims = tc.claims
			c, state := startOIDCLogin(env, p, "/")
			if tc.state != "" {
				state = tc.state
			}
			code := "good"
			if tc.code != "" {
				code = tc.code
			}
			resp := finishOIDCLogin(c, state, code).expectStatus(tc.status)
			if !strings.Contains(resp.Text(), tc.message) {
				t.Errorf("page doesn't say %q:\n%s", tc.message, resp.Text())
			}
			if got := loggedInAs(c); got != "" {
				t.Errorf("logged in as %q", got)
			}
		})
	}
	// None of them linked an account
	if _, err := env.db.OIDCSubject(t.Context(), user.ID, p.ts.URL); err != store.ErrNotFound {
		t.Errorf("linked: %v", err)
	}
}

func TestOIDCLoginWithEmail(t *testing.T) {
	env, p := newOIDCEnv(t)
	env.settings.OIDCUsernameClaim = "email"
	user := env.createUser("ann@example.com", "", store.RoleUser)

	p.claims = map[string]any{"sub": "1", "email": user.Username, "email_verified": false}
	c, state := startOIDCLogin(env, p, "/")
	finishOIDCLogin(c, state, "good").expectStatus(http.StatusForbidden)

	p.claims["email_verified"] = true
	c, state = startOIDCLogin(env, p, "/")
	finishOIDCLogin(c, state, "good").expectStatus(http.StatusOK)
	if got := loggedInAs(c); got != user.Username {
		t.Fatalf("logged in as %q", got)
	}
}

func TestOIDCProviderError(t *testing.T) {
	env, p := newOIDCEnv(t)
	c, state := startOIDCLogin(env, p, "/")
	resp := c.get(oidcCallbackPath + "?" + url.Values{"error": {"access_denied"}, "state": {state}}.Encode()).
		expectStatus(http.StatusForbidden)
	if !strings.Contains(resp.Text(), "Test SSO didn&#39;t log you in.") {
		t.Errorf("page %s", resp.Text())
	}
}

func TestOIDCDisabled(t *testing.T) {
	env := newTestEnv(t)
	env.client().get(oidcLoginPath).expectStatus(http.StatusNotFound)
	env.client().get(oidcCallbackPath).expectStatus(http.StatusNotFound)
	if strings.Contains(env.client().get("/_login").Text(), "auth-sso") {
		t.Error("the login page has the SSO button")
	}
}

func TestOIDCCallbackNotLogged(t *testing.T) {
	u, _ := url.Parse(oidcCallbackPath + "?code=secret&state=secret2")
	if got := logURI(u); strings.Contains(got, "secret") {
		t.Errorf("logged %s", got)
	}
}
