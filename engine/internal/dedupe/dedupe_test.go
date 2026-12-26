package dedupe

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ocd/internal/hashx"
)

func write(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func fileHash(t *testing.T, path string) string {
	t.Helper()
	h, err := hashx.File(path)
	if err != nil { t.Fatal(err) }
	return h
}

// Quarantine preserves the original relative directory layout beneath a
// stable per-library folder so files can be restored without name collisions.
func TestQuarantinePreservesRelativePath(t *testing.T) {
	tmp := t.TempDir()
	root := filepath.Join(tmp, "src")
	quar := filepath.Join(tmp, "q")
	keep := filepath.Join(root, "a.jpg")
	dup := filepath.Join(root, "deep", "deeper", "a.jpg")
	write(t, keep, "duplicate")
	write(t, dup, "duplicate")

	groups := []Group{{Hash: fileHash(t, keep), Files: []File{
		{Path: keep, Root: root, Size: 6},
		{Path: dup, Root: root, Size: 9},
	}}}

	res, err := Quarantine(groups, QuarantineOptions{QuarantineDir: quar})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Errors) != 0 {
		t.Fatalf("unexpected errors: %v", res.Errors)
	}
	if len(res.Moved) != 1 {
		t.Fatalf("moved = %d, want 1", len(res.Moved))
	}
	rel, err := filepath.Rel(quar, res.Moved[0].To)
	if err != nil || !strings.HasSuffix(filepath.ToSlash(rel), "/deep/deeper/a.jpg") {
		t.Fatalf("quarantine path did not preserve relative directories: %q (%v)", rel, err)
	}
	if !exists(res.Moved[0].To) {
		t.Fatalf("file not in quarantine: %s", res.Moved[0].To)
	}
	if !exists(keep) {
		t.Fatalf("keeper was touched: %s", keep)
	}
	if exists(dup) {
		t.Fatalf("duplicate still at its original path: %s", dup)
	}
	if res.Freed != 9 {
		t.Fatalf("freed = %d, want 9", res.Freed)
	}
}

// A quarantine folder that sits above the scanned root used to rebuild the
// source path exactly ("F:\test" + "sub\a.jpg" = the original file), so the
// "move" renamed a file next to itself and still reported the bytes as freed.
func TestQuarantineAboveRootStillMoves(t *testing.T) {
	tmp := t.TempDir()
	root := filepath.Join(tmp, "test")
	keep := filepath.Join(root, "a.jpg")
	dup := filepath.Join(root, "sub", "a.jpg")
	write(t, keep, "duplicate")
	write(t, dup, "duplicate")

	groups := []Group{{Hash: fileHash(t, keep), Files: []File{
		{Path: keep, Root: root, Size: 6},
		{Path: dup, Root: root, Size: 9},
	}}}

	// The quarantine folder is the parent of the scanned root: the case that
	// silently did nothing before.
	res, err := Quarantine(groups, QuarantineOptions{QuarantineDir: tmp})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Errors) != 0 {
		t.Fatalf("unexpected errors: %v", res.Errors)
	}
	if len(res.Moved) != 1 {
		t.Fatalf("moved = %d, want 1", len(res.Moved))
	}
	if exists(dup) {
		t.Fatalf("duplicate still at its original path: %s", dup)
	}
	if !exists(res.Moved[0].To) {
		t.Fatalf("duplicate did not land in the quarantine folder: %s", res.Moved[0].To)
	}
}

// Two copies with the same name must not overwrite each other.
func TestQuarantineResolvesNameClashes(t *testing.T) {
	tmp := t.TempDir()
	root := filepath.Join(tmp, "src")
	quar := filepath.Join(tmp, "q")
	keep := filepath.Join(root, "a.jpg")
	one := filepath.Join(root, "one", "a.jpg")
	two := filepath.Join(root, "two", "a.jpg")
	for _, p := range []string{keep, one, two} {
		write(t, p, "same bytes")
	}

	groups := []Group{{Hash: fileHash(t, keep), Files: []File{
		{Path: keep, Root: root},
		{Path: one, Root: root},
		{Path: two, Root: root},
	}}}

	res, err := Quarantine(groups, QuarantineOptions{QuarantineDir: quar})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Moved) != 2 {
		t.Fatalf("moved = %d, want 2 (errors: %v)", len(res.Moved), res.Errors)
	}
	for _, want := range []string{"one/a.jpg", "two/a.jpg"} {
		found := false
		for _, moved := range res.Moved {
			rel, err := filepath.Rel(quar, moved.To)
			if err == nil && strings.HasSuffix(filepath.ToSlash(rel), "/"+want) && exists(moved.To) {
				found = true
			}
		}
		if !found { t.Fatalf("missing preserved path %s in quarantine (moved: %v)", want, res.Moved) }
	}
}

// If the quarantine folder is the very folder a copy already lives in, the
// move is meaningless and must be reported, not silently mangled.
func TestQuarantineIntoItsOwnFolderIsRefused(t *testing.T) {
	tmp := t.TempDir()
	root := filepath.Join(tmp, "src")
	keep := filepath.Join(root, "a.jpg")
	dup := filepath.Join(root, "a (1).jpg")
	write(t, keep, "duplicate")
	write(t, dup, "duplicate")

	groups := []Group{{Hash: fileHash(t, keep), Files: []File{
		{Path: keep, Root: root},
		{Path: dup, Root: root},
	}}}
	// Quarantine is the folder the duplicate already sits in.
	res, err := Quarantine(groups, QuarantineOptions{QuarantineDir: root})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Moved) != 0 {
		t.Fatalf("moved = %d, want 0", len(res.Moved))
	}
	if len(res.Errors) == 0 {
		t.Fatal("expected an error explaining the folder is already the quarantine folder")
	}
	if !exists(dup) {
		t.Fatalf("file disappeared: %s", dup)
	}
}

