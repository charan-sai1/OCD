// Package dedupe finds duplicate files by content (not just name) and can
// move the redundant copies into a quarantine folder. It never hard-deletes:
// the default action is a non-destructive move, and every destructive step
// must be opted into explicitly by the caller.
package dedupe

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"ocd/internal/hashx"
)

// Options controls a duplicate scan.
type Options struct {
	Dirs     []string // roots to scan
	MinSize  int64    // ignore files smaller than this (bytes); default 1
	Exclude      []string // directory base-names to skip anywhere
	ExcludePaths []string // absolute folders to omit when they are inside a scan root
	Partial      int64    // partial-hash window; default 64 KiB
	Progress func(Progress)
}

// Progress is emitted during scanning/hashing.
type Progress struct {
	Phase   string // "scan", "partial", "full", "done"
	Done    int
	Total   int
	Message string
}

// File is a scanned file.
type File struct {
	Path    string    `json:"path"`
	Root    string    `json:"root"`
	Size    int64     `json:"size"`
	ModTime time.Time `json:"modTime"`
}

// Group is a set of files with identical content.
type Group struct {
	Hash  string `json:"hash"`
	Size  int64  `json:"size"`
	Files []File `json:"files"`
}

// Result is the outcome of FindDuplicates.
type Result struct {
	Groups           []Group `json:"groups"`
	TotalFiles       int     `json:"totalFiles"`
	DuplicateFiles   int     `json:"duplicateFiles"`  // files that have at least one twin
	RedundantCopies  int     `json:"redundantCopies"` // files beyond the first in each group
	ReclaimableBytes int64   `json:"reclaimableBytes"`
}

var defaultExclude = []string{
	"$RECYCLE.BIN", "System Volume Information", ".Spotlight-V100", ".Trashes",
	".fseventsd", "@eaDir", "#recycle", ".git", "node_modules",
	".ocd-incoming", ".ocd-mobile-incoming",
}

func (o Options) excludedDir(name string) bool {
	for _, e := range defaultExclude {
		if strings.EqualFold(name, e) { return true }
	}
	for _, e := range o.Exclude {
		if strings.EqualFold(name, e) { return true }
	}
	return false
}

// Scan walks the roots and returns candidate files (size >= MinSize).
func Scan(opts Options, progress func(Progress)) ([]File, error) {
	if opts.MinSize <= 0 {
		opts.MinSize = 1
	}
	emit := func(p Progress) {
		if progress != nil {
			progress(p)
		}
	}

	var files []File
	// A user may select both a parent folder and one of its subfolders, or
	// the same library through two mount aliases. Do not let one physical file
	// appear twice in a result group: quarantine could otherwise mistake the
	// repeated path for a second copy.
	seenPaths := make(map[string]struct{})
	for _, root := range opts.Dirs {
		rootAbs, err := filepath.Abs(root)
		if err != nil {
			rootAbs = root
		}
		var excludedPaths []string
		for _, excluded := range opts.ExcludePaths {
			excludedAbs, absErr := filepath.Abs(excluded)
			if absErr == nil && pathWithin(rootAbs, excludedAbs) {
				excludedPaths = append(excludedPaths, excludedAbs)
			}
		}
		walkErr := filepath.WalkDir(rootAbs, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err // fail closed; never report an incomplete scan as complete
			}
			if d.IsDir() {
				for _, excluded := range excludedPaths {
					if samePath(path, excluded) || pathWithin(excluded, path) {
						return filepath.SkipDir
					}
				}
				if path != rootAbs && opts.excludedDir(d.Name()) {
					return filepath.SkipDir
				}
				return nil
			}
			if d.Name() == manifestFileName || strings.HasPrefix(d.Name(), ".ocd-manifest-") {
				return nil
			}
			if d.Type()&os.ModeSymlink != 0 {
				return nil
			}
			info, err := d.Info()
			if err != nil {
				return err
			}
			canonicalPath, err := filepath.EvalSymlinks(path)
			if err != nil {
				return fmt.Errorf("resolve scanned file %s: %w", path, err)
			}
			canonicalPath, err = filepath.Abs(canonicalPath)
			if err != nil {
				return fmt.Errorf("canonicalize scanned file %s: %w", path, err)
			}
			pathIdentity := filepath.Clean(canonicalPath)
			if caseInsensitiveFS {
				pathIdentity = strings.ToLower(pathIdentity)
			}
			if _, exists := seenPaths[pathIdentity]; exists {
				return nil
			}
			seenPaths[pathIdentity] = struct{}{}
			if info.Size() < opts.MinSize {
				return nil
			}
			files = append(files, File{
				Path:    path,
				Root:    rootAbs,
				Size:    info.Size(),
				ModTime: info.ModTime(),
			})
			if len(files)%2000 == 0 {
				emit(Progress{Phase: "scan", Done: len(files), Message: path})
			}
			return nil
		})
		if walkErr != nil {
			return files, walkErr
		}
	}
	emit(Progress{Phase: "scan", Done: len(files)})
	return files, nil
}

