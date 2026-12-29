package cmd

import (
	"os"
	"path/filepath"
	"testing"
)

// The three shapes seen from Claude Code 2.1.358: a machine id, none, an
// empty file.
func TestLinuxPIDDomain(t *testing.T) {
	dir := t.TempDir()
	ns, id, empty := filepath.Join(dir, "ns"), filepath.Join(dir, "id"), filepath.Join(dir, "empty")
	if err := os.Symlink("pid:[4026532339]", ns); err != nil {
		t.Fatal(err)
	}
	for f, s := range map[string]string{id: "0123456789abcdef0123456789abcdef\n", empty: ""} {
		if err := os.WriteFile(f, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct{ id, ns, want string }{
		{id, ns, "linux:0123456789abcdef0123456789abcdef:pid:[4026532339]"},
		{empty, ns, "linux::pid:[4026532339]"},
		{filepath.Join(dir, "none"), ns, "linux::pid:[4026532339]"},
		{id, filepath.Join(dir, "none"), ""},
	} {
		if got := linuxPIDDomain(c.id, c.ns); got != c.want {
			t.Errorf("%s %s: %q, want %q", c.id, c.ns, got, c.want)
		}
	}
}
