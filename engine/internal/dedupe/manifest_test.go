package dedupe

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"ocd/internal/hashx"
)

func TestQuarantineManifestRestoresOriginalPath(t *testing.T) {
	tmp := t.TempDir()
	root := filepath.Join(tmp, "library")
	quarantine := filepath.Join(tmp, "quarantine")
	keeper := filepath.Join(root, "Camera", "keeper.jpg")
	duplicate := filepath.Join(root, "Trips", "2024", "duplicate.jpg")
	body := "same verified image bytes"
	write(t, keeper, body)
	write(t, duplicate, body)
	modTime := time.Date(2024, 5, 6, 7, 8, 9, 0, time.UTC)
	if err := os.Chtimes(duplicate, modTime, modTime); err != nil { t.Fatal(err) }
	if err := os.Chmod(duplicate, 0o640); err != nil { t.Fatal(err) }

	scan, err := FindDuplicates(Options{Dirs: []string{root}}, nil)
	if err != nil { t.Fatal(err) }
	if len(scan.Groups) != 1 { t.Fatalf("groups=%d, want 1", len(scan.Groups)) }
	moved, err := Quarantine(scan.Groups, QuarantineOptions{QuarantineDir: quarantine})
	if err != nil { t.Fatal(err) }
	if len(moved.Moved) != 1 { t.Fatalf("moved=%d errors=%v", len(moved.Moved), moved.Errors) }
	if exists(duplicate) { t.Fatal("duplicate still exists at original path") }
	if !exists(moved.Moved[0].To) { t.Fatal("quarantine destination missing") }
	if !exists(manifestPath(quarantine)) { t.Fatal("manifest missing") }

	preview, err := Restore(quarantine, true)
	if err != nil { t.Fatal(err) }
	if len(preview.Restored) != 1 || !exists(moved.Moved[0].To) { t.Fatal("restore preview changed files or missed entry") }

	restored, err := Restore(quarantine, false)
	if err != nil { t.Fatal(err) }
	if len(restored.Restored) != 1 { t.Fatalf("restored=%d errors=%v", len(restored.Restored), restored.Errors) }
	got, err := hashx.File(duplicate)
	if err != nil { t.Fatal(err) }
	want, _ := hashx.File(keeper)
	if got != want { t.Fatal("restored content hash differs") }
	info, err := os.Stat(duplicate)
	if err != nil { t.Fatal(err) }
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o640 { t.Fatalf("restored mode=%v, want 0640", info.Mode().Perm()) }
	if !info.ModTime().Equal(modTime) { t.Fatalf("restored mtime=%v, want %v", info.ModTime(), modTime) }
	if exists(moved.Moved[0].To) { t.Fatal("quarantine copy still exists after restore") }
}

func TestRestoreNeverOverwritesDifferentOriginal(t *testing.T) {
	tmp := t.TempDir()
	root := filepath.Join(tmp, "library")
	quarantine := filepath.Join(tmp, "quarantine")
	keeper := filepath.Join(root, "keeper.jpg")
	duplicate := filepath.Join(root, "duplicate.jpg")
	write(t, keeper, "identical bytes")
	write(t, duplicate, "identical bytes")
	scan, err := FindDuplicates(Options{Dirs: []string{root}}, nil)
	if err != nil { t.Fatal(err) }
	moved, err := Quarantine(scan.Groups, QuarantineOptions{QuarantineDir: quarantine})
	if err != nil { t.Fatal(err) }
	if len(moved.Moved) != 1 { t.Fatalf("moved=%d errors=%v", len(moved.Moved), moved.Errors) }
	restoreTarget := moved.Moved[0].From
	write(t, restoreTarget, "new unrelated content")

	res, err := Restore(quarantine, false)
	if err != nil { t.Fatal(err) }
	if len(res.Restored) != 0 || len(res.Errors) == 0 { t.Fatalf("expected a restore conflict, got %+v", res) }
	body, err := os.ReadFile(restoreTarget)
	if err != nil { t.Fatal(err) }
	if string(body) != "new unrelated content" { t.Fatal("restore overwrote the newer original") }
	if !exists(moved.Moved[0].To) { t.Fatal("quarantined copy was lost") }
}

func TestRestoreRecoversPendingJournalEntry(t *testing.T) {
	tmp := t.TempDir()
	quarantine := filepath.Join(tmp, "quarantine")
	original := filepath.Join(tmp, "library", "photo.jpg")
	staged := filepath.Join(quarantine, "library", "photo.jpg")
	write(t, staged, "recover me")
	hash := fileHash(t, staged)
	now := time.Now().UTC()
	index, err := addManifestEntry(manifestPath(quarantine), ManifestEntry{
		Root: filepath.Join(tmp, "library"), From: original, To: staged, SHA256: hash, Size: int64(len("recover me")),
		Status: "pending", CreatedAt: now, UpdatedAt: now,
	})
	if err != nil || index != 0 { t.Fatalf("add journal: index=%d err=%v", index, err) }

	res, err := Restore(quarantine, false)
	if err != nil { t.Fatal(err) }
	if len(res.Restored) != 1 { t.Fatalf("restored=%d errors=%v", len(res.Restored), res.Errors) }
	if !exists(original) || exists(staged) { t.Fatal("pending operation was not recovered") }
}