// FindDuplicates returns content-identical groups using a 3-stage pipeline:
// size -> partial hash -> full hash. This avoids reading files that cannot match.
func FindDuplicates(opts Options, progress func(Progress)) (Result, error) {
	emit := func(p Progress) {
		if progress != nil {
			progress(p)
		}
	}
	if opts.Partial <= 0 {
		opts.Partial = 64 * 1024
	}

	files, err := Scan(opts, progress)
	if err != nil {
		return Result{}, err
	}
	res := Result{TotalFiles: len(files)}

	// Stage 1: group by size (only sizes with >1 file can be duplicates).
	bySize := map[int64][]File{}
	for _, f := range files {
		bySize[f.Size] = append(bySize[f.Size], f)
	}
	var cand []File
	for _, fs := range bySize {
		if len(fs) > 1 {
			cand = append(cand, fs...)
		}
	}

	// Stage 2: partial hash within size groups.
	byPartial := map[string][]File{}
	for i, f := range cand {
		if i%200 == 0 {
			emit(Progress{Phase: "partial", Done: i, Total: len(cand), Message: f.Path})
		}
		h, err := hashx.Partial(f.Path, opts.Partial)
		if err != nil {
			return Result{}, fmt.Errorf("partial hash %s: %w", f.Path, err)
		}
		key := fmt.Sprintf("%d:%s", f.Size, h)
		byPartial[key] = append(byPartial[key], f)
	}

	// Stage 3: full hash for partial matches only.
	byFull := map[string][]File{}
	n := 0
	for _, fs := range byPartial {
		if len(fs) < 2 {
			continue
		}
		for _, f := range fs {
			n++
			emit(Progress{Phase: "full", Done: n, Message: f.Path})
			h, err := hashx.File(f.Path)
			if err != nil {
				return Result{}, fmt.Errorf("full hash %s: %w", f.Path, err)
			}
			byFull[h] = append(byFull[h], f)
		}
	}

	for h, fs := range byFull {
		if len(fs) < 2 {
			continue
		}
		sort.Slice(fs, func(i, j int) bool { return fs[i].Path < fs[j].Path })
		res.Groups = append(res.Groups, Group{Hash: h, Size: fs[0].Size, Files: fs})
		res.DuplicateFiles += len(fs)
		res.RedundantCopies += len(fs) - 1
		res.ReclaimableBytes += int64(len(fs)-1) * fs[0].Size
	}
	sort.Slice(res.Groups, func(i, j int) bool {
		return res.Groups[i].Size*int64(len(res.Groups[i].Files)) >
			res.Groups[j].Size*int64(len(res.Groups[j].Files))
	})
	emit(Progress{Phase: "done", Done: res.DuplicateFiles})
	return res, nil
}

// QuarantineOptions controls how redundant copies are handled.
type QuarantineOptions struct {
	QuarantineDir string // where redundant copies are moved
	ManifestPath  string // durable restore journal; defaults inside QuarantineDir
	Keep          string // keeper strategy: "first" (default), "shortest", "oldest"
	DryRun        bool
	Progress      func(Progress)
}

// QuarantineResult summarises a quarantine run.
type QuarantineResult struct {
	Moved        []MovedFile `json:"moved"`
	Errors       []string    `json:"errors"`
	Freed        int64       `json:"freed"`
	ManifestPath string      `json:"manifestPath"`
}

// MovedFile records a single quarantined file.
type MovedFile struct {
	From  string `json:"from"`
	To    string `json:"to"`
	Size  int64  `json:"size"`
	Group string `json:"group"`
}

