package cmd

import (
	"errors"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/ramazanpolat/claude-playbooks/internal/config"
	"github.com/ramazanpolat/claude-playbooks/internal/manifest"
)

// The dry run's plan is the copy: a tree with every kind of entry the walk
// treats apart, copied as the overlay copies it, is what the plan says.
func TestPlanOverlayIsWhatTheOverlayCopies(t *testing.T) {
	src := t.TempDir()
	outside := t.TempDir()
	writeRel(t, outside, "x.md", "outside\n")
	writeRel(t, src, "a.md", "a\n")
	writeRel(t, src, "bin/run.sh", "#!/bin/sh\n")
	writeRel(t, src, "lib/deep/c.md", "c\n")
	writeRel(t, src, "private/key.md", "k\n")
	for path, mode := range map[string]os.FileMode{
		"bin/run.sh": 0o755, "private": 0o700, "private/key.md": 0o600, "lib/deep": 0o750,
	} {
		if err := os.Chmod(filepath.Join(src, path), mode); err != nil {
			t.Fatal(err)
		}
	}
	for link, target := range map[string]string{
		"to-file.md":   "a.md",                            // a file inside: becomes the file
		"to-dir":       "lib",                             // a folder inside: becomes the folder
		"to-dir-again": "lib",                             // the same folder again: stays a link
		"to-root":      ".",                               // the tree itself: stays a link
		"to-private":   "private/key.md",                  // a file inside, with its own mode
		"out.md":       filepath.Join(outside, "x.md"),    // out of the tree: stays a link
		"dangling":     "nothing-here",                    // names nothing: stays a link
		"lib/up.md":    filepath.Join("..", "to-file.md"), // a link to a link inside
	} {
		if err := os.Symlink(target, filepath.Join(src, link)); err != nil {
			t.Fatal(err)
		}
	}
	dst := t.TempDir()
	if err := overlayDir(src, dst); err != nil {
		t.Fatal(err)
	}
	// A link to a file inside is that file, with the file's mode.
	if fi, err := os.Lstat(filepath.Join(dst, "to-private")); err != nil || !fi.Mode().IsRegular() || fi.Mode().Perm() != 0o600 {
		t.Fatalf("to-private in the copy: %v %v", fi, err)
	}
	plan, err := planOverlay(src)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := newUpdateCompare(dst, nil, nil, false).updateChanges(plan); err != nil || len(got) != 0 {
		t.Fatalf("the copy differs from its plan: %q %v", got, err)
	}
	// And the plan tells a copy that is not the same.
	for _, tc := range []struct {
		change func(string) error
		want   string
	}{
		{func(d string) error { return os.WriteFile(filepath.Join(d, "to-file.md"), []byte("b\n"), 0o644) }, "to-file.md (changed)"},
		{func(d string) error { return os.Chmod(filepath.Join(d, "to-private"), 0o644) }, "to-private (changed)"},
		{func(d string) error { return os.Chmod(filepath.Join(d, "to-dir", "deep"), 0o755) }, "to-dir/ (changed)"},
		{func(d string) error { return os.Remove(filepath.Join(d, "to-dir-again")) }, "to-dir-again (new)"},
		{func(d string) error { return os.WriteFile(filepath.Join(d, "lib", "extra.md"), nil, 0o644) }, "lib/ (changed)"},
		{func(d string) error { // a file where the source has a folder, with the folder's mode
			if err := os.RemoveAll(filepath.Join(d, "lib")); err != nil {
				return err
			}
			return os.WriteFile(filepath.Join(d, "lib"), nil, 0o755)
		}, "lib/ (changed)"},
	} {
		d := t.TempDir()
		if err := overlayDir(src, d); err != nil {
			t.Fatal(err)
		}
		if err := tc.change(d); err != nil {
			t.Fatal(err)
		}
		got, err := newUpdateCompare(d, nil, nil, false).updateChanges(plan)
		if err != nil || strings.Join(got, ", ") != tc.want {
			t.Errorf("want %q: %q %v", tc.want, got, err)
		}
	}
}

// The dry run holds the registry lock until the comparison ends, so an
// update of the same playbook cannot write the install meanwhile.
func TestUpdateDryRunHoldsTheLockThroughTheCompare(t *testing.T) {
	migrateFixture(t, false)
	checked := false
	updateCompared = func() {
		checked = true
		f, err := os.OpenFile(registryLockPath(), os.O_RDWR, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); !errors.Is(err, syscall.EWOULDBLOCK) {
			t.Errorf("the registry lock is not held when the compare ends: %v", err)
			syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		}
	}
	t.Cleanup(func() { updateCompared = func() {} })
	dryRunUpdate(t)
	if !checked {
		t.Fatal("the dry run did not compare")
	}
}

