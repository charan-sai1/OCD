package importer

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
	"sync"
)

type memorySource struct {
	files map[string][]byte
	removed []string
}

func (s *memorySource) Name() string { return "memory" }
func (s *memorySource) List() ([]RemoteFile, error) {
	out := make([]RemoteFile, 0, len(s.files))
	for name, body := range s.files {
		out = append(out, RemoteFile{RelPath:name, Size:int64(len(body)), ModTime:time.Date(2025,1,2,0,0,0,0,time.UTC)})
	}
	return out, nil
}
func (s *memorySource) Open(rel string) (io.ReadCloser, error) {
	body, ok := s.files[rel]
	if !ok { return nil, os.ErrNotExist }
	return io.NopCloser(bytes.NewReader(body)), nil
}
func (s *memorySource) Remove(rel string) error {
	if _, ok := s.files[rel]; !ok { return os.ErrNotExist }
	s.removed = append(s.removed, rel)
	delete(s.files, rel)
	return nil
}

func TestNameMatchNeverDeletesSource(t *testing.T) {
	dest := t.TempDir()
	existing := filepath.Join(dest, "2025", "01", "IMG_0001.jpg")
	if err := os.MkdirAll(filepath.Dir(existing), 0755); err != nil { t.Fatal(err) }
	if err := os.WriteFile(existing, []byte("AAAA"), 0644); err != nil { t.Fatal(err) }

	src := &memorySource{files:map[string][]byte{"IMG_0001.jpg":[]byte("BBBB")}}
	idx := &Index{hashes:map[string]string{nameKey("IMG_0001.jpg",4):existing}}
	res, err := Import(src, Options{DestRoot:dest, DeleteAfterVerify:true, DupCheck:"name", DupAction:"skip", Index:idx})
	if err != nil { t.Fatal(err) }
	if len(res.Skipped) != 1 { t.Fatalf("skipped=%d, want 1",len(res.Skipped)) }
	if len(res.Deleted) != 0 || len(src.removed) != 0 { t.Fatal("name+size match deleted source") }
	if string(src.files["IMG_0001.jpg"]) != "BBBB" { t.Fatal("source content changed") }
}

func TestStaleContentIndexDoesNotSkipImport(t *testing.T) {
	dest := t.TempDir()
	body := []byte("unique image bytes")
	sum := sha256.Sum256(body)
	key := hex.EncodeToString(sum[:])
	src := &memorySource{files:map[string][]byte{"IMG_0002.jpg":body}}
	idx := &Index{hashes:map[string]string{key:filepath.Join(dest,"missing.jpg")}}
	res, err := Import(src, Options{DestRoot:dest, DupCheck:"content", DupAction:"skip", Index:idx})
	if err != nil { t.Fatal(err) }
	if len(res.Imported) != 1 { t.Fatalf("imported=%d, want 1",len(res.Imported)) }
	if len(res.Skipped) != 0 { t.Fatal("stale index entry incorrectly skipped source") }
	if _, err := os.Stat(res.Imported[0].To); err != nil { t.Fatalf("destination missing: %v",err) }
}

func TestLoadIndexRejectsCorruptJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(),"index.json")
	if err := os.WriteFile(path, []byte("{not-json"), 0644); err != nil { t.Fatal(err) }
	if _, err := LoadIndex(path); err == nil { t.Fatal("expected corrupt index error") }
}


func TestBuildIndexesRejectMissingRoots(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "not-mounted")
	content := &Index{path: filepath.Join(t.TempDir(), "content.json"), hashes: map[string]string{}}
	if err := content.Build([]string{missing}, nil); err == nil {
		t.Fatal("content index build must report an unavailable root")
	}
	names := &Index{path: filepath.Join(t.TempDir(), "names.json"), hashes: map[string]string{}}
	if err := names.BuildNameKeys([]string{missing}, nil); err == nil {
		t.Fatal("name index build must report an unavailable root")
	}
}


func TestConcurrentImportsUseIsolatedStagingAndUniqueDestinations(t *testing.T) {
	dest := t.TempDir()
	when := time.Date(2025, 1, 2, 0, 0, 0, 0, time.UTC)
	sources := []*memorySource{
		{files: map[string][]byte{"IMG_0001.jpg": []byte("first concurrent import")}},
		{files: map[string][]byte{"IMG_0001.jpg": []byte("second concurrent import")}},
	}
	results := make([]Result, 2)
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i := range sources {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			results[i], errs[i] = Import(sources[i], Options{
				DestRoot: dest, Layout: "YYYY/MM", DupAction: "copy",
			})
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil { t.Fatalf("import %d: %v", i, err) }
		if len(results[i].Imported) != 1 { t.Fatalf("import %d result: %+v", i, results[i]) }
	}
	_ = when
	firstPath := results[0].Imported[0].To
	secondPath := results[1].Imported[0].To
	if firstPath == secondPath { t.Fatal("concurrent imports selected the same destination") }
	first, err := os.ReadFile(firstPath)
	if err != nil { t.Fatal(err) }
	second, err := os.ReadFile(secondPath)
	if err != nil { t.Fatal(err) }
	if string(first) == string(second) { t.Fatal("different source contents were overwritten") }
}

func TestPublishStagedDoesNotOverwriteExistingDestination(t *testing.T) {
	dir := t.TempDir()
	staged := filepath.Join(dir, "staged.tmp")
	dest := filepath.Join(dir, "photo.jpg")
	if err := os.WriteFile(staged, []byte("new content"), 0600); err != nil { t.Fatal(err) }
	if err := os.WriteFile(dest, []byte("existing content"), 0600); err != nil { t.Fatal(err) }
	published, err := publishStaged(staged, dest)
	if err != nil { t.Fatal(err) }
	if published == dest { t.Fatal("publish reused an occupied destination") }
	existing, err := os.ReadFile(dest)
	if err != nil { t.Fatal(err) }
	if string(existing) != "existing content" { t.Fatal("existing file was overwritten") }
	newContent, err := os.ReadFile(published)
	if err != nil { t.Fatal(err) }
	if string(newContent) != "new content" { t.Fatal("published file content is incorrect") }
}


