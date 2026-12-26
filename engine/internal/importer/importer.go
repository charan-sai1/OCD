// Package importer copies media off a phone into date-organized folders on a
// destination drive, verifies every byte that lands, and only then (optionally)
// deletes the verified originals from the phone.
//
// Safety model:
//   - Nothing is ever deleted unless it was hashed, copied, and re-read from
//     the destination and the two hashes match.
//   - DryRun (default) reports what would happen and touches nothing.
//   - Files already present on the destination are never copied again.
package importer

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"hash"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"ocd/internal/hashx"
)

type hasher struct{ h hash.Hash }

func newHasher() *hasher                      { return &hasher{sha256.New()} }
func (x *hasher) Write(p []byte) (int, error) { return x.h.Write(p) }
func (x *hasher) sum() string                 { return hex.EncodeToString(x.h.Sum(nil)) }

// RemoteFile describes a file on the source (phone).
type RemoteFile struct {
	RelPath string    `json:"relPath"`
	Size    int64     `json:"size"`
	ModTime time.Time `json:"modTime"`
}

// Source is a place media can be read from and (optionally) removed from.
type Source interface {
	Name() string
	List() ([]RemoteFile, error)
	Open(rel string) (io.ReadCloser, error)
	Remove(rel string) error
}

// Options controls an import run.
type Options struct {
	DestRoot          string // e.g. "E:/Photos"
	Layout            string // "YYYY/MM" (default)
	DeleteAfterVerify bool   // wipe verified originals from the phone
	DryRun            bool
	MediaExts         []string // optional filter; empty = all files
	Index             *Index   // known identities on the destination
	Progress          func(Progress)

	// Duplicate handling.
	// DupCheck:  "content" (default, compares file bytes) | "name" (filename+size, much faster)
	// DupAction: "skip" (default, don't copy a file already on the drive) | "copy" (keep every copy)
	DupCheck  string
	DupAction string
}

// Progress reports import progress.
type Progress struct {
	Phase   string `json:"phase"` // "list","copy","verify","delete","done"
	Done    int    `json:"done"`
	Total   int    `json:"total"`
	Message string `json:"message"`
}

// Result summarises an import run.
type Result struct {
	Imported []ImportedFile `json:"imported"`
	Skipped  []ImportedFile `json:"skipped"` // already on drive
	Deleted  []string       `json:"deleted"` // removed from phone
	Errors   []string       `json:"errors"`
	Bytes    int64          `json:"bytes"`
}

// ImportedFile is one handled file.
type ImportedFile struct {
	From string `json:"from"`
	To   string `json:"to"`
	Size int64  `json:"size"`
	Hash string `json:"hash"`
}

var defaultMedia = []string{
	".jpg", ".jpeg", ".png", ".gif", ".bmp", ".webp", ".heic", ".heif", ".avif",
	".tif", ".tiff", ".dng", ".cr2", ".cr3", ".nef", ".arw", ".raf", ".orf", ".rw2", ".pef",
	".mp4", ".mov", ".m4v", ".3gp", ".avi", ".mkv", ".webm", ".wmv",
}

func (o Options) allows(name string) bool {
	if len(o.MediaExts) == 0 {
		return true
	}
	ext := filepath.Ext(name)
	return containsFold(o.MediaExts, ext)
}

// DefaultMediaExts returns the media extensions the importer recognises.
func DefaultMediaExts() []string {
	out := make([]string, len(defaultMedia))
	copy(out, defaultMedia)
	return out
}

func containsFold(list []string, s string) bool {
	for _, e := range list {
		if len(e) == len(s) {
			match := true
			for i := 0; i < len(s); i++ {
				a, b := e[i], s[i]
				if 'A' <= a && a <= 'Z' {
					a += 'a' - 'A'
				}
				if 'A' <= b && b <= 'Z' {
					b += 'a' - 'A'
				}
				if a != b {
					match = false
					break
				}
			}
			if match {
				return true
			}
		}
	}
	return false
}

