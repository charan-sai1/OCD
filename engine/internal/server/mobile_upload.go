package server

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"ocd/internal/hashx"
)

const maxMobileUploadBytes int64 = 200 << 30

// mobileUpload streams one media file into the configured inbox. The upload is
// staged outside the visible inbox, synced, hashed and only then published.
func (s *Server) mobileUpload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	inbox := s.phone.get().Inbox
	if inbox == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "configure a phone inbox on the computer first"})
		return
	}
	info, err := os.Stat(inbox)
	if err != nil || !info.IsDir() {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "the configured phone inbox is not available"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxMobileUploadBytes)
	reader, err := r.MultipartReader()
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "expected a multipart file upload"})
		return
	}

	stage := filepath.Join(inbox, ".ocd-mobile-incoming")
	if err := validateInboxParent(inbox, stage); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	if err := os.MkdirAll(stage, 0o700); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	if err := validateInboxParent(inbox, stage); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}

	var relativePath, assetID, createdAt, filename, tempPath string
	var size int64
	var digest string
	fileCount := 0
	cleanup := func() { if tempPath != "" { _ = os.Remove(tempPath) } }
	defer cleanup()

	for {
		part, nextErr := reader.NextPart()
		if nextErr == io.EOF { break }
		if nextErr != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": nextErr.Error()})
			return
		}
		switch part.FormName() {
		case "relativePath":
			b, readErr := io.ReadAll(io.LimitReader(part, 4096))
			_ = part.Close()
			if readErr != nil { writeJSON(w, http.StatusBadRequest, map[string]any{"error": readErr.Error()}); return }
			relativePath = strings.TrimSpace(string(b))
		case "assetId":
			b, readErr := io.ReadAll(io.LimitReader(part, 4096))
			_ = part.Close()
			if readErr != nil { writeJSON(w, http.StatusBadRequest, map[string]any{"error": readErr.Error()}); return }
			assetID = strings.TrimSpace(string(b))
		case "createdAt":
			b, readErr := io.ReadAll(io.LimitReader(part, 64))
			_ = part.Close()
			if readErr != nil { writeJSON(w, http.StatusBadRequest, map[string]any{"error": readErr.Error()}); return }
			createdAt = strings.TrimSpace(string(b))
		case "file":
			fileCount++
			if fileCount > 1 {
				_ = part.Close()
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": "upload one file per request"})
				return
			}
			filename = filepath.Base(strings.ReplaceAll(part.FileName(), "\\", "/"))
			tmp, createErr := os.CreateTemp(stage, "upload-*.part")
			if createErr != nil {
				_ = part.Close()
				writeJSON(w, http.StatusInternalServerError, map[string]any{"error": createErr.Error()})
				return
			}
			tempPath = tmp.Name()
			h := sha256.New()
			size, err = io.Copy(io.MultiWriter(tmp, h), part)
			partErr := part.Close()
			syncErr := tmp.Sync()
			closeErr := tmp.Close()
			if err != nil || partErr != nil || syncErr != nil || closeErr != nil {
				if err != nil { writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
				} else if partErr != nil { writeJSON(w, http.StatusBadRequest, map[string]any{"error": partErr.Error()})
				} else if syncErr != nil { writeJSON(w, http.StatusInternalServerError, map[string]any{"error": syncErr.Error()})
				} else { writeJSON(w, http.StatusInternalServerError, map[string]any{"error": closeErr.Error()}) }
				return
			}
			digest = hex.EncodeToString(h.Sum(nil))
		default:
			_, _ = io.Copy(io.Discard, io.LimitReader(part, 4096))
			_ = part.Close()
		}
	}

	if fileCount != 1 || tempPath == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "file field is required"})
		return
	}
	if createdAt != "" {
		if millis, parseErr := strconv.ParseInt(createdAt, 10, 64); parseErr == nil && millis > 0 {
			created := time.UnixMilli(millis)
			if created.Before(time.Now().Add(24*time.Hour)) {
				_ = os.Chtimes(tempPath, created, created)
			}
		}
	}
	if err := os.Chmod(tempPath, 0o644); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	if relativePath == "" { relativePath = filename }
	rel, err := safeMobileRelativePath(relativePath)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	if !mediaExtensions()[strings.ToLower(filepath.Ext(rel))] {
		writeJSON(w, http.StatusUnsupportedMediaType, map[string]any{"error": "only supported photo and video formats can be uploaded"})
		return
	}

	baseTarget := filepath.Join(inbox, rel)
	parent := filepath.Dir(baseTarget)
	if err := validateInboxParent(inbox, parent); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	if err := os.MkdirAll(parent, 0o755); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	if err := validateInboxParent(inbox, parent); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	var target string
	published := false
	for attempt := 0; attempt < 32; attempt++ {
		var alreadyThere bool
		target, alreadyThere, err = mobileUploadTarget(baseTarget, digest)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		if alreadyThere {
			writeJSON(w, http.StatusOK, map[string]any{
				"uploaded": false, "duplicate": true, "assetId": assetID,
				"relativePath": rel, "storedPath": target, "size": size, "sha256": digest,
			})
			return
		}
		err = copyMobileUpload(tempPath, target, digest)
		if os.IsExist(err) { continue } // another upload claimed this name; choose a new one
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		published = true
		break
	}
	if !published {
		writeJSON(w, http.StatusConflict, map[string]any{"error": "could not reserve a unique destination after repeated name collisions"})
		return
	}
	_ = os.Remove(tempPath)
	tempPath = ""
	s.emitJSON("mobile-upload", 1, 1, rel)
	writeJSON(w, http.StatusOK, map[string]any{
		"uploaded": true, "duplicate": false, "assetId": assetID,
		"relativePath": rel, "storedPath": target, "size": size, "sha256": digest,
	})
}

