package cmd

import (
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/ramazanpolat/claude-playbooks/internal/manifest"
)

// A session reading the manifest while a failed command puts it back reads
// one whole file, never a cut one; the mode stays, and a link stays a link.
func TestManifestRestoreReplacesTheFileWhole(t *testing.T) {
	for _, linked := range []bool{false, true} {
		dir := t.TempDir()
		path := filepath.Join(dir, manifest.FileName)
		file := path
		if linked {
			file = filepath.Join(t.TempDir(), "shared")
			if err := os.Symlink(file, path); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(file, []byte("name = \"before\"\n"), 0o640); err != nil {
			t.Fatal(err)
		}
		restore, err := captureManifestRestore(dir)
		if err != nil {
			t.Fatal(err)
		}
		const changed = "name = \"changed\"\nlauncher = \"other\"\n"
		if err := os.WriteFile(file, []byte(changed), 0o640); err != nil {
			t.Fatal(err)
		}
		reader, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer reader.Close()

		restore()

		if got, _ := io.ReadAll(reader); string(got) != changed {
			t.Errorf("linked %v: an open reader got %q", linked, got)
		}
		if got, _ := os.ReadFile(file); string(got) != "name = \"before\"\n" {
			t.Errorf("linked %v: restored %q", linked, got)
		}
		if fi, err := os.Stat(file); err != nil || fi.Mode().Perm() != 0o640 {
			t.Errorf("linked %v: mode %v %v", linked, fi.Mode(), err)
		}
		if fi, err := os.Lstat(path); err != nil || (fi.Mode()&os.ModeSymlink != 0) != linked {
			t.Errorf("linked %v: %v %v", linked, fi.Mode(), err)
		}
		if left, _ := os.ReadDir(filepath.Dir(file)); len(left) != 1 {
			t.Errorf("linked %v: left behind %v", linked, left)
		}
	}
}