// Import runs the copy/verify(/delete) pipeline.
func Import(src Source, opts Options) (Result, error) {
	var res Result
	emit := func(p Progress) {
		if opts.Progress != nil {
			opts.Progress(p)
		}
	}
	if rooted, ok := src.(interface{ RootPath() string }); ok && pathsOverlap(rooted.RootPath(), opts.DestRoot) {
		return res, fmt.Errorf("source and destination folders cannot be the same or contain one another")
	}
	if opts.Layout == "" {
		opts.Layout = "YYYY/MM"
	}
	if opts.DupCheck == "" {
		opts.DupCheck = "content"
	}
	if opts.DupAction == "" {
		opts.DupAction = "skip"
	}
	if !opts.DryRun {
		if err := os.MkdirAll(opts.DestRoot, 0o755); err != nil {
			return res, err
		}
	}

	emit(Progress{Phase: "list"})
	files, err := src.List()
	if err != nil {
		return res, err
	}
	total := 0
	for _, f := range files {
		if opts.allows(f.RelPath) {
			total++
		}
	}

	// Each run gets its own staging directory. Concurrent imports must never
	// clean up one another's temporary files.
	runStage := ""
	if !opts.DryRun {
		stage := filepath.Join(opts.DestRoot, ".ocd-incoming")
		if err := os.MkdirAll(stage, 0o700); err != nil { return res, err }
		var err error
		runStage, err = os.MkdirTemp(stage, "run-")
		if err != nil { return res, err }
		defer os.RemoveAll(runStage)
	}

	i := 0
	for _, f := range files {
		if !opts.allows(f.RelPath) {
			continue
		}
		i++
		emit(Progress{Phase: "copy", Done: i, Total: total, Message: f.RelPath})

		// skipDuplicate records a file we deliberately did not copy. It is safe
		// to wipe from the phone because identical content is already verified
		// to be on the drive.
		skipDuplicate := func(hash string, contentVerified bool) {
			res.Skipped = append(res.Skipped, ImportedFile{From: f.RelPath, Hash: hash, Size: f.Size})
			if opts.DeleteAfterVerify && !contentVerified {
				// Filename + size is only a candidate match, never proof of identical bytes.
				res.Errors = append(res.Errors, fmt.Sprintf("kept %s: filename and size match only; source was not deleted", f.RelPath))
				return
			}
			if opts.DeleteAfterVerify {
				if err := removeVerifiedSource(src, f.RelPath, hash); err != nil {
					res.Errors = append(res.Errors, fmt.Sprintf("delete %s: %v", f.RelPath, err))
				} else {
					res.Deleted = append(res.Deleted, f.RelPath)
				}
			}
		}

		// Fast path: in "name" mode we can spot duplicates from the listing
		// alone, without reading the file at all.
		if opts.DupAction == "skip" && opts.DupCheck == "name" && opts.Index != nil {
			if opts.Index.HasVerified(nameKey(f.RelPath, f.Size), "name", opts.DestRoot) {
				skipDuplicate("", false)
				continue
			}
		}

		if opts.DryRun {
			res.Imported = append(res.Imported, ImportedFile{From: f.RelPath, Size: f.Size})
			res.Bytes += f.Size
			continue
		}

		// 1) Stream from the phone into a temp file, hashing as we go.
		tempFile, err := os.CreateTemp(runStage, "media-*.tmp")
		if err != nil {
			res.Errors = append(res.Errors, fmt.Sprintf("stage %s: %v", f.RelPath, err))
			continue
		}
		tmp := tempFile.Name()
		if err := tempFile.Close(); err != nil {
			res.Errors = append(res.Errors, fmt.Sprintf("stage %s: %v", f.RelPath, err))
			_ = os.Remove(tmp)
			continue
		}
		h, err := streamToFile(src, f.RelPath, tmp)
		if err != nil {
			res.Errors = append(res.Errors, fmt.Sprintf("read %s: %v", f.RelPath, err))
			_ = os.Remove(tmp)
			continue
		}

		if err := os.Chmod(tmp, 0o644); err != nil {
			res.Errors = append(res.Errors, fmt.Sprintf("set permissions %s: %v", f.RelPath, err))
			_ = os.Remove(tmp)
			continue
		}
		if !f.ModTime.IsZero() {
			if err := os.Chtimes(tmp, f.ModTime, f.ModTime); err != nil {
				res.Errors = append(res.Errors, fmt.Sprintf("preserve timestamp %s: %v", f.RelPath, err))
				_ = os.Remove(tmp)
				continue
			}
		}

		// 2) Duplicate check: content hash, or filename+size.
		key := h
		if opts.DupCheck == "name" {
			var n int64
			if fi, err := os.Stat(tmp); err == nil {
				n = fi.Size()
			}
			key = nameKey(f.RelPath, n)
		}
		if opts.DupAction == "skip" && opts.Index != nil && opts.Index.HasVerified(key, opts.DupCheck, opts.DestRoot) {
			_ = os.Remove(tmp)
			skipDuplicate(h, opts.DupCheck != "name")
			continue
		}

		// 3) Move into the date-organized destination.
		dest := filepath.Join(opts.DestRoot, datePath(f, opts.Layout), filepath.Base(f.RelPath))
		dest = uniquePath(dest)
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			res.Errors = append(res.Errors, err.Error())
			_ = os.Remove(tmp)
			continue
		}
		published, publishErr := publishStaged(tmp, dest)
		if publishErr != nil {
			res.Errors = append(res.Errors, fmt.Sprintf("move %s: %v", f.RelPath, publishErr))
			_ = os.Remove(tmp)
			continue
		}
		dest = published

		// 4) Verify: re-hash what actually landed on disk.
		got, err := hashx.File(dest)
		if err != nil || got != h {
			res.Errors = append(res.Errors, fmt.Sprintf("VERIFY FAILED for %s (will not delete from phone)", f.RelPath))
			continue // leave a possible stray copy, but never delete the phone original
		}
		if opts.Index != nil {
			opts.Index.Add(key, dest)
		}
		res.Imported = append(res.Imported, ImportedFile{From: f.RelPath, To: dest, Size: f.Size, Hash: h})
		res.Bytes += f.Size

		// 5) Only now, verified, wipe the original from the phone.
		if opts.DeleteAfterVerify {
			if err := removeVerifiedSource(src, f.RelPath, h); err != nil {
				res.Errors = append(res.Errors, fmt.Sprintf("delete %s: %v", f.RelPath, err))
			} else {
				res.Deleted = append(res.Deleted, f.RelPath)
			}
		}
	}

	emit(Progress{Phase: "done", Done: len(res.Imported)})
	return res, nil
}