// When the files cannot be compared, the dry run says "not known" and
// exits 3, so a script can tell it from an answer.
func TestUpdateDryRunNotKnownExitsThree(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads a folder without read permission")
	}
	migrateFixture(t, false)
	updateStaged = func() {
		stagingDirs.Lock()
		defer stagingDirs.Unlock()
		for dir := range stagingDirs.m {
			if err := os.Mkdir(filepath.Join(dir, "unreadable"), 0); err != nil {
				t.Fatal(err)
			}
		}
	}
	t.Cleanup(func() { updateStaged = func() {} })
	var out strings.Builder
	err := runPlaybookUpdate(&out, "pb", updateOpts{dryRun: true})
	if code, ok := exitCode(err); !ok || code != exitNotKnown || exitNotKnown != 3 {
		t.Fatalf("exit: %v", err)
	}
	if !strings.Contains(out.String(), "replaces:  not known (") || !strings.Contains(out.String(), "Nothing was changed (--dry-run).") {
		t.Fatalf("output:\n%s", out.String())
	}
	updateStaged = func() {}
	if got := dryRunUpdate(t); !strings.Contains(got, "replaces:  ") || strings.Contains(got, "not known") {
		t.Fatalf("a dry run that can compare:\n%s", got)
	}
}

// Ctrl-C and SIGTERM remove the staging folders and exit 128 plus the
// signal's number.
func TestRemoveStagingOnSignal(t *testing.T) {
	codes := make(chan int, 1)
	signalExit = func(code int) { codes <- code }
	t.Cleanup(func() { signalExit = os.Exit })
	for _, tc := range []struct {
		sig  syscall.Signal
		want int
	}{{syscall.SIGINT, 130}, {syscall.SIGTERM, 143}} {
		dir := filepath.Join(t.TempDir(), "cpb-clone-x")
		writeRel(t, dir, "a.md", "a\n")
		holdStaging(dir)
		stop := removeStagingOnSignal()
		if err := syscall.Kill(os.Getpid(), tc.sig); err != nil {
			t.Fatal(err)
		}
		select {
		case code := <-codes:
			if code != tc.want {
				t.Errorf("%v: exit %d, want %d", tc.sig, code, tc.want)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("%v: no exit", tc.sig)
		}
		stop()
		if _, err := os.Lstat(dir); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%v: the staging folder is still there: %v", tc.sig, err)
		}
	}
}

// An update interrupted while its source is staged removes the staged
// source and leaves the install as it was; one that ran to its end has let
// go of the signals, its migrate step included.
func TestUpdateInterruptedWhileStaging(t *testing.T) {
	installed, _ := migrateFixture(t, false)
	codes := make(chan int, 1)
	signalExit = func(code int) { codes <- code }
	t.Cleanup(func() { signalExit = os.Exit })
	var staged []string
	updateStaged = func() {
		stagingDirs.Lock()
		for dir := range stagingDirs.m {
			staged = append(staged, dir)
		}
		stagingDirs.Unlock()
		if err := syscall.Kill(os.Getpid(), syscall.SIGINT); err != nil {
			t.Fatal(err)
		}
		select {
		case <-codes:
		case <-time.After(3 * time.Second):
			t.Fatal("no exit on SIGINT while staging")
		}
	}
	t.Cleanup(func() { updateStaged = func() {} })
	if err := runPlaybookUpdate(io.Discard, "pb", updateOpts{yes: true}); err == nil {
		t.Fatal("the update went on after its staged source was removed")
	}
	if len(staged) != 1 {
		t.Fatalf("staging folders: %q", staged)
	}
	if _, err := os.Lstat(staged[0]); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the staged source is still there: %v", err)
	}
	if v := installedVersion(t, installed); v != "1.0.0" {
		t.Fatalf("the install changed: %s", v)
	}

	// Once the update writes the install it has let go of the signals: a
	// SIGINT its migrate step sends, and one after it ended, are not its
	// own.
	updateStaged = func() {}
	keep := make(chan os.Signal, 2)
	signal.Notify(keep, syscall.SIGINT)
	defer signal.Stop(keep)
	source := filepath.Join(filepath.Dir(config.PlaybooksDir), "source")
	writeRel(t, source, "migrations/apply.sh", "#!/bin/sh\nkill -INT $PPID\n")
	if err := os.Chmod(filepath.Join(source, "migrations", "apply.sh"), 0o755); err != nil {
		t.Fatal(err)
	}
	m, err := manifest.Read(source)
	if err != nil {
		t.Fatal(err)
	}
	m.Update = &manifest.Update{Migrate: "migrations/apply.sh"}
	if err := manifest.Write(source, m); err != nil {
		t.Fatal(err)
	}
	updateNow(t)
	for _, when := range []string{"from the migrate step", "after the update"} {
		if when == "after the update" {
			if err := syscall.Kill(os.Getpid(), syscall.SIGINT); err != nil {
				t.Fatal(err)
			}
		}
		select {
		case <-keep:
		case <-time.After(3 * time.Second):
			t.Fatalf("SIGINT %s did not arrive", when)
		}
		select {
		case code := <-codes:
			t.Fatalf("the update handled a SIGINT %s: exit %d", when, code)
		case <-time.After(200 * time.Millisecond):
		}
	}
	stagingDirs.Lock()
	left := len(stagingDirs.m)
	stagingDirs.Unlock()
	if left != 0 {
		t.Fatalf("staging folders still held: %d", left)
	}
}
