package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ramazanpolat/claude-playbooks/internal/config"
)

// Both global flags are taken out of a launch's arguments wherever they
// stand before "--", in either form, and set what they name.
func TestLaunchTakesBothGlobalFlags(t *testing.T) {
	for _, args := range [][]string{
		{"--launcher-dir", "/l", "--playbooks-dir", "/p", "name", "-p", "hi"},
		{"--playbooks-dir=/p", "--launcher-dir=/l", "name", "-p", "hi"},
		{"name", "--launcher-dir", "/l", "-p", "hi", "--playbooks-dir", "/p"},
	} {
		resetCommandTestState(t)
		rest, err := takeGlobalFlags(args)
		if err != nil {
			t.Fatalf("%q: %v", args, err)
		}
		if got := strings.Join(rest, " "); got != "name -p hi" {
			t.Errorf("%q: left %q", args, got)
		}
		if config.PlaybooksDir != "/p" || config.LauncherDir != "/l" {
			t.Errorf("%q: playbooks %q, launchers %q", args, config.PlaybooksDir, config.LauncherDir)
		}
	}

	resetCommandTestState(t)
	rest, err := takeGlobalFlags([]string{"name", "--", "--launcher-dir", "/l"})
	if err != nil || strings.Join(rest, " ") != "name -- --launcher-dir /l" {
		t.Errorf("after --: %q %v", rest, err)
	}
	if _, err := takeGlobalFlags([]string{"name", "--launcher-dir"}); err == nil || !strings.Contains(err.Error(), "flag needs an argument: --launcher-dir") {
		t.Errorf("no value: %v", err)
	}
}

func TestRunFindsTheNameAfterLauncherDir(t *testing.T) {
	resetCommandTestState(t)
	err := runRunOnce(nil, []string{"--launcher-dir", t.TempDir(), "--playbooks-dir", t.TempDir(), "nope"})
	if err == nil || !strings.Contains(err.Error(), `unknown playbook "nope"`) {
		t.Fatalf("want nope as the name: %v", err)
	}
}

// A mistyped or misplaced flag is not a directory to create.
func TestStartRefusesAPathThatBeginsWithADash(t *testing.T) {
	resetCommandTestState(t)
	stub := filepath.Join(os.Getenv("HOME"), "stub-bin", "claude")
	if err := os.WriteFile(stub, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())

	for _, args := range [][]string{
		{"--version", "x"},
		{"--delete", "-x"},
		{"--no-such-flag=SECRET-VALUE", "x"},
	} {
		err := runStart(nil, args)
		if err == nil || !strings.Contains(err.Error(), "./-name") {
			t.Errorf("%q: want a refusal that names ./-name: %v", args, err)
		}
		if err != nil && strings.Contains(err.Error(), "SECRET-VALUE") {
			t.Errorf("%q: the refusal shows the value: %v", args, err)
		}
	}
	if left, _ := os.ReadDir("."); len(left) != 0 {
		t.Errorf("start created %v", left)
	}

	if err := runStart(nil, []string{"./-name"}); err != nil {
		t.Fatalf("./-name: %v", err)
	}
	if fi, err := os.Stat("-name"); err != nil || !fi.IsDir() {
		t.Errorf("./-name was not started: %v", err)
	}
}