func TestRestoreRejectsManifestPathsOutsideRecordedRoots(t *testing.T) {
	tmp := t.TempDir()
	root := filepath.Join(tmp, "library")
	quarantine := filepath.Join(tmp, "quarantine")
	outside := filepath.Join(tmp, "outside", "unexpected.jpg")
	staged := filepath.Join(quarantine, "copy.jpg")
	write(t, staged, "must not escape")
	index, err := addManifestEntry(manifestPath(quarantine), ManifestEntry{
		Root: root, From: outside, To: staged, SHA256: fileHash(t, staged),
		Size: int64(len("must not escape")), Status: "quarantined",
	})
	if err != nil || index != 0 { t.Fatalf("add manifest: index=%d err=%v", index, err) }
	res, err := Restore(quarantine, false)
	if err != nil { t.Fatal(err) }
	if len(res.Restored) != 0 || len(res.Errors) == 0 { t.Fatalf("expected invalid path rejection, got %+v", res) }
	if exists(outside) { t.Fatal("restore wrote outside the recorded library root") }
	if !exists(staged) { t.Fatal("quarantine copy was lost") }
}


func TestRestoreRejectsSymlinkEscapeUnderLibraryRoot(t *testing.T) {
	tmp := t.TempDir()
	root := filepath.Join(tmp, "library")
	quarantine := filepath.Join(tmp, "quarantine")
	outside := filepath.Join(tmp, "outside")
	if err := os.MkdirAll(root, 0755); err != nil { t.Fatal(err) }
	if err := os.MkdirAll(outside, 0755); err != nil { t.Fatal(err) }
	if err := os.MkdirAll(quarantine, 0755); err != nil { t.Fatal(err) }
	if err := os.Symlink(outside, filepath.Join(root, "escape")); err != nil { t.Skipf("symlinks unavailable: %v", err) }
	staged := filepath.Join(quarantine, "photo.jpg")
	write(t, staged, "safe bytes")
	target := filepath.Join(root, "escape", "photo.jpg")
	_, err := addManifestEntry(manifestPath(quarantine), ManifestEntry{
		Root: root, From: target, To: staged, SHA256: fileHash(t, staged),
		Size: int64(len("safe bytes")), Status: "quarantined",
	})
	if err != nil { t.Fatal(err) }
	res, err := Restore(quarantine, false)
	if err != nil { t.Fatal(err) }
	if len(res.Restored) != 0 || len(res.Errors) == 0 { t.Fatalf("expected symlink escape rejection, got %+v", res) }
	if exists(filepath.Join(outside, "photo.jpg")) { t.Fatal("restore wrote through symlink outside the library") }
	if !exists(staged) { t.Fatal("quarantine copy was lost") }
}


func TestQuarantineRejectsSymlinkedDestinationDirectory(t *testing.T) {
	tmp := t.TempDir()
	root := filepath.Join(tmp, "library")
	quarantine := filepath.Join(tmp, "quarantine")
	outside := filepath.Join(tmp, "outside")
	keeper := filepath.Join(root, "keeper.jpg")
	duplicate := filepath.Join(root, "album", "duplicate.jpg")
	write(t, keeper, "identical bytes")
	write(t, duplicate, "identical bytes")
	if err := os.MkdirAll(quarantine, 0755); err != nil { t.Fatal(err) }
	if err := os.MkdirAll(outside, 0755); err != nil { t.Fatal(err) }
	dest := quarantineDest(quarantine, File{Root: root, Path: duplicate}, map[string]bool{})
	rootFolder := filepath.Dir(filepath.Dir(dest))
	if err := os.Symlink(outside, rootFolder); err != nil { t.Skipf("symlinks unavailable: %v", err) }

	scan, err := FindDuplicates(Options{Dirs: []string{root}}, nil)
	if err != nil { t.Fatal(err) }
	res, err := Quarantine(scan.Groups, QuarantineOptions{QuarantineDir: quarantine})
	if err != nil { t.Fatal(err) }
	if len(res.Moved) != 0 || len(res.Errors) == 0 { t.Fatalf("expected unsafe destination rejection, got %+v", res) }
	if !exists(duplicate) { t.Fatal("source file was moved through a symlink escape") }
	entries, err := os.ReadDir(outside)
	if err != nil { t.Fatal(err) }
	if len(entries) != 0 { t.Fatal("quarantine wrote outside the selected folder") }
}
