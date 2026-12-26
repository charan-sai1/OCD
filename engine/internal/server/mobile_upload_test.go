package server

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func uploadRequest(t *testing.T, s *Server, rel, name string, body []byte) *httptest.ResponseRecorder {
	t.Helper()
	var payload bytes.Buffer
	writer := multipart.NewWriter(&payload)
	if rel != "" {
		if err := writer.WriteField("relativePath", rel); err != nil { t.Fatal(err) }
	}
	if err := writer.WriteField("assetId", "test-asset"); err != nil { t.Fatal(err) }
	part, err := writer.CreateFormFile("file", name)
	if err != nil { t.Fatal(err) }
	if _, err := io.Copy(part, bytes.NewReader(body)); err != nil { t.Fatal(err) }
	if err := writer.Close(); err != nil { t.Fatal(err) }

	req := httptest.NewRequest(http.MethodPost, "/api/mobile/upload", &payload)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	rec := httptest.NewRecorder()
	s.mobileUpload(rec, req)
	return rec
}

func newUploadTestServer(inbox string) *Server {
	return &Server{
		phone: &phoneStore{set: phoneSettings{Inbox: inbox}},
		clients: map[chan string]struct{}{},
	}
}

func TestMobileUploadStreamsAndPublishesVerifiedMedia(t *testing.T) {
	inbox := t.TempDir()
	s := newUploadTestServer(inbox)
	body := []byte("camera photo bytes")
	rec := uploadRequest(t, s, "Camera/2026/IMG_0001.jpg", "IMG_0001.jpg", body)
	if rec.Code != http.StatusOK { t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String()) }
	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil { t.Fatal(err) }
	if got["uploaded"] != true { t.Fatalf("unexpected response: %v", got) }
	target := filepath.Join(inbox, "Camera", "2026", "IMG_0001.jpg")
	stored, err := os.ReadFile(target)
	if err != nil { t.Fatal(err) }
	if !bytes.Equal(stored, body) { t.Fatal("stored bytes differ from upload") }
}

func TestMobileUploadIsIdempotentAndDoesNotOverwriteDifferentFiles(t *testing.T) {
	inbox := t.TempDir()
	s := newUploadTestServer(inbox)
	first := uploadRequest(t, s, "Camera/IMG_0001.jpg", "IMG_0001.jpg", []byte("first bytes"))
	if first.Code != http.StatusOK { t.Fatalf("first upload: %d %s", first.Code, first.Body.String()) }
	same := uploadRequest(t, s, "Camera/IMG_0001.jpg", "IMG_0001.jpg", []byte("first bytes"))
	if same.Code != http.StatusOK { t.Fatalf("repeat upload: %d %s", same.Code, same.Body.String()) }
	var duplicate map[string]any
	if err := json.Unmarshal(same.Body.Bytes(), &duplicate); err != nil { t.Fatal(err) }
	if duplicate["duplicate"] != true { t.Fatalf("same content should be idempotent: %v", duplicate) }

	different := uploadRequest(t, s, "Camera/IMG_0001.jpg", "IMG_0001.jpg", []byte("different bytes"))
	if different.Code != http.StatusOK { t.Fatalf("collision upload: %d %s", different.Code, different.Body.String()) }
	if _, err := os.Stat(filepath.Join(inbox, "Camera", "IMG_0001.jpg")); err != nil { t.Fatal(err) }
	if _, err := os.Stat(filepath.Join(inbox, "Camera", "IMG_0001 (1).jpg")); err != nil { t.Fatal("different content overwrote or lost the first file") }
}

func TestMobileUploadRejectsTraversalAndNonMedia(t *testing.T) {
	inbox := t.TempDir()
	s := newUploadTestServer(inbox)
	traversal := uploadRequest(t, s, "../outside.jpg", "outside.jpg", []byte("bad"))
	if traversal.Code != http.StatusBadRequest { t.Fatalf("traversal status=%d body=%s", traversal.Code, traversal.Body.String()) }
	if _, err := os.Stat(filepath.Join(filepath.Dir(inbox), "outside.jpg")); !os.IsNotExist(err) { t.Fatal("path traversal wrote outside inbox") }

	nonMedia := uploadRequest(t, s, "notes.txt", "notes.txt", []byte("not media"))
	if nonMedia.Code != http.StatusUnsupportedMediaType { t.Fatalf("non-media status=%d body=%s", nonMedia.Code, nonMedia.Body.String()) }
}


func TestSafeMobileRelativePathRejectsCrossPlatformTraversal(t *testing.T) {
	for _, raw := range []string{
		"..\\outside.jpg",
		"Camera\\..\\..\\outside.jpg",
		"C:\\Users\\photo.jpg",
		"\\\\server\\share\\photo.jpg",
		"/absolute/photo.jpg",
	} {
		if got, err := safeMobileRelativePath(raw); err == nil {
			t.Fatalf("accepted unsafe path %q as %q", raw, got)
		}
	}
	if got, err := safeMobileRelativePath("Camera\\2026\\photo.jpg"); err != nil || filepath.ToSlash(got) != "Camera/2026/photo.jpg" {
		t.Fatalf("valid Windows-style relative path: got=%q err=%v", got, err)
	}
}


func TestMobileUploadRejectsSymlinkEscapeFromInbox(t *testing.T) {
	tmp := t.TempDir()
	inbox := filepath.Join(tmp, "inbox")
	outside := filepath.Join(tmp, "outside")
	if err := os.MkdirAll(inbox, 0755); err != nil { t.Fatal(err) }
	if err := os.MkdirAll(outside, 0755); err != nil { t.Fatal(err) }
	if err := os.Symlink(outside, filepath.Join(inbox, "escape")); err != nil {
		t.Skipf("symlinks are unavailable on this runner: %v", err)
	}
	s := newUploadTestServer(inbox)
	rec := uploadRequest(t, s, "escape/outside.jpg", "outside.jpg", []byte("must remain inside"))
	if rec.Code != http.StatusBadRequest { t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String()) }
	if _, err := os.Stat(filepath.Join(outside, "outside.jpg")); !os.IsNotExist(err) {
		t.Fatal("upload escaped the configured inbox through a symlink")
	}
}


func TestMobileUploadRejectsSymlinkedStagingDirectory(t *testing.T) {
	tmp := t.TempDir()
	inbox := filepath.Join(tmp, "inbox")
	outside := filepath.Join(tmp, "outside")
	if err := os.MkdirAll(inbox, 0755); err != nil { t.Fatal(err) }
	if err := os.MkdirAll(outside, 0755); err != nil { t.Fatal(err) }
	if err := os.Symlink(outside, filepath.Join(inbox, ".ocd-mobile-incoming")); err != nil {
		t.Skipf("symlinks are unavailable on this runner: %v", err)
	}
	s := newUploadTestServer(inbox)
	rec := uploadRequest(t, s, "photo.jpg", "photo.jpg", []byte("must not leave inbox"))
	if rec.Code != http.StatusBadRequest { t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String()) }
	entries, err := os.ReadDir(outside)
	if err != nil { t.Fatal(err) }
	if len(entries) != 0 { t.Fatal("upload wrote into the symlink target") }
}