// removeVerifiedSource re-reads the source immediately before deletion. The
// destination hash alone cannot protect a source that changed after it was copied.
func removeVerifiedSource(src Source, rel, expected string) error {
	if expected == "" {
		return fmt.Errorf("refusing to delete %s without a verified content hash", rel)
	}
	rc, err := src.Open(rel)
	if err != nil { return err }
	h := sha256.New()
	_, readErr := io.Copy(h, rc)
	closeErr := rc.Close()
	if readErr != nil { return readErr }
	if closeErr != nil { return closeErr }
	if hex.EncodeToString(h.Sum(nil)) != expected {
		return fmt.Errorf("source %s changed after verification; original retained", rel)
	}
	return src.Remove(rel)
}

func streamToFile(src Source, rel, dst string) (string, error) {
	rc, err := src.Open(rel)
	if err != nil { return "", err }
	out, err := os.Create(dst)
	if err != nil { _ = rc.Close(); return "", err }
	h := newHasher()
	_, copyErr := io.Copy(io.MultiWriter(out, h), rc)
	syncErr := out.Sync()
	closeOutErr := out.Close()
	closeSourceErr := rc.Close()
	if copyErr != nil { return "", copyErr }
	if syncErr != nil { return "", syncErr }
	if closeOutErr != nil { return "", closeOutErr }
	if closeSourceErr != nil { return "", closeSourceErr }
	return h.sum(), nil
}

