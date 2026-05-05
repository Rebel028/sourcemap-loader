package server

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sourcemap-loader/internal/config"
)

// ---- helpers ----------------------------------------------------------------

type zipEntry struct {
	name string
	body []byte
	dir  bool
}

func buildZip(t *testing.T, entries []zipEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range entries {
		if e.dir {
			if _, err := zw.Create(strings.TrimSuffix(e.name, "/") + "/"); err != nil {
				t.Fatalf("zip create dir: %v", err)
			}
			continue
		}
		w, err := zw.Create(e.name)
		if err != nil {
			t.Fatalf("zip create %s: %v", e.name, err)
		}
		if _, err := w.Write(e.body); err != nil {
			t.Fatalf("zip write %s: %v", e.name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	return buf.Bytes()
}

func buildMultipart(t *testing.T, project, version string, zipBytes []byte) (*bytes.Buffer, string) {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	if project != "" {
		if err := mw.WriteField("project", project); err != nil {
			t.Fatalf("WriteField project: %v", err)
		}
	}
	if version != "" {
		if err := mw.WriteField("version", version); err != nil {
			t.Fatalf("WriteField version: %v", err)
		}
	}
	if zipBytes != nil {
		fw, err := mw.CreateFormFile("sourcemap", "sm.zip")
		if err != nil {
			t.Fatalf("CreateFormFile: %v", err)
		}
		if _, err := fw.Write(zipBytes); err != nil {
			t.Fatalf("write zip: %v", err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("multipart close: %v", err)
	}
	return &body, mw.FormDataContentType()
}

func newTestServer(t *testing.T, token string) (*Server, string) {
	t.Helper()
	root := t.TempDir()
	cfg := &config.Config{
		Port:          0,
		DownloadsRoot: root,
		APIToken:      token,
		MaxUploadSize: 10 * 1024 * 1024,
	}
	return New(cfg, nil), root
}

// ---- tests ------------------------------------------------------------------

func TestHealthz(t *testing.T) {
	srv, _ := newTestServer(t, "")
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rr := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("status: want 200, got %d", rr.Code)
	}
}

func TestUpload_HappyPath(t *testing.T) {
	srv, root := newTestServer(t, "")
	zipBytes := buildZip(t, []zipEntry{
		{name: "app.js.map", body: []byte(`{"version":3}`)},
		{name: "nested/", dir: true},
		{name: "nested/inner.js.map", body: []byte("inner")},
	})
	body, ct := buildMultipart(t, "myproj", "1.0.0", zipBytes)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/sourcemaps", body)
	req.Header.Set("Content-Type", ct)
	rr := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rr, req)

	if rr.Code != http.StatusCreated {
		t.Fatalf("status: want 201, got %d (body=%s)", rr.Code, rr.Body.String())
	}
	var resp uploadResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if resp.FilesExtracted != 2 {
		t.Errorf("files_extracted: want 2, got %d", resp.FilesExtracted)
	}
	want := filepath.Join(root, "myproj", "1.0.0")
	if resp.Path != want {
		t.Errorf("path: want %q, got %q", want, resp.Path)
	}
	gotBody, err := os.ReadFile(filepath.Join(want, "app.js.map"))
	if err != nil {
		t.Fatalf("read extracted: %v", err)
	}
	if string(gotBody) != `{"version":3}` {
		t.Errorf("content mismatch: %q", gotBody)
	}
	if _, err := os.Stat(filepath.Join(want, "nested", "inner.js.map")); err != nil {
		t.Errorf("nested file missing: %v", err)
	}
}

func TestUpload_OverwritesExisting(t *testing.T) {
	srv, root := newTestServer(t, "")
	dest := filepath.Join(root, "p", "1")
	if err := os.MkdirAll(dest, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dest, "app.js.map"), []byte("OLD"), 0o644); err != nil {
		t.Fatal(err)
	}

	zipBytes := buildZip(t, []zipEntry{{name: "app.js.map", body: []byte("NEW")}})
	body, ct := buildMultipart(t, "p", "1", zipBytes)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/sourcemaps", body)
	req.Header.Set("Content-Type", ct)
	rr := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rr, req)

	if rr.Code != http.StatusCreated {
		t.Fatalf("status: %d body=%s", rr.Code, rr.Body.String())
	}
	got, _ := os.ReadFile(filepath.Join(dest, "app.js.map"))
	if string(got) != "NEW" {
		t.Errorf("overwrite failed: got %q", got)
	}
}

func TestUpload_ZipSlipRejected(t *testing.T) {
	srv, root := newTestServer(t, "")
	zipBytes := buildZip(t, []zipEntry{
		{name: "../../escape.txt", body: []byte("pwned")},
	})
	body, ct := buildMultipart(t, "p", "1", zipBytes)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/sourcemaps", body)
	req.Header.Set("Content-Type", ct)
	rr := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rr, req)

	if rr.Code != http.StatusBadRequest {
		t.Fatalf("want 400, got %d body=%s", rr.Code, rr.Body.String())
	}
	// Verify nothing escaped destination root.
	if _, err := os.Stat(filepath.Join(root, "escape.txt")); !os.IsNotExist(err) {
		t.Errorf("file escaped destination: err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(root), "escape.txt")); !os.IsNotExist(err) {
		t.Errorf("file escaped beyond root: err=%v", err)
	}
}

func TestUpload_AbsolutePathRejected(t *testing.T) {
	srv, _ := newTestServer(t, "")
	zipBytes := buildZip(t, []zipEntry{{name: "/etc/passwd", body: []byte("x")}})
	body, ct := buildMultipart(t, "p", "1", zipBytes)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/sourcemaps", body)
	req.Header.Set("Content-Type", ct)
	rr := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("want 400, got %d", rr.Code)
	}
}

