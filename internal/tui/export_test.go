package tui

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExportNeverOverwritesWithoutY(t *testing.T) {
	cwd := t.TempDir()
	hs := newHarnessIn(t, 120, 40, cwd, fixture())
	hs.on(kPlaybook, "router").keys("e")
	p := filepath.Join(cwd, "router.cpb")
	b, err := os.ReadFile(p)
	if err != nil || string(b) != fixtureCreate {
		t.Fatalf("export: %v %q", err, b)
	}
	if err := os.WriteFile(p, []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	hs.keys("e")
	hs.shows("Replace router.cpb? Type y to replace; any other key keeps it.")
	for _, k := range []string{"n", "Y", "enter", "esc"} {
		hs.keys(k)
		if b, _ := os.ReadFile(p); string(b) != "mine\n" {
			t.Fatalf("replaced on %s: %q", k, b)
		}
		hs.keys("esc", "e")
	}
	hs.keys("y")
	if b, _ := os.ReadFile(p); string(b) != fixtureCreate {
		t.Fatalf("y did not replace: %q", b)
	}
	if ents, _ := os.ReadDir(cwd); len(ents) != 1 {
		t.Fatalf("export wrote more than one file: %v", ents)
	}
}

// The replace question is whole on an 80-column screen even in a folder
// deeper than the screen is wide: the question first, the folder shortened
// after it.
func TestExportPromptVisibleInDeepFolder(t *testing.T) {
	for _, part := range []string{"a-very-deep-folder", "很长的文件夹名字"} {
		deep := filepath.Join(t.TempDir(), strings.Repeat(part+"/", 8))
		if err := os.MkdirAll(deep, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(deep, "router.cpb"), []byte("mine\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		hs := newHarnessIn(t, 80, 24, deep, fixture())
		hs.on(kPlaybook, "router").keys("e")
		hs.shows("Replace router.cpb? Type y to replace; any other key keeps it.")
		hs.fits("the question")
	}
}

// Replacing is atomic and replaces the name: a symlink named router.cpb
// becomes a regular file, and the file it pointed to is left as it was.
func TestExportReplacesASymlinkNotItsTarget(t *testing.T) {
	cwd := t.TempDir()
	target := filepath.Join(t.TempDir(), "elsewhere.cpb")
	if err := os.WriteFile(target, []byte("theirs\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(cwd, "router.cpb")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	hs := newHarnessIn(t, 120, 40, cwd, fixture())
	hs.on(kPlaybook, "router").keys("e", "y")
	fi, err := os.Lstat(link)
	if err != nil || !fi.Mode().IsRegular() || fi.Mode().Perm() != 0o644 {
		t.Fatalf("router.cpb: %v %v", fi.Mode(), err)
	}
	if b, _ := os.ReadFile(target); string(b) != "theirs\n" {
		t.Fatalf("written through the symlink: %q", b)
	}
	if ents, _ := os.ReadDir(cwd); len(ents) != 1 {
		t.Fatalf("a temporary file was left: %v", ents)
	}
}

// createFile never replaces: an existing name is fs.ErrExist, byte-identical.
func TestCreateFileIsExclusive(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x.cpb")
	if err := createFile(p, []byte("one")); err != nil {
		t.Fatal(err)
	}
	if err := createFile(p, []byte("two")); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("got %v", err)
	}
	if b, _ := os.ReadFile(p); string(b) != "one" {
		t.Fatalf("replaced: %q", b)
	}
	if ents, _ := os.ReadDir(filepath.Dir(p)); len(ents) != 1 {
		t.Fatalf("a temporary file was left: %v", ents)
	}
}
