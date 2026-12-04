package server

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/merlinz01/gnotus/internal/store"
)

// uploadsForm is the form of the upload tests, with the file's name and content type.
func uploadsForm(filename, fileFilename string, content []byte, contentType string) multipartBody {
	return multipartBody{
		Fields: map[string]string{"filename": filename, "public": "true"},
		Files:  []multipartFile{{Field: "file", Filename: fileFilename, ContentType: contentType, Content: content}},
	}
}

// uploadsCreate adds an upload record.
func uploadsCreate(env *testEnv, u *store.Upload) *store.Upload {
	env.t.Helper()
	if err := env.db.CreateUpload(env.t.Context(), u); err != nil {
		env.t.Fatal(err)
	}
	return u
}

// uploadsExpectDetail fails the test unless the response's detail is as given.
func uploadsExpectDetail(t *testing.T, resp *testResponse, want string) {
	t.Helper()
	if got := resp.Object(); !reflect.DeepEqual(got, map[string]any{"detail": want}) {
		t.Fatalf("response %v, want detail %q", got, want)
	}
}

func TestCreateUpload(t *testing.T) {
	env := newTestEnv(t)
	admin := env.admin()
	content := []byte("fake file content")
	resp := env.client().loginAs(admin).post("/api/uploads/",
		uploadsForm("newupload.png", "newupload.png", content, "image/png")).expectStatus(http.StatusCreated)
	data := resp.Object()
	want := map[string]any{
		"id":            data["id"],
		"filename":      "newupload.png",
		"content_type":  "image/png",
		"size":          float64(len(content)),
		"public":        true,
		"doc_id":        nil,
		"created_by_id": float64(admin.ID),
		"created_at":    data["created_at"],
		"updated_at":    data["updated_at"],
	}
	if !reflect.DeepEqual(data, want) {
		t.Fatalf("response %v, want %v", data, want)
	}
	id, _ := data["id"].(float64)
	if _, err := env.db.UploadByID(t.Context(), int64(id)); err != nil {
		t.Fatal(err)
	}
}

func TestCreateUploadUnauthorized(t *testing.T) {
	env := newTestEnv(t)
	resp := env.client().loginAs(env.viewer()).post("/api/uploads/",
		uploadsForm("newupload.png", "newupload.png", []byte("fake file content"), "image/png"))
	resp.expectStatus(http.StatusForbidden)
	uploadsExpectDetail(t, resp, "You do not have permission to upload files")
}

func TestCreateUploadFilenameTooLong(t *testing.T) {
	env := newTestEnv(t)
	maxLen := env.settings.MaxUploadFilenameLength
	resp := env.client().loginAs(env.admin()).post("/api/uploads/",
		uploadsForm(strings.Repeat("a", maxLen+1), "newupload.png", []byte("fake file content"), "image/png"))
	resp.expectStatus(http.StatusBadRequest)
	uploadsExpectDetail(t, resp, fmt.Sprintf("Filename is too long. Maximum length is %d characters", maxLen))
}

func TestCreateUploadInvalidFilenameExtension(t *testing.T) {
	env := newTestEnv(t)
	resp := env.client().loginAs(env.admin()).post("/api/uploads/",
		uploadsForm("newupload.invalidext", "newupload.invalidext", []byte("fake file content"), "image/png"))
	resp.expectStatus(http.StatusBadRequest)
	detail, _ := resp.Detail().(string)
	if !strings.HasPrefix(detail, "File extension 'invalidext' is not allowed. Allowed extensions are: ") {
		t.Fatalf("unexpected detail %q", detail)
	}
}

func TestCreateUploadMissingContentType(t *testing.T) {
	env := newTestEnv(t)
	resp := env.client().loginAs(env.admin()).post("/api/uploads/",
		uploadsForm("newupload.png", "newupload.png", []byte("fake file content"), ""))
	resp.expectStatus(http.StatusBadRequest)
	uploadsExpectDetail(t, resp, "Content type is required")
}

func TestCreateUploadMismatchedContentType(t *testing.T) {
	env := newTestEnv(t)
	resp := env.client().loginAs(env.admin()).post("/api/uploads/",
		uploadsForm("newupload.png", "newupload.png", []byte("fake file content"), "text/plain"))
	resp.expectStatus(http.StatusBadRequest)
	uploadsExpectDetail(t, resp, "Content type mismatch: expected 'image/png' for file 'newupload.png'")
}

