package server

import (
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
)

// A minimal valid PNG
var configPNG = []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01" +
	"\x08\x02\x00\x00\x00\x90wS\xde\x00\x00\x00\x0cIDATx\x9cc\xf8\x0f\x00" +
	"\x00\x01\x01\x00\x05\x18\xd8N\x00\x00\x00\x00IEND\xaeB`\x82")

// configSetting gets a setting's string value, failing the test if it isn't set.
func configSetting(t *testing.T, env *testEnv, key string) string {
	t.Helper()
	var v string
	found, err := env.db.GetSetting(t.Context(), key, &v)
	if err != nil {
		t.Fatal(err)
	}
	if !found {
		t.Fatalf("setting %s isn't set", key)
	}
	return v
}

func TestUpdateConfig(t *testing.T) {
	env := newTestEnv(t)
	c := env.client().loginAs(env.admin())
	resp := c.put("/api/config", map[string]any{
		"site_name":     "Updated Site",
		"primary_color": "#00FF00",
	}).expectStatus(http.StatusOK)
	data := resp.Object()
	if data["site_name"] != "Updated Site" || data["primary_color"] != "#00FF00" {
		t.Fatalf("unexpected config %v", data)
	}
	// Verify persisted
	if v := configSetting(t, env, "site_name"); v != "Updated Site" {
		t.Fatalf("site_name is %q", v)
	}
	if v := configSetting(t, env, "primary_color"); v != "#00FF00" {
		t.Fatalf("primary_color is %q", v)
	}
}

func TestUpdateConfigValidColors(t *testing.T) {
	for _, color := range []string{"#abc", "#abcd", "#AABBCC", "#aabbcc80"} {
		// The names can't have "#", which would cut the database path in its URL
		t.Run(strings.ReplaceAll(color, "#", ""), func(t *testing.T) {
			env := newTestEnv(t)
			c := env.client().loginAs(env.admin())
			resp := c.put("/api/config", map[string]any{"secondary_color_dark": color}).
				expectStatus(http.StatusOK)
			if got := resp.Object()["secondary_color_dark"]; got != color {
				t.Fatalf("secondary_color_dark is %v", got)
			}
		})
	}
}

func TestUpdateConfigInvalidColors(t *testing.T) {
	for _, color := range []string{"", "red", "#12345", "#ggg", "4A90E2", "#4A90E2; color: red", "#abc\n"} {
		t.Run(strings.ReplaceAll(color, "#", ""), func(t *testing.T) {
			env := newTestEnv(t)
			if err := env.db.SetSetting(t.Context(), "primary_color", "#111111"); err != nil {
				t.Fatal(err)
			}
			c := env.client().loginAs(env.admin())
			resp := c.put("/api/config", map[string]any{"site_name": "New Name", "primary_color": color}).
				expectStatus(http.StatusUnprocessableEntity)
			if want := "primary_color: must be a hex color like #4A90E2"; resp.Detail() != want {
				t.Fatalf("detail is %v, want %q", resp.Detail(), want)
			}
			// Nothing is changed
			if v := configSetting(t, env, "primary_color"); v != "#111111" {
				t.Fatalf("primary_color is %q", v)
			}
			var name string
			if _, err := env.db.GetSetting(t.Context(), "site_name", &name); err != nil {
				t.Fatal(err)
			}
			if name == "New Name" {
				t.Fatal("site_name was changed")
			}
		})
	}
}

func TestUpdateConfigPartial(t *testing.T) {
	env := newTestEnv(t)
	if err := env.db.SetSetting(t.Context(), "site_name", "Original Name"); err != nil {
		t.Fatal(err)
	}
	if err := env.db.SetSetting(t.Context(), "primary_color", "#111111"); err != nil {
		t.Fatal(err)
	}
	c := env.client().loginAs(env.admin())
	resp := c.put("/api/config", map[string]any{"site_name": "New Name"}).expectStatus(http.StatusOK)
	data := resp.Object()
	if data["site_name"] != "New Name" {
		t.Fatalf("site_name is %v", data["site_name"])
	}
	if data["primary_color"] != "#111111" { // Unchanged
		t.Fatalf("primary_color is %v", data["primary_color"])
	}
}

func TestUpdateConfigForbiddenForNonAdmin(t *testing.T) {
	env := newTestEnv(t)
	c := env.client().loginAs(env.user())
	resp := c.put("/api/config", map[string]any{"site_name": "Hacked"}).expectStatus(http.StatusForbidden)
	if resp.Detail() != "Only admins can update site configuration" {
		t.Fatalf("unexpected detail %v", resp.Detail())
	}
}

func TestUpdateConfigUnauthorized(t *testing.T) {
	env := newTestEnv(t)
	env.client().put("/api/config", map[string]any{"site_name": "Hacked"}).
		expectStatus(http.StatusUnauthorized)
}