// flatDest returns a free path for a copy inside dir. Kept for compatibility
// with older callers and tests; new quarantine runs preserve the source layout.
func flatDest(dir, name string, claimed map[string]bool) string {
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	cand := filepath.Join(dir, name)
	for i := 1; ; i++ {
		if !claimed[pathKey(cand)] {
			if _, err := os.Stat(cand); os.IsNotExist(err) {
				claimed[pathKey(cand)] = true
				return cand
			}
		}
		cand = filepath.Join(dir, fmt.Sprintf("%s (%d)%s", stem, i, ext))
	}
}

// caseInsensitiveFS reports whether this system compares paths
// case-insensitively, which decides how samePath is checked.
const caseInsensitiveFS = runtime.GOOS == "windows" || runtime.GOOS == "darwin"

// pathKey normalises a path for use as a map key on this system.
func pathKey(p string) string {
	p = filepath.Clean(p)
	if caseInsensitiveFS {
		return strings.ToLower(p)
	}
	return p
}

// samePath reports whether two paths point at the same location.
func samePath(a, b string) bool {
	ca, err1 := filepath.Abs(a)
	cb, err2 := filepath.Abs(b)
	if err1 != nil || err2 != nil {
		return filepath.Clean(a) == filepath.Clean(b)
	}
	return pathKey(ca) == pathKey(cb)
}

// Quarantine moves the non-keeper copies of each group into opts.QuarantineDir.
// Every copy lands directly in that folder, keeping only its own file name; if
// a name is already taken the usual " (1)", " (2)" suffix is added. The whole
// batch is planned before anything moves, so a preview and the move it
// previews agree on every destination. Non-destructive.
func Quarantine(groups []Group, opts QuarantineOptions) (QuarantineResult, error) {
	var out QuarantineResult
	if opts.Keep == "" {
		opts.Keep = "first"
	}
	if !opts.DryRun {
		if err := os.MkdirAll(opts.QuarantineDir, 0o755); err != nil {
			return out, err
		}
	}

	manifest := opts.ManifestPath
	if manifest == "" {
		manifest = manifestPath(opts.QuarantineDir)
	}
	out.ManifestPath = manifest
	claimed := map[string]bool{}
	for _, g := range groups {
		if len(g.Files) < 2 || g.Hash == "" {
			out.Errors = append(out.Errors, "skipped invalid duplicate group: missing hash or fewer than two files")
			continue
		}
		keeper := pickKeeper(g.Files, opts.Keep)
		keeperHash, keeperErr := hashx.File(keeper.Path)
		if keeperErr != nil || keeperHash != g.Hash {
			out.Errors = append(out.Errors, fmt.Sprintf("%s: keeper no longer matches scan; rescan before quarantine", keeper.Path))
			continue
		}
		for _, f := range g.Files {
			if f.Path == keeper.Path {
				continue
			}
			if pathWithin(f.Root, opts.QuarantineDir) {
				out.Errors = append(out.Errors, fmt.Sprintf("%s: quarantine folder is inside a scanned library; choose a separate folder", f.Path))
				continue
			}
			currentHash, hashErr := hashx.File(f.Path)
			if hashErr != nil || currentHash != g.Hash {
				out.Errors = append(out.Errors, fmt.Sprintf("%s: file changed or is unreadable since scan; skipped", f.Path))
				continue
			}
			dest := quarantineDest(opts.QuarantineDir, f, claimed)
			if err := validateContainedPath(opts.QuarantineDir, dest, true); err != nil {
				out.Errors = append(out.Errors, fmt.Sprintf("%s: unsafe quarantine destination: %v", f.Path, err))
				continue
			}
			if opts.DryRun {
				out.Moved = append(out.Moved, MovedFile{From: f.Path, To: dest, Size: f.Size, Group: g.Hash})
				out.Freed += f.Size
				continue
			}
			info, statErr := os.Stat(f.Path)
			if statErr != nil {
				out.Errors = append(out.Errors, fmt.Sprintf("%s: %v", f.Path, statErr))
				continue
			}
			if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
				out.Errors = append(out.Errors, fmt.Sprintf("%s: create quarantine folder: %v", f.Path, err))
				continue
			}
			if err := validateContainedPath(opts.QuarantineDir, dest, true); err != nil {
				out.Errors = append(out.Errors, fmt.Sprintf("%s: unsafe quarantine destination after folder creation: %v", f.Path, err))
				continue
			}
			now := time.Now().UTC()
			originalRoot := f.Root
			if originalRoot == "" { originalRoot = filepath.Dir(f.Path) }
			entryIndex, journalErr := addManifestEntry(manifest, ManifestEntry{
				Root: originalRoot, From: f.Path, To: dest, SHA256: g.Hash, Size: info.Size(),
				Mode: uint32(info.Mode().Perm()), ModTime: info.ModTime(),
				Status: "pending", CreatedAt: now, UpdatedAt: now,
			})
			if journalErr != nil {
				out.Errors = append(out.Errors, fmt.Sprintf("%s: could not write quarantine journal; not moved: %v", f.Path, journalErr))
				continue
			}
			moved, err := moveFile(f.Path, dest, g.Hash)
			if err != nil {
				// Keep the entry pending. Restore can determine from the two
				// paths and hashes whether the move happened before the error.
				out.Errors = append(out.Errors, fmt.Sprintf("%s: %v", f.Path, err))
				continue
			}
			if err := updateManifestEntry(manifest, entryIndex, "quarantined"); err != nil {
				// The pending journal entry is sufficient for recovery: Restore
				// verifies both paths and the recorded hash before doing anything.
				out.Errors = append(out.Errors, fmt.Sprintf("%s: moved, but journal status update failed: %v", f.Path, err))
			}
			out.Moved = append(out.Moved, MovedFile{From: f.Path, To: moved, Size: f.Size, Group: g.Hash})
			out.Freed += f.Size
		}
	}
	if opts.Progress != nil {
		opts.Progress(Progress{Phase: "done", Done: len(out.Moved)})
	}
	return out, nil
}