func TestUpload_BadProjectName(t *testing.T) {
	srv, _ := newTestServer(t, "")
	zipBytes := buildZip(t, []zipEntry{{name: "a.txt", body: []byte("x")}})
	cases := []string{"../etc", "with/slash", ".hidden", "", "with space"}
	for _, name := range cases {
		body, ct := buildMultipart(t, name, "1.0", zipBytes)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/sourcemaps", body)
		req.Header.Set("Content-Type", ct)
		rr := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rr, req)
		if rr.Code != http.StatusBadRequest {
			t.Errorf("project=%q: want 400, got %d", name, rr.Code)
		}
	}
}

func TestUpload_BadVersion(t *testing.T) {
	srv, _ := newTestServer(t, "")
	zipBytes := buildZip(t, []zipEntry{{name: "a.txt", body: []byte("x")}})
	body, ct := buildMultipart(t, "p", "../1.0", zipBytes)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/sourcemaps", body)
	req.Header.Set("Content-Type", ct)
	rr := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Errorf("want 400, got %d", rr.Code)
	}
}

func TestUpload_MissingFile(t *testing.T) {
	srv, _ := newTestServer(t, "")
	body, ct := buildMultipart(t, "p", "1", nil)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/sourcemaps", body)
	req.Header.Set("Content-Type", ct)
	rr := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Errorf("want 400, got %d", rr.Code)
	}
}

func TestUpload_InvalidZip(t *testing.T) {
	srv, _ := newTestServer(t, "")
	body, ct := buildMultipart(t, "p", "1", []byte("not a zip"))
	req := httptest.NewRequest(http.MethodPost, "/api/v1/sourcemaps", body)
	req.Header.Set("Content-Type", ct)
	rr := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Errorf("want 400, got %d", rr.Code)
	}
}

func TestAuth_TokenRequired(t *testing.T) {
	srv, _ := newTestServer(t, "secret-token")
	zipBytes := buildZip(t, []zipEntry{{name: "a.txt", body: []byte("x")}})

	// No header -> 401.
	body, ct := buildMultipart(t, "p", "1", zipBytes)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/sourcemaps", body)
	req.Header.Set("Content-Type", ct)
	rr := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rr, req)
	if rr.Code != http.StatusUnauthorized {
		t.Errorf("no token: want 401, got %d", rr.Code)
	}

	// Wrong token -> 401.
	body, ct = buildMultipart(t, "p", "1", zipBytes)
	req = httptest.NewRequest(http.MethodPost, "/api/v1/sourcemaps", body)
	req.Header.Set("Content-Type", ct)
	req.Header.Set("X-Api-Token", "wrong")
	rr = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rr, req)
	if rr.Code != http.StatusUnauthorized {
		t.Errorf("wrong token: want 401, got %d", rr.Code)
	}

	// Correct token -> 201.
	body, ct = buildMultipart(t, "p", "1", zipBytes)
	req = httptest.NewRequest(http.MethodPost, "/api/v1/sourcemaps", body)
	req.Header.Set("Content-Type", ct)
	req.Header.Set("X-Api-Token", "secret-token")
	rr = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rr, req)
	if rr.Code != http.StatusCreated {
		t.Errorf("good token: want 201, got %d body=%s", rr.Code, rr.Body.String())
	}
}

func TestUpload_TooLarge(t *testing.T) {
	root := t.TempDir()
	cfg := &config.Config{
		Port:          0,
		DownloadsRoot: root,
		MaxUploadSize: 256, // tiny cap
	}
	srv := New(cfg, nil)

	// Use incompressible (pseudo-random) data so the zip stays large.
	big := make([]byte, 4096)
	for i := range big {
		big[i] = byte(i*7 + 13)
	}
	// Spread across multiple files to defeat any single-stream compression.
	entries := []zipEntry{
		{name: "a.bin", body: big},
		{name: "b.bin", body: big},
	}
	zipBytes := buildZip(t, entries)
	if len(zipBytes) <= int(cfg.MaxUploadSize) {
		t.Fatalf("test setup: zip too small (%d bytes) to exceed cap", len(zipBytes))
	}
	body, ct := buildMultipart(t, "p", "1", zipBytes)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/sourcemaps", body)
	req.Header.Set("Content-Type", ct)
	rr := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rr, req)
	if rr.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("want 413, got %d body=%s", rr.Code, rr.Body.String())
	}
}

func TestUpload_HealthSkipsAuth(t *testing.T) {
	srv, _ := newTestServer(t, "secret-token")
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rr := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Errorf("health should not require auth: %d", rr.Code)
	}
}

// Discard helper used in failing-IO scenarios; keeps io import grounded.
var _ = io.Discard