func TestDestinationIndexesIgnoreSymlinksAndStagingFiles(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "external.jpg")
	if err := os.WriteFile(outside, []byte("external media"), 0644); err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(root, "real.jpg"), []byte("real media"), 0644); err != nil { t.Fatal(err) }
	stage := filepath.Join(root, ".ocd-mobile-incoming")
	if err := os.MkdirAll(stage, 0755); err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(stage, "partial.jpg"), []byte("partial upload"), 0644); err != nil { t.Fatal(err) }
	if err := os.Symlink(outside, filepath.Join(root, "linked.jpg")); err != nil { t.Skipf("symlinks unavailable: %v", err) }

	content := &Index{hashes: map[string]string{}}
	if err := content.Build([]string{root}, nil); err != nil { t.Fatal(err) }
	if len(content.hashes) != 1 { t.Fatalf("content index contains %d entries, want only real file", len(content.hashes)) }

	names := &Index{hashes: map[string]string{}}
	if err := names.BuildNameKeys([]string{root}, nil); err != nil { t.Fatal(err) }
	if len(names.hashes) != 1 { t.Fatalf("name index contains %d entries, want only real file", len(names.hashes)) }
}


func TestContentIndexDoesNotTrustSymlinkDestination(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "outside.jpg")
	if err := os.WriteFile(target, []byte("same bytes"), 0644); err != nil { t.Fatal(err) }
	link := filepath.Join(dir, "indexed.jpg")
	if err := os.Symlink(target, link); err != nil { t.Skipf("symlinks unavailable: %v", err) }
	sum := sha256.Sum256([]byte("same bytes"))
	key := hex.EncodeToString(sum[:])
	idx := &Index{hashes: map[string]string{key: link}}
	if idx.HasVerified(key, "content", dir) { t.Fatal("symlink was accepted as a verified destination copy") }
}


func TestLocalImportRejectsOverlappingSourceAndDestination(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "phone")
	destinationInside := filepath.Join(source, "backup")
	if err := os.MkdirAll(source, 0755); err != nil { t.Fatal(err) }
	for _, dest := range []string{source, destinationInside, root} {
		_, err := Import(&LocalSource{Root: source}, Options{DestRoot: dest})
		if err == nil { t.Fatalf("expected overlapping source/destination rejection for %q", dest) }
	}
	alias := filepath.Join(root, "phone-alias")
	if err := os.Symlink(source, alias); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if _, err := Import(&LocalSource{Root: source}, Options{DestRoot: alias}); err == nil {
		t.Fatal("a destination symlink to the source folder must be rejected")
	}
}


func TestContentIndexCannotSkipFromOutsideSelectedDestination(t *testing.T) {
	base := t.TempDir()
	dest := filepath.Join(base, "selected")
	other := filepath.Join(base, "other", "photo.jpg")
	body := []byte("identical bytes in a different folder")
	if err := os.MkdirAll(filepath.Dir(other), 0755); err != nil { t.Fatal(err) }
	if err := os.WriteFile(other, body, 0644); err != nil { t.Fatal(err) }
	sum := sha256.Sum256(body)
	key := hex.EncodeToString(sum[:])
	src := &memorySource{files: map[string][]byte{"photo.jpg": body}}
	idx := &Index{hashes: map[string]string{key: other}}
	res, err := Import(src, Options{DestRoot: dest, DupCheck: "content", DupAction: "skip", Index: idx})
	if err != nil { t.Fatal(err) }
	if len(res.Imported) != 1 || len(res.Skipped) != 0 {
		t.Fatalf("an index entry outside the selected destination must not skip the import: %+v", res)
	}
}


func TestLoadOrBuildPreservesAndRebuildsCorruptIndex(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "destination")
	if err := os.MkdirAll(root, 0755); err != nil { t.Fatal(err) }
	body := []byte("known destination file")
	if err := os.WriteFile(filepath.Join(root, "known.jpg"), body, 0644); err != nil { t.Fatal(err) }
	indexPath := filepath.Join(base, "content-index.json")
	if err := os.WriteFile(indexPath, []byte("{corrupt json"), 0644); err != nil { t.Fatal(err) }

	idx, err := LoadOrBuildIndex(indexPath, []string{root}, nil)
	if err != nil { t.Fatal(err) }
	sum := sha256.Sum256(body)
	key := hex.EncodeToString(sum[:])
	if !idx.HasVerified(key, "content", root) { t.Fatal("rebuilt index does not contain the destination file") }
	backups, err := filepath.Glob(indexPath + ".corrupt-*")
	if err != nil { t.Fatal(err) }
	if len(backups) != 1 { t.Fatalf("preserved corrupt index copies=%d, want 1", len(backups)) }
}


func TestIndexSaveReplacesExistingIndexAtomically(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "index.json")
	idx := &Index{path: path, hashes: map[string]string{"first": filepath.Join(dir, "first.jpg")}}
	if err := idx.Save(); err != nil { t.Fatal(err) }
	idx.Add("second", filepath.Join(dir, "second.jpg"))
	if err := idx.Save(); err != nil { t.Fatalf("second atomic save failed: %v", err) }
	loaded, err := LoadIndex(path)
	if err != nil { t.Fatal(err) }
	if !loaded.Has("first") || !loaded.Has("second") { t.Fatalf("index entries missing after replacement: %+v", loaded.hashes) }
}