func TestIconSVG(t *testing.T) {
	env := newTestEnv(t)
	c := env.client()
	resp := c.get("/api/icon").expectStatus(http.StatusOK)
	if ct := resp.Header.Get("Content-Type"); ct != "image/svg+xml" {
		t.Fatalf("Content-Type is %q", ct)
	}
	if !strings.Contains(resp.Text(), "<svg") {
		t.Fatalf("not an SVG: %s", truncate(resp.Body, 200))
	}
	// Browsers must check for a changed icon instead of caching it heuristically
	if cc := resp.Header.Get("Cache-Control"); cc != "no-cache" {
		t.Fatalf("Cache-Control is %q", cc)
	}
	if cc := c.get("/favicon.ico").Header.Get("Cache-Control"); cc != "no-cache" {
		t.Fatalf("favicon Cache-Control is %q", cc)
	}
}

func configIconBody(filename, contentType string, content []byte) multipartBody {
	return multipartBody{Files: []multipartFile{
		{Field: "file", Filename: filename, ContentType: contentType, Content: content},
	}}
}

func TestUploadIcon(t *testing.T) {
	env := newTestEnv(t)
	c := env.client().loginAs(env.admin())
	resp := c.post("/api/icon", configIconBody("icon.png", "image/png", configPNG)).
		expectStatus(http.StatusCreated)
	data := resp.Object()
	if _, ok := data["id"]; !ok {
		t.Fatalf("no id in %v", data)
	}
	if data["content_type"] != "image/png" {
		t.Fatalf("content_type is %v", data["content_type"])
	}
	// Verify icon is now served
	icon := c.get("/api/icon").expectStatus(http.StatusOK)
	if ct := icon.Header.Get("Content-Type"); ct != "image/png" {
		t.Fatalf("Content-Type is %q", ct)
	}
}