func validateInboxParent(inbox, parent string) error {
	inboxAbs, err := filepath.Abs(inbox)
	if err != nil { return err }
	parentAbs, err := filepath.Abs(parent)
	if err != nil { return err }
	rel, err := filepath.Rel(inboxAbs, parentAbs)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("upload destination must stay inside the configured inbox")
	}
	inboxReal, err := filepath.EvalSymlinks(inboxAbs)
	if err != nil { return err }
	current := inboxAbs
	if rel != "." {
		for _, part := range strings.Split(rel, string(filepath.Separator)) {
			if part == "" || part == "." { continue }
			current = filepath.Join(current, part)
			info, statErr := os.Lstat(current)
			if os.IsNotExist(statErr) { continue }
			if statErr != nil { return statErr }
			if info.Mode()&os.ModeSymlink != 0 {
				resolved, resolveErr := filepath.EvalSymlinks(current)
				if resolveErr != nil { return resolveErr }
				if !sameOrInside(inboxReal, resolved) {
					return fmt.Errorf("upload path crosses a symbolic link outside the phone inbox")
				}
			} else if !info.IsDir() {
				return fmt.Errorf("upload path component is not a directory: %s", current)
			}
		}
	}
	parentReal, err := filepath.EvalSymlinks(parentAbs)
	if os.IsNotExist(err) { return nil } // pre-create validation; the caller checks again after MkdirAll
	if err != nil { return err }
	if !sameOrInside(inboxReal, parentReal) {
		return fmt.Errorf("upload destination resolves outside the configured inbox")
	}
	return nil
}

func safeMobileRelativePath(raw string) (string, error) {
	normal := strings.ReplaceAll(strings.TrimSpace(raw), "\\", "/")
	if normal == "" || strings.HasPrefix(normal, "/") || strings.Contains(normal, ":") {
		return "", fmt.Errorf("invalid relative file path")
	}
	clean := filepath.Clean(filepath.FromSlash(normal))
	sep := string(filepath.Separator)
	if clean == "." || clean == ".." || filepath.IsAbs(clean) ||
		filepath.VolumeName(clean) != "" || strings.HasPrefix(clean, ".."+sep) {
		return "", fmt.Errorf("file path must stay inside the phone inbox")
	}
	return clean, nil
}

func mobileUploadTarget(path, expectedHash string) (string, bool, error) {
	ext := filepath.Ext(path)
	stem := strings.TrimSuffix(path, ext)
	for n := 0; ; n++ {
		candidate := path
		if n > 0 { candidate = fmt.Sprintf("%s (%d)%s", stem, n, ext) }
		_, err := os.Lstat(candidate)
		if os.IsNotExist(err) { return candidate, false, nil }
		if err != nil { return "", false, err }
		got, hashErr := hashx.File(candidate)
		if hashErr == nil && got == expectedHash { return candidate, true, nil }
	}
}

func copyMobileUpload(src, dst, expectedHash string) error {
	// The staging file and inbox share a volume. Prefer an exclusive hard link
	// to avoid a second full write for large videos; unsupported filesystems use
	// the verified copy fallback below.
	if err := os.Link(src, dst); err == nil {
		got, hashErr := hashx.File(dst)
		if hashErr != nil || got != expectedHash {
			_ = os.Remove(dst)
			if hashErr != nil { return hashErr }
			return fmt.Errorf("uploaded file failed SHA-256 verification")
		}
		if err := os.Remove(src); err != nil {
			_ = os.Remove(dst)
			return err
		}
		return nil
	}
	in, err := os.Open(src)
	if err != nil { return err }
	defer in.Close()
	info, err := in.Stat()
	if err != nil { return err }
	mode := info.Mode().Perm()
	if mode == 0 { mode = 0o600 }
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil { return err }
	_, copyErr := io.Copy(out, in)
	syncErr := out.Sync()
	closeErr := out.Close()
	if copyErr != nil || syncErr != nil || closeErr != nil {
		_ = os.Remove(dst)
		if copyErr != nil { return copyErr }
		if syncErr != nil { return syncErr }
		return closeErr
	}
	if err := os.Chmod(dst, mode); err != nil { _ = os.Remove(dst); return err }
	if err := os.Chtimes(dst, info.ModTime(), info.ModTime()); err != nil { _ = os.Remove(dst); return err }
	got, err := hashx.File(dst)
	if err != nil || got != expectedHash {
		_ = os.Remove(dst)
		if err != nil { return err }
		return fmt.Errorf("uploaded file failed SHA-256 verification")
	}
	return nil
}