// A destination that resolves back onto the source must be reported as an
// error, never counted as a move.
func TestMoveFileRefusesSelf(t *testing.T) {
	tmp := t.TempDir()
	f := filepath.Join(tmp, "a.jpg")
	write(t, f, "x")

	if _, err := moveFile(f, f); err == nil {
		t.Fatal("moveFile onto itself should fail")
	}
	if !exists(f) {
		t.Fatal("file disappeared")
	}
}

// A dry run must not touch the disk and must name the same destinations the
// real move uses.
func TestQuarantineDryRunMatchesReal(t *testing.T) {
	tmp := t.TempDir()
	root := filepath.Join(tmp, "test")
	quar := filepath.Join(tmp, "q")
	keep := filepath.Join(root, "a.jpg")
	dup := filepath.Join(root, "sub", "a.jpg")
	write(t, keep, "duplicate")
	write(t, dup, "duplicate")

	groups := []Group{{Hash: fileHash(t, keep), Files: []File{
		{Path: keep, Root: root},
		{Path: dup, Root: root},
	}}}

	dry, err := Quarantine(groups, QuarantineOptions{QuarantineDir: quar, DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if !exists(dup) {
		t.Fatal("dry run moved the file")
	}
	if !exists(keep) {
		t.Fatal("dry run touched the keeper")
	}

	real, err := Quarantine(groups, QuarantineOptions{QuarantineDir: quar})
	if err != nil {
		t.Fatal(err)
	}
	if len(dry.Moved) != 1 || len(real.Moved) != 1 {
		t.Fatalf("dry moved = %d, real moved = %d", len(dry.Moved), len(real.Moved))
	}
	if dry.Moved[0].To != real.Moved[0].To {
		t.Fatalf("dry destination %q != real destination %q", dry.Moved[0].To, real.Moved[0].To)
	}
}


func TestQuarantineSkipsFilesChangedSinceScan(t *testing.T) {
	tmp := t.TempDir()
	root := filepath.Join(tmp, "src")
	quar := filepath.Join(tmp, "q")
	keep := filepath.Join(root, "keep.jpg")
	dup := filepath.Join(root, "dup.jpg")
	write(t, keep, "same original bytes")
	write(t, dup, "same original bytes")
	groups, err := FindDuplicates(Options{Dirs: []string{root}}, nil)
	if err != nil { t.Fatal(err) }
	if len(groups.Groups) != 1 { t.Fatalf("groups=%d, want 1", len(groups.Groups)) }

	// Simulate an external edit between scan and quarantine.
	write(t, dup, "changed bytes!!!")
	res, err := Quarantine(groups.Groups, QuarantineOptions{QuarantineDir: quar})
	if err != nil { t.Fatal(err) }
	if len(res.Moved) != 0 { t.Fatalf("moved=%d, want 0", len(res.Moved)) }
	if !exists(dup) { t.Fatal("changed source file was moved") }
	if len(res.Errors) == 0 { t.Fatal("expected a stale-scan warning") }
}


func TestScanExcludesConfiguredQuarantineFolder(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "Photos")
	quarantine := filepath.Join(root, "Quarantine")
	write(t, filepath.Join(source, "one.jpg"), "same media bytes")
	write(t, filepath.Join(source, "two.jpg"), "same media bytes")
	write(t, filepath.Join(quarantine, "old-copy.jpg"), "same media bytes")

	res, err := FindDuplicates(Options{Dirs: []string{root}, ExcludePaths: []string{quarantine}}, nil)
	if err != nil { t.Fatal(err) }
	if len(res.Groups) != 1 { t.Fatalf("groups=%d, want 1", len(res.Groups)) }
	if len(res.Groups[0].Files) != 2 { t.Fatalf("group contains %d files, quarantine folder was not excluded", len(res.Groups[0].Files)) }
}


func TestMoveFileNeverOverwritesExistingDestination(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "source.jpg")
	dst := filepath.Join(root, "quarantine", "source.jpg")
	write(t, src, "original source bytes")
	write(t, dst, "existing quarantine bytes")
	hash := fileHash(t, src)

	moved, err := moveFile(src, dst, hash)
	if err != nil { t.Fatal(err) }
	if moved == dst { t.Fatal("move reused an occupied destination") }
	existing, err := os.ReadFile(dst)
	if err != nil { t.Fatal(err) }
	if string(existing) != "existing quarantine bytes" { t.Fatal("existing quarantine file was overwritten") }
	relocated, err := os.ReadFile(moved)
	if err != nil { t.Fatal(err) }
	if string(relocated) != "original source bytes" { t.Fatal("source content changed during move") }
	if exists(src) { t.Fatal("source still exists after successful move") }
}


func TestScanDoesNotCountSameFileTwiceFromOverlappingRoots(t *testing.T) {
	root := t.TempDir()
	nested := filepath.Join(root, "nested")
	if err := os.MkdirAll(nested, 0755); err != nil { t.Fatal(err) }
	file := filepath.Join(nested, "same.jpg")
	if err := os.WriteFile(file, []byte("one physical file"), 0644); err != nil { t.Fatal(err) }

	files, err := Scan(Options{Dirs: []string{root, nested}})
	if err != nil { t.Fatal(err) }
	if len(files) != 1 {
		t.Fatalf("overlapping roots returned %d entries for one physical file: %+v", len(files), files)
	}
}