func pathWithin(parent, child string) bool {
	if parent == "" || child == "" { return false }
	p, err1 := filepath.Abs(parent)
	c, err2 := filepath.Abs(child)
	if err1 != nil || err2 != nil { return false }
	rel, err := filepath.Rel(p, c)
	if err != nil { return false }
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// quarantineDest keeps each source's relative directory structure. A short
// root fingerprint prevents two libraries with the same folder name colliding.
func quarantineDest(dir string, f File, claimed map[string]bool) string {
	root := filepath.Clean(f.Root)
	rel, err := filepath.Rel(root, f.Path)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		rel = filepath.Base(f.Path)
	}
	label := filepath.Base(root)
	if label == "." || label == string(filepath.Separator) || label == "" { label = "library" }
	label = strings.NewReplacer(":", "_", "/", "_", "\\", "_").Replace(label)
	sum := sha256.Sum256([]byte(root))
	base := filepath.Join(dir, fmt.Sprintf("%s-%s", label, hex.EncodeToString(sum[:4])), rel)
	candidate := base
	for n := 1; ; n++ {
		key := pathKey(candidate)
		if !claimed[key] {
			if _, err := os.Lstat(candidate); os.IsNotExist(err) {
				claimed[key] = true
				return candidate
			}
		}
		ext := filepath.Ext(base)
		stem := strings.TrimSuffix(base, ext)
		candidate = fmt.Sprintf("%s (%d)%s", stem, n, ext)
	}
}

func pickKeeper(files []File, strategy string) File {
	best := files[0]
	for _, f := range files[1:] {
		switch strategy {
		case "shortest":
			if len(f.Path) < len(best.Path) {
				best = f
			}
		case "oldest":
			if f.ModTime.Before(best.ModTime) {
				best = f
			}
		default: // "first" — files are pre-sorted by path
			if f.Path < best.Path {
				best = f
			}
		}
	}
	return best
}