var dateRe = regexp.MustCompile(`(19|20)\d{2}(0[1-9]|1[0-2])(0[1-9]|[12]\d|3[01])`)

// datePath derives YYYY/MM from a filename date (e.g. IMG_20250219_...), else mtime.
func datePath(f RemoteFile, layout string) string {
	y, m := f.ModTime.Year(), f.ModTime.Month()
	if mm := dateRe.FindString(filepath.Base(f.RelPath)); mm != "" {
		if t, err := time.Parse("20060102", mm); err == nil {
			y, m = t.Year(), t.Month()
		}
	}
	if y < 1990 {
		return "unsorted"
	}
	if layout == "YYYY/MM/DD" {
		return fmt.Sprintf("%04d/%02d/%02d", y, int(m), f.ModTime.Day())
	}
	return fmt.Sprintf("%04d/%02d", y, int(m))
}

// nameKey is the duplicate identity used in "name" mode: size + lowercased
// filename. Cheap and stable — it needs no file reading.
func nameKey(rel string, size int64) string {
	return fmt.Sprintf("%d:%s", size, strings.ToLower(filepath.Base(rel)))
}

func publishStaged(src, desired string) (string, error) {
	for attempt := 0; attempt < 32; attempt++ {
		candidate := uniquePath(desired)
		if err := os.Link(src, candidate); err == nil {
			_ = os.Remove(src)
			return candidate, nil
		} else if os.IsExist(err) {
			continue
		}
		// Filesystems without hard-link support still get an exclusive,
		// verified copy. No rename can replace an existing destination.
		if err := copyFile(src, candidate); err == nil {
			_ = os.Remove(src)
			return candidate, nil
		} else if os.IsExist(err) {
			continue
		} else {
			return "", err
		}
	}
	return "", fmt.Errorf("could not reserve a unique destination for %s", desired)
}

func copyFile(src, dst string) error {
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
	if err := os.Chtimes(dst, info.ModTime(), info.ModTime()); err != nil {
		_ = os.Remove(dst)
		return err
	}
	return nil
}

func uniquePath(p string) string {
	if _, err := os.Lstat(p); os.IsNotExist(err) { return p } else if err != nil { return p }
	dir := filepath.Dir(p)
	base := filepath.Base(p)
	ext := filepath.Ext(base)
	name := strings.TrimSuffix(base, ext)
	for i := 1; ; i++ {
		candidate := filepath.Join(dir, fmt.Sprintf("%s (%d)%s", name, i, ext))
		_, err := os.Lstat(candidate)
		if os.IsNotExist(err) { return candidate }
		if err != nil { return p }
	}
}


func pathsOverlap(a, b string) bool {
	absA, errA := canonicalForOverlap(a)
	absB, errB := canonicalForOverlap(b)
	if errA != nil || errB != nil { return false }
	within := func(parent, child string) bool {
		rel, err := filepath.Rel(parent, child)
		if err != nil { return false }
		return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
	}
	return within(absA, absB) || within(absB, absA)
}

func canonicalForOverlap(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil { return "", err }
	current := abs
	var missing []string
	for {
		resolved, resolveErr := filepath.EvalSymlinks(current)
		if resolveErr == nil {
			for i := len(missing)-1; i >= 0; i-- { resolved = filepath.Join(resolved, missing[i]) }
			return filepath.Clean(resolved), nil
		}
		if !os.IsNotExist(resolveErr) { return "", resolveErr }
		parent := filepath.Dir(current)
		if parent == current { return "", resolveErr }
		missing = append(missing, filepath.Base(current))
		current = parent
	}
}