// configIconFiles lists the uploads and the files in the uploads directory.
func configIconFiles(t *testing.T, env *testEnv) (uploads int, files []string) {
	t.Helper()
	n, err := env.db.CountUploads(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(env.settings.UploadsDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		files = append(files, e.Name())
	}
	return n, files
}

// Test that replacing the icon deletes the old one.
func TestReplaceIcon(t *testing.T) {
	env := newTestEnv(t)
	c := env.client().loginAs(env.admin())
	c.post("/api/icon", configIconBody("icon.png", "image/png", configPNG)).expectStatus(http.StatusCreated)
	c.post("/api/icon", configIconBody("icon.gif", "image/gif", []byte("GIF89a"))).
		expectStatus(http.StatusCreated)
	if ct := c.get("/api/icon").Header.Get("Content-Type"); ct != "image/gif" {
		t.Fatalf("Content-Type is %q", ct)
	}
	if uploads, files := configIconFiles(t, env); uploads != 1 || len(files) != 1 {
		t.Fatalf("%d uploads and files %v, want only the new icon", uploads, files)
	}
	c.delete("/api/icon").expectStatus(http.StatusNoContent)
	if uploads, files := configIconFiles(t, env); uploads != 0 || len(files) != 0 {
		t.Fatalf("%d uploads and files %v after deleting the icon", uploads, files)
	}
}

// Test that the old icon is kept if setting the new one fails.
func TestReplaceIconFailure(t *testing.T) {
	env := newTestEnv(t)
	c := env.client().loginAs(env.admin())
	c.post("/api/icon", configIconBody("icon.png", "image/png", configPNG)).expectStatus(http.StatusCreated)
	_, before := configIconFiles(t, env)
	if _, err := env.db.Exec(`CREATE TRIGGER "fail_icon" BEFORE UPDATE ON "settings"
WHEN new."key" = 'site_icon_upload_id' BEGIN SELECT RAISE(ABORT, 'failed'); END`); err != nil {
		t.Fatal(err)
	}
	c.post("/api/icon", configIconBody("icon.gif", "image/gif", []byte("GIF89a"))).
		expectStatus(http.StatusInternalServerError)
	if ct := c.get("/api/icon").Header.Get("Content-Type"); ct != "image/png" {
		t.Fatalf("Content-Type is %q, want the old icon's", ct)
	}
	if uploads, files := configIconFiles(t, env); uploads != 1 || !slices.Equal(files, before) {
		t.Fatalf("%d uploads and files %v, want only the old icon %v", uploads, files, before)
	}
}

func TestUploadIconForbiddenForNonAdmin(t *testing.T) {
	env := newTestEnv(t)
	c := env.client().loginAs(env.user())
	c.post("/api/icon", configIconBody("icon.png", "image/png", []byte("test"))).
		expectStatus(http.StatusForbidden)
}

func TestUploadIconTypeFromExtension(t *testing.T) {
	env := newTestEnv(t)
	c := env.client().loginAs(env.admin())
	resp := c.post("/api/icon", configIconBody("icon.png", "image/svg+xml", configPNG)).
		expectStatus(http.StatusCreated)
	if ct := resp.Object()["content_type"]; ct != "image/png" {
		t.Fatalf("content type %v", ct)
	}
	if ct := c.get("/api/icon").Header.Get("Content-Type"); ct != "image/png" {
		t.Fatalf("served as %q", ct)
	}
}

func TestUploadIconInvalidExtension(t *testing.T) {
	env := newTestEnv(t)
	c := env.client().loginAs(env.admin())
	resp := c.post("/api/icon", configIconBody("icon.txt", "text/plain", []byte("test"))).
		expectStatus(http.StatusBadRequest)
	detail, _ := resp.Detail().(string)
	if !strings.Contains(detail, "not allowed") {
		t.Fatalf("unexpected detail %v", resp.Detail())
	}
}

func TestDeleteIcon(t *testing.T) {
	env := newTestEnv(t)
	c := env.client().loginAs(env.admin())
	// First upload an icon
	c.post("/api/icon", configIconBody("icon.png", "image/png", configPNG))
	// Delete the custom icon
	c.delete("/api/icon").expectStatus(http.StatusNoContent)
	// Verify default icon is served again
	icon := c.get("/api/icon").expectStatus(http.StatusOK)
	if ct := icon.Header.Get("Content-Type"); ct != "image/svg+xml" {
		t.Fatalf("Content-Type is %q", ct)
	}
}

func TestDeleteIconForbiddenForNonAdmin(t *testing.T) {
	env := newTestEnv(t)
	c := env.client().loginAs(env.user())
	c.delete("/api/icon").expectStatus(http.StatusForbidden)
}

func TestCustomCSS(t *testing.T) {
	env := newTestEnv(t)
	env.createHome()
	c := env.client().loginAs(env.admin())
	css := "body { color: red; }\n/* </style><script>alert(1)</script> */"
	data := c.put("/api/config", map[string]any{"custom_css": css}).expectStatus(http.StatusOK).Object()
	if data["custom_css"] != css {
		t.Fatalf("custom_css %v", data["custom_css"])
	}
	url := customCSSPath + "?v=" + customCSSVersion(css)
	link := `<link rel="stylesheet" href="` + url + `" id="custom-css">`

	// Every page links to it, after the built-in styles
	for _, path := range []string{"/", "/_users", "/_login"} {
		page := c.get(path).expectStatus(http.StatusOK).Text()
		if i := strings.Index(page, link); i < 0 || i < strings.Index(page, "gnotus.css") {
			t.Errorf("%s doesn't link to the custom CSS after the built-in CSS", path)
		}
	}
	if page := env.client().get("/?embed=1").expectStatus(http.StatusOK).Text(); !strings.Contains(page, `href="`+url+`"`) {
		t.Error("the embedded page doesn't link to the custom CSS")
	}
	// Except the settings page, where it can be fixed
	assertContains(t, c.get("/_settings").Text(), `<link rel="stylesheet" href="`+url+`" id="custom-css" disabled>`)

	resp := env.client().get(url).expectStatus(http.StatusOK)
	if resp.Text() != css || resp.Header.Get("Content-Type") != "text/css; charset=utf-8" ||
		resp.Header.Get("Cache-Control") != "public, max-age=31536000, immutable" {
		t.Errorf("served %q as %s, %s", resp.Text(), resp.Header.Get("Content-Type"), resp.Header.Get("Cache-Control"))
	}
	if cc := env.client().get(customCSSPath + "?v=old").Header.Get("Cache-Control"); cc != "no-cache" {
		t.Errorf("old version cached with %q", cc)
	}

	// Clearing it removes the link
	c.put("/api/config", map[string]any{"custom_css": ""}).expectStatus(http.StatusOK)
	if strings.Contains(c.get("/").Text(), "custom-css") {
		t.Error("still linked after clearing")
	}
}

func TestCustomCSSLimits(t *testing.T) {
	env := newTestEnv(t)
	c := env.client().loginAs(env.admin())
	// The longest allowed, even with every character escaped in the JSON
	c.put("/api/config", map[string]any{"custom_css": strings.Repeat("\n", customCSSMaxLength)}).
		expectStatus(http.StatusOK)
	c.put("/api/config", map[string]any{"custom_css": strings.Repeat("a", customCSSMaxLength+1)}).
		expectStatus(http.StatusUnprocessableEntity)
	env.client().loginAs(env.user()).put("/api/config", map[string]any{"custom_css": "a {}"}).
		expectStatus(http.StatusForbidden)
}