// moveFile relocates src to dst and returns the path actually used. It refuses
// to move a file onto itself, and confirms every move afterwards: if the source
// is still there, or the destination is missing, it reports an error instead of
// letting the caller count the file as freed.
func moveFile(src, dst string, expectedHashes ...string) (string, error) {
	expected := ""
	if len(expectedHashes) > 0 { expected = expectedHashes[0] }
	if samePath(src, dst) {
		return "", fmt.Errorf("refusing to move a file onto itself")
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return "", err
	}
	if expected != "" {
		current, err := hashx.File(src)
		if err != nil { return "", err }
		if current != expected { return "", fmt.Errorf("source changed since duplicate scan") }
	}

	// Prefer an atomic, exclusive hard link on filesystems that support it.
	// This avoids copying terabytes on NTFS/APFS/ext4 while never replacing an
	// existing quarantine file. Unsupported filesystems fall back to a verified
	// exclusive copy.
	for attempt := 0; attempt < 32; attempt++ {
		candidate := uniquePath(dst)
		linkErr := os.Link(src, candidate)
		if linkErr != nil {
			if os.IsExist(linkErr) { continue }
			break
		}
		want := expected
		if want == "" {
			want, linkErr = hashx.File(src)
			if linkErr != nil { _ = os.Remove(candidate); return "", linkErr }
		}
		got, hashErr := hashx.File(candidate)
		if hashErr != nil || got != want {
			_ = os.Remove(candidate)
			if hashErr != nil { return "", hashErr }
			return "", fmt.Errorf("file changed while preparing quarantine; source retained")
		}
		if err := os.Remove(src); err != nil {
			_ = os.Remove(candidate)
			return "", err
		}
		// The source and destination shared an inode. Verify once more after
		// unlinking the source; if a concurrent writer changed it, put it back.
		after, afterErr := hashx.File(candidate)
		if afterErr != nil || after != want {
			if _, statErr := os.Stat(src); os.IsNotExist(statErr) {
				if restoreErr := os.Rename(candidate, src); restoreErr != nil {
					return "", fmt.Errorf("post-move verification failed (%v); restore failed (%w); file remains at %s", afterErr, restoreErr, candidate)
				}
			}
			return "", fmt.Errorf("file changed during quarantine; source restored when possible")
		}
		if err := confirmMoved(src, candidate); err != nil {
			return "", err
		}
		return candidate, nil
	}

	// Cross-volume or no-hardlink fallback: copy to an exclusive destination,
	// verify both copies, recheck the source, then remove it.
	for attempt := 0; attempt < 32; attempt++ {
		candidate := uniquePath(dst)
		sourceHash, err := hashx.File(src)
		if err != nil { return "", err }
		if expected != "" && sourceHash != expected {
			return "", fmt.Errorf("source changed since duplicate scan")
		}
		if err := copyFile(src, candidate); err != nil {
			if os.IsExist(err) { continue }
			return "", err
		}
		destinationHash, err := hashx.File(candidate)
		if err != nil || destinationHash != sourceHash {
			_ = os.Remove(candidate)
			if err != nil { return "", err }
			return "", fmt.Errorf("verification failed for %s; source retained", src)
		}
		sourceNow, err := hashx.File(src)
		if err != nil || sourceNow != sourceHash {
			_ = os.Remove(candidate)
			return "", fmt.Errorf("source changed during cross-volume copy; source retained")
		}
		if err := os.Remove(src); err != nil {
			_ = os.Remove(candidate)
			return "", err
		}
		after, err := hashx.File(candidate)
		if err != nil || after != sourceHash {
			if _, statErr := os.Stat(src); os.IsNotExist(statErr) {
				if restoreErr := os.Rename(candidate, src); restoreErr != nil {
					return "", fmt.Errorf("post-move verification failed (%v); restore failed (%w); file remains at %s", err, restoreErr, candidate)
				}
			}
			return "", fmt.Errorf("destination changed during quarantine; source restored when possible")
		}
		if err := confirmMoved(src, candidate); err != nil {
			return "", err
		}
		return candidate, nil
	}
	return "", fmt.Errorf("could not reserve a unique quarantine destination for %s", src)
}

// confirmMoved checks that a move really happened: the source is gone and the
// destination exists as a file. Without this, a destination that resolved back
// to the source looked like a successful move.
func confirmMoved(src, dst string) error {
	if _, err := os.Stat(src); err == nil {
		return fmt.Errorf("source is still present after the move")
	} else if !os.IsNotExist(err) {
		return err
	}
	info, err := os.Stat(dst)
	if err != nil {
		return fmt.Errorf("destination missing after the move: %w", err)
	}
	if info.IsDir() {
		return fmt.Errorf("destination is a directory")
	}
	return nil
}

func copyFile(src, dst string) error {
	info, err := os.Stat(src)
	if err != nil { return err }
	in, err := os.Open(src)
	if err != nil { return err }
	defer in.Close()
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
	return nil
}

func uniquePath(p string) string {
	if _, err := os.Lstat(p); os.IsNotExist(err) {
		return p
	} else if err != nil {
		return p
	}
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

// MarshalJSON keeps the Result shape stable for the API.
func (r Result) MarshalJSON() ([]byte, error) {
	type alias Result
	return json.Marshal(alias(r))
}