func TestCreateUploadExceedsMaxSize(t *testing.T) {
	env := newTestEnv(t)
	maxSize := env.settings.MaxUploadSize
	large := []byte(strings.Repeat("x", int(maxSize)+1))
	resp := env.client().loginAs(env.admin()).post("/api/uploads/",
		uploadsForm("largeupload.png", "largeupload.png", large, "image/png"))
	resp.expectStatus(http.StatusBadRequest)
	// Python formats the size in MB as a float, e.g. "10.0"
	mb := fmt.Sprintf("%v", float64(maxSize)/(1024*1024))
	if !strings.Contains(mb, ".") {
		mb += ".0"
	}
	uploadsExpectDetail(t, resp, "File size exceeds the maximum limit of "+mb+" MB")
}

func TestDownloadUpload(t *testing.T) {
	env := newTestEnv(t)
	admin := env.admin()
	// Python stored an absolute path in a temporary uploads directory; the
	// storage path is relative to the uploads directory.
	if err := os.MkdirAll(env.settings.UploadsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	content := []byte("fake image content")
	if err := os.WriteFile(filepath.Join(env.settings.UploadsDir, "testupload.png"), content, 0o644); err != nil {
		t.Fatal(err)
	}
	upload := uploadsCreate(env, &store.Upload{Filename: "testupload.png", ContentType: "image/png",
		Size: int64(len(content)), Public: true, CreatedByID: &admin.ID, StoragePath: "testupload.png"})
	resp := env.client().loginAs(admin).get(fmt.Sprintf("/api/uploads/%d/download/testupload.png", upload.ID))
	resp.expectStatus(http.StatusOK)
	if ct := resp.Header.Get("Content-Type"); ct != "image/png" {
		t.Fatalf("content type %q", ct)
	}
	if cd := resp.Header.Get("Content-Disposition"); cd != `attachment; filename="testupload.png"` {
		t.Fatalf("content disposition %q", cd)
	}
	if string(resp.Body) != string(content) {
		t.Fatalf("content %q", resp.Body)
	}
}

func TestDownloadUploadNotFound(t *testing.T) {
	env := newTestEnv(t)
	resp := env.client().loginAs(env.admin()).get("/api/uploads/9999/download/testupload.png")
	resp.expectStatus(http.StatusNotFound)
	uploadsExpectDetail(t, resp, "Upload not found")
}

func TestDownloadPrivateUploadUnauthorized(t *testing.T) {
	env := newTestEnv(t)
	upload := uploadsCreate(env, &store.Upload{Filename: "privateupload.png", ContentType: "image/png",
		Size: 1024, Public: false})
	resp := env.client().get(fmt.Sprintf("/api/uploads/%d/download/privateupload.png", upload.ID))
	resp.expectStatus(http.StatusNotFound)
	uploadsExpectDetail(t, resp, "Upload not found")
}

func TestDownloadUploadWrongFilename(t *testing.T) {
	env := newTestEnv(t)
	admin := env.admin()
	upload := uploadsCreate(env, &store.Upload{Filename: "testupload.png", ContentType: "image/png",
		Size: 1024, Public: true, CreatedByID: &admin.ID})
	resp := env.client().loginAs(admin).get(fmt.Sprintf("/api/uploads/%d/download/wrongname.png", upload.ID))
	resp.expectStatus(http.StatusBadRequest)
	uploadsExpectDetail(t, resp, "Incorrect filename")
}

func TestUpdateUpload(t *testing.T) {
	env := newTestEnv(t)
	admin := env.admin()
	upload := uploadsCreate(env, &store.Upload{Filename: "testupload.png", ContentType: "image/png",
		Size: 1024, Public: true, CreatedByID: &admin.ID})
	resp := env.client().loginAs(admin).put(fmt.Sprintf("/api/uploads/%d", upload.ID),
		map[string]any{"filename": "updatedupload.png", "public": false})
	resp.expectStatus(http.StatusOK)
	data := resp.Object()
	if data["id"] != float64(upload.ID) || data["filename"] != "updatedupload.png" || data["public"] != false {
		t.Fatalf("unexpected response %v", data)
	}
	got, err := env.db.UploadByID(t.Context(), upload.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Filename != "updatedupload.png" || got.Public {
		t.Fatalf("upload not updated: %+v", got)
	}
}

func TestUpdateUploadUnauthorized(t *testing.T) {
	env := newTestEnv(t)
	viewer := env.viewer()
	upload := uploadsCreate(env, &store.Upload{Filename: "testupload.png", ContentType: "image/png",
		Size: 1024, Public: true, CreatedByID: &viewer.ID})
	resp := env.client().loginAs(viewer).put(fmt.Sprintf("/api/uploads/%d", upload.ID),
		map[string]any{"filename": "updatedupload.png", "public": false})
	resp.expectStatus(http.StatusForbidden)
	uploadsExpectDetail(t, resp, "You do not have permission to update uploads")
}

func TestUpdateUploadNotFound(t *testing.T) {
	env := newTestEnv(t)
	resp := env.client().loginAs(env.admin()).put("/api/uploads/9999",
		map[string]any{"filename": "updatedupload.png", "public": false})
	resp.expectStatus(http.StatusNotFound)
	uploadsExpectDetail(t, resp, "Upload not found")
}

func TestUpdateUploadFilenameTooLong(t *testing.T) {
	env := newTestEnv(t)
	admin := env.admin()
	upload := uploadsCreate(env, &store.Upload{Filename: "testupload.png", ContentType: "image/png",
		Size: 1024, Public: true, CreatedByID: &admin.ID})
	maxLen := env.settings.MaxUploadFilenameLength
	resp := env.client().loginAs(admin).put(fmt.Sprintf("/api/uploads/%d", upload.ID),
		map[string]any{"filename": strings.Repeat("a", maxLen+1), "public": true})
	resp.expectStatus(http.StatusBadRequest)
	uploadsExpectDetail(t, resp, fmt.Sprintf("Filename is too long. Maximum length is %d characters", maxLen))
}

func TestUpdateUploadChangedFilenameExtension(t *testing.T) {
	env := newTestEnv(t)
	admin := env.admin()
	upload := uploadsCreate(env, &store.Upload{Filename: "testupload.png", ContentType: "image/png",
		Size: 1024, Public: true, CreatedByID: &admin.ID})
	resp := env.client().loginAs(admin).put(fmt.Sprintf("/api/uploads/%d", upload.ID),
		map[string]any{"filename": "updatedupload.jpg", "public": true})
	resp.expectStatus(http.StatusBadRequest)
	uploadsExpectDetail(t, resp, "File extension cannot be changed")
}

func TestDeleteUpload(t *testing.T) {
	env := newTestEnv(t)
	admin := env.admin()
	if err := os.MkdirAll(env.settings.UploadsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	imgpath := filepath.Join(env.settings.UploadsDir, "testupload.png")
	if err := os.WriteFile(imgpath, []byte("fake image content"), 0o644); err != nil {
		t.Fatal(err)
	}
	upload := uploadsCreate(env, &store.Upload{Filename: "testupload.png", ContentType: "image/png",
		Size: 1024, Public: true, CreatedByID: &admin.ID, StoragePath: "testupload.png"})
	env.client().loginAs(admin).delete(fmt.Sprintf("/api/uploads/%d", upload.ID)).expectStatus(http.StatusNoContent)
	if _, err := env.db.UploadByID(t.Context(), upload.ID); err != store.ErrNotFound {
		t.Fatalf("upload not deleted: %v", err)
	}
	if _, err := os.Stat(imgpath); !os.IsNotExist(err) {
		t.Fatalf("upload file should be deleted from storage: %v", err)
	}
}

func TestDeleteUploadUnauthorized(t *testing.T) {
	env := newTestEnv(t)
	viewer := env.viewer()
	upload := uploadsCreate(env, &store.Upload{Filename: "testupload.png", ContentType: "image/png",
		Size: 1024, Public: true, CreatedByID: &viewer.ID})
	resp := env.client().loginAs(viewer).delete(fmt.Sprintf("/api/uploads/%d", upload.ID))
	resp.expectStatus(http.StatusForbidden)
	uploadsExpectDetail(t, resp, "You do not have permission to delete uploads")
}

func TestDeleteUploadNotFound(t *testing.T) {
	env := newTestEnv(t)
	resp := env.client().loginAs(env.admin()).delete("/api/uploads/9999")
	resp.expectStatus(http.StatusNotFound)
	uploadsExpectDetail(t, resp, "Upload not found")
}
