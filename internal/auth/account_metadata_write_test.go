package auth

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"
)

// A session reading its .claude.json while another launch syncs the account
// metadata into it reads one whole file, never a cut one. The file keeps its
// owner permissions, and a link stays a link: its target is replaced.
func TestSyncAccountMetadataReplacesTheStateWhole(t *testing.T) {
	const before = `{"numStartups": 3}`
	for _, tc := range []struct {
		name       string
		linked     bool
		mode, want os.FileMode
	}{
		{"file", false, 0o600, 0o600},
		{"link", true, 0o600, 0o600},
		{"group-readable", false, 0o644, 0o600},
		{"read-only", false, 0o400, 0o400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			writeState(t, home, `{"oauthAccount": {"accountUuid": "a-1"}}`)
			dir := t.TempDir()
			path := filepath.Join(dir, StateFileName)
			file := path
			if tc.linked {
				file = filepath.Join(t.TempDir(), "shared.json")
				if err := os.Symlink(file, path); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(file, []byte(before), tc.mode); err != nil {
				t.Fatal(err)
			}
			reader, err := os.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer reader.Close()

			if err := SyncAccountMetadata(dir); err != nil {
				t.Fatal(err)
			}

			if got, _ := io.ReadAll(reader); string(got) != before {
				t.Errorf("an open reader got %q", got)
			}
			var state map[string]any
			if err := json.Unmarshal(readFile(t, file), &state); err != nil {
				t.Fatal(err)
			}
			if state["oauthAccount"] == nil || state["numStartups"] != float64(3) {
				t.Errorf("state: %v", state)
			}
			if fi, err := os.Stat(file); err != nil || fi.Mode().Perm() != tc.want {
				t.Errorf("mode %v, want %v (%v)", fi.Mode().Perm(), tc.want, err)
			}
			if fi, err := os.Lstat(path); err != nil || (fi.Mode()&os.ModeSymlink != 0) != tc.linked {
				t.Errorf("link: %v %v", fi.Mode(), err)
			}
			if left, _ := os.ReadDir(filepath.Dir(file)); len(left) != 1 {
				t.Errorf("left behind: %v", left)
			}
		})
	}
}
