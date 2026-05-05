package server

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// handleUpload accepts a multipart/form-data POST containing:
//
//	project   (string, required)  — project name (path segment)
//	version   (string, required)  — release version (path segment)
//	sourcemap (file,   required)  — .zip archive of sourcemaps
//
// Contents are extracted under <DownloadsRoot>/<project>/<version>.
// Existing files are overwritten (overwrite/merge semantics).
func (s *Server) handleUpload(w http.ResponseWriter, r *http.Request) {
	// Cap the entire request body to MaxUploadSize+overhead. ParseMultipartForm
	// also enforces in-memory limits; spillover goes to temp files.
	r.Body = http.MaxBytesReader(w, r.Body, s.cfg.MaxUploadSize+1<<20)

	if err := r.ParseMultipartForm(32 << 20); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, http.StatusRequestEntityTooLarge,
				fmt.Sprintf("upload exceeds max size of %d bytes", s.cfg.MaxUploadSize))
			return
		}
		writeError(w, http.StatusBadRequest, "invalid multipart form: "+err.Error())
		return
	}

	project := r.FormValue("project")
	version := r.FormValue("version")
	if err := validateName("project", project); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := validateName("version", version); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	file, _, err := r.FormFile("sourcemap")
	if err != nil {
		writeError(w, http.StatusBadRequest, "missing 'sourcemap' file field")
		return
	}
	defer file.Close()

	// Enforce the upload size cap by reading at most MaxUploadSize+1 bytes.
	// multipart's header.Size is not always populated for streamed uploads,
	// so we count bytes ourselves.
	limited := io.LimitReader(file, s.cfg.MaxUploadSize+1)
	zipBytes, err := io.ReadAll(limited)
	if err != nil {
		writeError(w, http.StatusBadRequest, "failed to read upload: "+err.Error())
		return
	}
	if int64(len(zipBytes)) > s.cfg.MaxUploadSize {
		writeError(w, http.StatusRequestEntityTooLarge,
			fmt.Sprintf("upload exceeds max size of %d bytes", s.cfg.MaxUploadSize))
		return
	}

	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid zip archive: "+err.Error())
		return
	}

	destDir := filepath.Join(s.cfg.DownloadsRoot, project, version)
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		s.logger.Error("mkdir failed", "dir", destDir, "err", err)
		writeError(w, http.StatusInternalServerError, "failed to prepare destination")
		return
	}

	// Resolve destDir to absolute, cleaned path for zip-slip checks.
	absDest, err := filepath.Abs(destDir)
	if err != nil {
		s.logger.Error("abs path failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}

	extracted, err := extractZip(zr, absDest)
	if err != nil {
		s.logger.Error("extract failed", "project", project, "version", version, "err", err)
		writeError(w, http.StatusBadRequest, "extraction failed: "+err.Error())
		return
	}

	s.logger.Info("upload accepted",
		"project", project, "version", version,
		"path", destDir, "files", extracted)

	writeJSON(w, http.StatusCreated, uploadResponse{
		Status:         "ok",
		Path:           destDir,
		FilesExtracted: extracted,
	})
}

// extractZip writes all entries of zr under destDir (absolute, cleaned).
// It rejects entries that would escape destDir (zip-slip) or that are
// absolute paths or symlinks. Returns count of regular files written.
func extractZip(zr *zip.Reader, destDir string) (int, error) {
	files := 0
	for _, f := range zr.File {
		if err := writeZipEntry(f, destDir); err != nil {
			return files, err
		}
		if !f.FileInfo().IsDir() {
			files++
		}
	}
	return files, nil
}

func writeZipEntry(f *zip.File, destDir string) error {
	name := f.Name

	// Reject absolute paths and Windows-style absolute (drive-letter) paths.
	if strings.HasPrefix(name, "/") || strings.HasPrefix(name, `\`) ||
		(len(name) >= 2 && name[1] == ':') {
		return fmt.Errorf("absolute path in zip: %q", name)
	}

	// Reject symlinks and other non-regular file modes.
	mode := f.Mode()
	if mode&os.ModeSymlink != 0 {
		return fmt.Errorf("symlink not allowed in zip: %q", name)
	}
	if !mode.IsRegular() && !f.FileInfo().IsDir() {
		return fmt.Errorf("unsupported file type in zip: %q", name)
	}

	// Resolve target path and verify containment.
	target := filepath.Join(destDir, filepath.FromSlash(name))
	cleanTarget := filepath.Clean(target)
	// destDir is already absolute+cleaned by caller.
	if cleanTarget != destDir &&
		!strings.HasPrefix(cleanTarget, destDir+string(os.PathSeparator)) {
		return fmt.Errorf("zip entry escapes destination: %q", name)
	}

	if f.FileInfo().IsDir() {
		return os.MkdirAll(cleanTarget, 0o755)
	}

	if err := os.MkdirAll(filepath.Dir(cleanTarget), 0o755); err != nil {
		return err
	}

	rc, err := f.Open()
	if err != nil {
		return fmt.Errorf("open zip entry %q: %w", name, err)
	}
	defer rc.Close()

	out, err := os.OpenFile(cleanTarget,
		os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return fmt.Errorf("create %q: %w", cleanTarget, err)
	}
	if _, err := io.Copy(out, rc); err != nil {
		out.Close()
		return fmt.Errorf("write %q: %w", cleanTarget, err)
	}
	if err := out.Close(); err != nil {
		return fmt.Errorf("close %q: %w", cleanTarget, err)
	}
	return nil
}
