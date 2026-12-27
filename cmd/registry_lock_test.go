package cmd

import (
	"bufio"
	"os"
	"strings"
	"testing"
	"time"
)

// A write that finds the registry lock held says so on stderr, once, before
// it waits, and then takes the lock.
func TestLockRegistrySaysItWaits(t *testing.T) {
	resetCommandTestState(t)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	held, err := lockRegistry()
	if err != nil {
		t.Fatal(err)
	}

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	oldErr := os.Stderr
	os.Stderr = w
	defer func() { os.Stderr = oldErr }()

	lines := make(chan string, 10)
	go func() {
		defer close(lines)
		for s := bufio.NewScanner(r); s.Scan(); {
			lines <- s.Text()
		}
	}()
	locked := make(chan error, 1)
	stdout := captureStdout(t, func() {
		go func() {
			unlock, err := lockRegistry()
			if err == nil {
				unlock()
			}
			locked <- err
		}()
		select {
		case line := <-lines:
			if !strings.Contains(line, "another cpb") {
				t.Errorf("said %q", line)
			}
		case <-time.After(3 * time.Second):
			t.Error("waits for the lock without a word")
		}
		select {
		case <-locked:
			t.Error("took a lock that is held")
		default:
		}
		held()
		if err := <-locked; err != nil {
			t.Error(err)
		}
	})
	w.Close()
	for line := range lines {
		t.Errorf("said more: %q", line)
	}
	if stdout != "" {
		t.Errorf("stdout: %q", stdout)
	}
}

func TestLockRegistryIsSilentWhenFree(t *testing.T) {
	resetCommandTestState(t)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	said := captureStderr(t, func() {
		unlock, err := lockRegistry()
		if err != nil {
			t.Fatal(err)
		}
		unlock()
	})
	if said != "" {
		t.Errorf("said %q", said)
	}
}
