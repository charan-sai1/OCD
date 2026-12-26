package dedupe

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"ocd/internal/hashx"
)

const manifestFileName = ".ocd-quarantine.json"

type ManifestEntry struct {
	Root      string    `json:"root"`
	From      string    `json:"from"`
	To        string    `json:"to"`
	SHA256    string    `json:"sha256"`
	Size      int64     `json:"size"`
	Mode      uint32    `json:"mode"`
	ModTime   time.Time `json:"modTime"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type quarantineManifest struct {
	Version   int             `json:"version"`
	UpdatedAt time.Time       `json:"updatedAt"`
	Entries   []ManifestEntry `json:"entries"`
}

type RestoreResult struct {
	Restored []MovedFile `json:"restored"`
	Skipped  []MovedFile `json:"skipped"`
	Errors   []string    `json:"errors"`
}

var manifestMu sync.Mutex

func manifestPath(dir string) string {
	return filepath.Join(dir, manifestFileName)
}

func readManifest(path string) (quarantineManifest, error) {
	m := quarantineManifest{Version: 1, Entries: []ManifestEntry{}}
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return m, nil
	}
	if err != nil {
		return m, err
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return m, fmt.Errorf("read quarantine manifest: %w", err)
	}
	if m.Version != 1 {
		return m, fmt.Errorf("unsupported quarantine manifest version %d", m.Version)
	}
	if m.Entries == nil {
		m.Entries = []ManifestEntry{}
	}
	return m, nil
}

func writeManifest(path string, m quarantineManifest) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	m.UpdatedAt = time.Now().UTC()
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".ocd-manifest-*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err := f.Write(b); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func addManifestEntry(path string, entry ManifestEntry) (int, error) {
	manifestMu.Lock()
	defer manifestMu.Unlock()
	m, err := readManifest(path)
	if err != nil {
		return -1, err
	}
	m.Entries = append(m.Entries, entry)
	if err := writeManifest(path, m); err != nil {
		return -1, err
	}
	return len(m.Entries) - 1, nil
}

func updateManifestEntry(path string, index int, status string) error {
	manifestMu.Lock()
	defer manifestMu.Unlock()
	m, err := readManifest(path)
	if err != nil {
		return err
	}
	if index < 0 || index >= len(m.Entries) {
		return fmt.Errorf("quarantine manifest entry %d is missing", index)
	}
	m.Entries[index].Status = status
	m.Entries[index].UpdatedAt = time.Now().UTC()
	return writeManifest(path, m)
}

// Restore returns quarantined files to their original locations. It never
// overwrites an existing file: an identical existing original is treated as a
// completed, recoverable restore; a different file is left untouched.
func Restore(quarantineDir string, dryRun bool) (RestoreResult, error) {
	var out RestoreResult
	path := manifestPath(quarantineDir)
	manifestMu.Lock()
	m, err := readManifest(path)
	manifestMu.Unlock()
	if err != nil {
		return out, err
	}
	for i, entry := range m.Entries {
		if entry.Status == "restored" || entry.Status == "failed" {
			continue
		}
		if entry.Root == "" || entry.From == "" || entry.To == "" || entry.SHA256 == "" {
			out.Errors = append(out.Errors, fmt.Sprintf("manifest entry %d is incomplete", i))
			continue
		}
		if !pathWithin(entry.Root, entry.From) {
			out.Errors = append(out.Errors, fmt.Sprintf("manifest entry %d: original path is outside its recorded library root", i))
			continue
		}
		if !pathWithin(quarantineDir, entry.To) {
			out.Errors = append(out.Errors, fmt.Sprintf("manifest entry %d: quarantined path is outside the selected quarantine folder", i))
			continue
		}
		if err := validateContainedPath(quarantineDir, entry.To, false); err != nil {
			out.Errors = append(out.Errors, fmt.Sprintf("manifest entry %d: unsafe quarantine path: %v", i, err))
			continue
		}
		if err := validateContainedPath(entry.Root, entry.From, true); err != nil {
			out.Errors = append(out.Errors, fmt.Sprintf("manifest entry %d: unsafe restore path: %v", i, err))
			continue
		}
		sourceHash, sourceErr := hashx.File(entry.To)
		sourceExists := sourceErr == nil
		if sourceExists && sourceHash != entry.SHA256 {
			out.Errors = append(out.Errors, fmt.Sprintf("%s: quarantined file no longer matches its recorded hash", entry.To))
			continue
		}
		if sourceErr != nil && !os.IsNotExist(sourceErr) {
			out.Errors = append(out.Errors, fmt.Sprintf("%s: %v", entry.To, sourceErr))
			continue
		}

		if _, statErr := os.Stat(entry.From); statErr == nil {
			originalHash, hashErr := hashx.File(entry.From)
			if hashErr != nil || originalHash != entry.SHA256 {
				out.Errors = append(out.Errors, fmt.Sprintf("%s: restore target already exists with different content; left untouched", entry.From))
				continue
			}
			if !dryRun && sourceExists {
				if err := os.Remove(entry.To); err != nil {
					out.Errors = append(out.Errors, fmt.Sprintf("%s: identical original exists but quarantine copy could not be removed: %v", entry.To, err))
					continue
				}
			}
			if !dryRun {
				if err := updateManifestEntry(path, i, "restored"); err != nil {
					out.Errors = append(out.Errors, fmt.Sprintf("%s: restored, but manifest update failed: %v", entry.From, err))
				}
			}
			out.Restored = append(out.Restored, MovedFile{From: entry.To, To: entry.From, Size: entry.Size, Group: entry.SHA256})
			continue
		} else if !os.IsNotExist(statErr) {
			out.Errors = append(out.Errors, fmt.Sprintf("%s: %v", entry.From, statErr))
			continue
		}
		if !sourceExists {
			out.Errors = append(out.Errors, fmt.Sprintf("%s: quarantined copy is missing; original was not restored", entry.To))
			continue
		}
		if dryRun {
			out.Restored = append(out.Restored, MovedFile{From: entry.To, To: entry.From, Size: entry.Size, Group: entry.SHA256})
			continue
		}
		if err := os.MkdirAll(filepath.Dir(entry.From), 0o755); err != nil {
			out.Errors = append(out.Errors, fmt.Sprintf("%s: %v", entry.From, err))
			continue
		}
		if err := validateContainedPath(entry.Root, entry.From, true); err != nil {
			out.Errors = append(out.Errors, fmt.Sprintf("%s: unsafe restore path after creating folders: %v", entry.From, err))
			continue
		}
		if err := copyFile(entry.To, entry.From); err != nil {
			out.Errors = append(out.Errors, fmt.Sprintf("%s: restore copy failed: %v", entry.From, err))
			continue
		}
		restoredHash, hashErr := hashx.File(entry.From)
		if hashErr != nil || restoredHash != entry.SHA256 {
			_ = os.Remove(entry.From)
			out.Errors = append(out.Errors, fmt.Sprintf("%s: restored copy failed hash verification; quarantine copy retained", entry.From))
			continue
		}
		if entry.Mode != 0 {
			_ = os.Chmod(entry.From, os.FileMode(entry.Mode))
		}
		if !entry.ModTime.IsZero() {
			_ = os.Chtimes(entry.From, entry.ModTime, entry.ModTime)
		}
		latestSourceHash, latestErr := hashx.File(entry.To)
		if latestErr != nil || latestSourceHash != entry.SHA256 {
			_ = os.Remove(entry.From)
			out.Errors = append(out.Errors, fmt.Sprintf("%s: quarantine copy changed during restore; original retained in quarantine", entry.To))
			continue
		}
		if err := os.Remove(entry.To); err != nil {
			out.Errors = append(out.Errors, fmt.Sprintf("%s: restored, but quarantine copy remains: %v", entry.From, err))
			continue
		}
		if err := updateManifestEntry(path, i, "restored"); err != nil {
			out.Errors = append(out.Errors, fmt.Sprintf("%s: restored, but manifest update failed: %v", entry.From, err))
		}
		out.Restored = append(out.Restored, MovedFile{From: entry.To, To: entry.From, Size: entry.Size, Group: entry.SHA256})
	}
	return out, nil
}


// ListQuarantine returns the durable journal entries for a quarantine folder.
func ListQuarantine(quarantineDir string) ([]ManifestEntry, error) {
	manifestMu.Lock()
	defer manifestMu.Unlock()
	m, err := readManifest(manifestPath(quarantineDir))
	if err != nil { return nil, err }
	out := make([]ManifestEntry, len(m.Entries))
	copy(out, m.Entries)
	return out, nil
}


// validateContainedPath rejects symlink traversal beneath a trusted root. Missing
// destination components are allowed only when allowMissing is true (restore).
func validateContainedPath(root, target string, allowMissing bool) error {
	rootAbs, err := filepath.Abs(root)
	if err != nil { return err }
	targetAbs, err := filepath.Abs(target)
	if err != nil { return err }
	rel, err := filepath.Rel(rootAbs, targetAbs)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return fmt.Errorf("path escapes its root")
	}

	ancestor := rootAbs
	for {
		_, statErr := os.Lstat(ancestor)
		if statErr == nil { break }
		if !os.IsNotExist(statErr) { return statErr }
		parent := filepath.Dir(ancestor)
		if parent == ancestor { return fmt.Errorf("no existing parent for root") }
		ancestor = parent
	}
	ancestorReal, err := filepath.EvalSymlinks(ancestor)
	if err != nil { return err }
	rootRel, err := filepath.Rel(ancestor, rootAbs)
	if err != nil { return err }
	combined := filepath.Join(rootRel, rel)
	current := ancestor
	if combined != "." {
		for index, part := range strings.Split(combined, string(filepath.Separator)) {
			if part == "" || part == "." { continue }
			current = filepath.Join(current, part)
			info, statErr := os.Lstat(current)
			if os.IsNotExist(statErr) {
				if allowMissing { return nil }
				return statErr
			}
			if statErr != nil { return statErr }
			if info.Mode()&os.ModeSymlink != 0 {
				return fmt.Errorf("symbolic link component is not allowed: %s", current)
			}
			parts := strings.Split(combined, string(filepath.Separator))
			if index < len(parts)-1 && !info.IsDir() {
				return fmt.Errorf("non-directory path component: %s", current)
			}
			resolved, resolveErr := filepath.EvalSymlinks(current)
			if resolveErr != nil { return resolveErr }
			if !pathWithin(ancestorReal, resolved) {
				return fmt.Errorf("resolved path escapes its trusted root")
			}
		}
	}
	if info, statErr := os.Stat(rootAbs); statErr == nil && !info.IsDir() {
		return fmt.Errorf("recorded root is not a directory")
	} else if statErr != nil && !os.IsNotExist(statErr) {
		return statErr
	}
	return nil
}
