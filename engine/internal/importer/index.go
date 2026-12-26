package importer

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

// Index is a persistent set of content hashes known to exist on a destination
// drive. It lets the importer skip files that are already there instead of
// copying them again (zero duplicated data).
type Index struct {
	mu     sync.RWMutex
	path   string
	hashes map[string]string // hash -> file path
}

// LoadIndex loads (or creates) a hash index backed by the given JSON file.
func LoadIndex(path string) (*Index, error) {
	idx := &Index{path: path, hashes: map[string]string{}}
	b, err := os.ReadFile(path)
	if err == nil {
		if err := json.Unmarshal(b, &idx.hashes); err != nil {
			return nil, fmt.Errorf("decode index %s: %w", path, err)
		}
		if idx.hashes == nil {
			idx.hashes = map[string]string{}
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	return idx, nil
}

// Has reports whether content with this hash is known to exist.
func (i *Index) Has(h string) bool {
	i.mu.RLock()
	defer i.mu.RUnlock()
	_, ok := i.hashes[h]
	return ok
}

// HasVerified treats the persistent index as a cache, not proof. It confirms
// that the recorded destination still exists and still matches the indexed
// identity before the importer skips a source file.
func (i *Index) HasVerified(key, mode, root string) bool {
	i.mu.RLock()
	path, ok := i.hashes[key]
	i.mu.RUnlock()
	if !ok || path == "" || root == "" || !realPathWithin(root, path) {
		return false
	}
	info, err := os.Lstat(path)
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return false
	}
	if mode == "name" {
		return nameKey(path, info.Size()) == key
	}
	got, err := hashx.File(path)
	return err == nil && got == key
}

// Add records a hash -> path mapping.
func (i *Index) Add(h, path string) {
	i.mu.Lock()
	i.hashes[h] = path
	i.mu.Unlock()
}

// Len returns the number of indexed hashes.
func (i *Index) Len() int {
	i.mu.RLock()
	defer i.mu.RUnlock()
	return len(i.hashes)
}

// Empty reports whether the index holds no entries.
func (i *Index) Empty() bool { return i.Len() == 0 }

// LoadOrBuildIndex loads the content-hash index at path, seeding it from the
// files under roots on first use.
func LoadOrBuildIndex(path string, roots []string, progress func(done int, msg string)) (*Index, error) {
	return loadOrBuild(path, func(idx *Index) error { return idx.Build(roots, progress) })
}

// LoadOrBuildNameIndex is the filename+size variant — much faster to seed
// because it never opens the files.
func LoadOrBuildNameIndex(path string, roots []string, progress func(done int, msg string)) (*Index, error) {
	return loadOrBuild(path, func(idx *Index) error { return idx.BuildNameKeys(roots, progress) })
}

func loadOrBuild(path string, build func(*Index) error) (*Index, error) {
	if st, err := os.Stat(path); err == nil && st.Size() > 2 {
		idx, loadErr := LoadIndex(path)
		if loadErr == nil { return idx, nil }
		// An index is only a cache. Preserve a corrupt copy for diagnosis,
		// then rebuild rather than blocking a safe import indefinitely.
		backup := path + ".corrupt-" + time.Now().UTC().Format("20060102T150405.000000000")
		if renameErr := os.Rename(path, backup); renameErr != nil {
			return nil, fmt.Errorf("corrupt index (%v) could not be preserved for rebuild: %w", loadErr, renameErr)
		}
	} else if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	idx, err := LoadIndex(path)
	if err != nil { return nil, err }
	if err := build(idx); err != nil { return nil, err }
	return idx, nil
}

// BuildNameKeys seeds the index with filename+size keys by walking roots.
// Nothing is read, so this is orders of magnitude faster than hashing.
func (i *Index) BuildNameKeys(roots []string, progress func(done int, msg string)) error {
	n := 0
	for _, root := range roots {
		err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if d.Name() == ".ocd-incoming" || d.Name() == ".ocd-mobile-incoming" {
					return filepath.SkipDir
				}
				return nil
			}
			if d.Type()&os.ModeSymlink != 0 {
				return nil
			}
			info, err := d.Info()
			if err != nil {
				return err
			}
			i.Add(nameKey(p, info.Size()), p)
			n++
			if progress != nil && n%2000 == 0 {
				progress(n, p)
			}
			return nil
		})
		if err != nil {
			return fmt.Errorf("index filename+size under %s: %w", root, err)
		}
	}
	return nil
}

// Save writes the index to disk.
func (i *Index) Save() error {
	i.mu.RLock()
	b, err := json.Marshal(i.hashes)
	i.mu.RUnlock()
	if err != nil { return err }
	dir := filepath.Dir(i.path)
	if err := os.MkdirAll(dir, 0o755); err != nil { return err }
	f, err := os.CreateTemp(dir, ".ocd-index-*.tmp")
	if err != nil { return err }
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err := f.Write(b); err != nil { _ = f.Close(); return err }
	if err := f.Sync(); err != nil { _ = f.Close(); return err }
	if err := f.Close(); err != nil { return err }
	if err := os.Chmod(tmp, 0o600); err != nil { return err }
	return os.Rename(tmp, i.path)
}

// Build seeds the index by hashing every file under the given roots.
func (i *Index) Build(roots []string, progress func(done int, msg string)) error {
	n := 0
	for _, root := range roots {
		err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if d.Name() == ".ocd-incoming" || d.Name() == ".ocd-mobile-incoming" {
					return filepath.SkipDir
				}
				return nil
			}
			if d.Type()&os.ModeSymlink != 0 {
				return nil
			}
			h, err := hashx.File(p)
			if err != nil {
				return fmt.Errorf("hash %s: %w", p, err)
			}
			i.Add(h, p)
			n++
			if progress != nil && n%500 == 0 {
				progress(n, p)
			}
			return nil
		})
		if err != nil {
			return fmt.Errorf("build content index under %s: %w", root, err)
		}
	}
	return nil
}


func realPathWithin(root, child string) bool {
	rootReal, err := filepath.EvalSymlinks(root)
	if err != nil { return false }
	childReal, err := filepath.EvalSymlinks(child)
	if err != nil { return false }
	rel, err := filepath.Rel(rootReal, childReal)
	if err != nil || rel == ".." || filepath.IsAbs(rel) ||
		strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	return true
}
