package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/merlinz01/gnotus/internal/config"
)

// slowReader reads its content in pieces, waiting before each.
type slowReader struct {
	content []byte
	wait    time.Duration
}

func (r *slowReader) Read(p []byte) (int, error) {
	if len(r.content) == 0 {
		return 0, io.EOF
	}
	time.Sleep(r.wait)
	n := copy(p[:min(len(p), 64)], r.content)
	r.content = r.content[n:]
	return n, nil
}

// timeoutsServe serves the test environment with a short read timeout.
func timeoutsServe(env *testEnv, timeout time.Duration) {
	ts := httptest.NewUnstartedServer(env.srv)
	ts.Config.ReadTimeout = timeout
	ts.Config.WriteTimeout = timeout
	ts.Start()
	env.t.Cleanup(ts.Close)
	// The cookies are kept, since they don't depend on the port
	env.ts = ts
}

// Test that uploads may take longer than the server's timeouts, but other requests may not.
func TestUploadsOutlastTimeouts(t *testing.T) {
	env := newTestEnv(t, func(s *config.Settings) { s.DisableSearch = false })
	timeoutsServe(env, 300*time.Millisecond)
	c := env.client().loginAs(env.user())

	body, contentType := uploadsForm("slow.png", "slow.png", []byte("fake image content"), "image/png").encode()
	content, err := io.ReadAll(body)
	if err != nil {
		t.Fatal(err)
	}
	// About 600 ms in all
	wait := 600 * time.Millisecond / time.Duration(len(content)/64+1)
	c.post("/api/uploads/", &slowReader{content, wait}, withHeader("Content-Type", contentType)).
		expectStatus(http.StatusCreated)

	search := []byte(`{"query": "` + strings.Repeat("a", 640) + `"}`)
	req, err := http.NewRequest(http.MethodPost, env.ts.URL+"/api/docs/search",
		&slowReader{search, 600 * time.Millisecond / 11})
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err == nil {
		defer resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			t.Fatal("a slow search request succeeded")
		}
	}
}
