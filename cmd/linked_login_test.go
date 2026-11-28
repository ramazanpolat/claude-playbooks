package cmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ramazanpolat/claude-playbooks/internal/manifest"
)

// A playbook linked into a root runs as the directory its link names, as
// the same directory does where it lives: Claude Code names its Keychain
// login by that string, so both find one login. A native playbook runs as
// its own path.
func TestLinkedPlaybookRunsAsItsDirectory(t *testing.T) {
	root := sandboxDefaultRoot(t)
	writePlaybook(t, root, "native", nil)
	target := filepath.Join(t.TempDir(), "pb")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := manifest.Write(target, &manifest.Manifest{}); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(root, "linked")); err != nil {
		t.Fatal(err)
	}
	log := resumeClaude(t)
	chdirT(t, t.TempDir())
	for name, want := range map[string]string{"linked": target, "native": filepath.Join(root, "native")} {
		got, msg, err := runClaude(t, log, name)
		if err != nil {
			t.Fatalf("%s: %v %s", name, err, msg)
		}
		f := strings.Split(strings.TrimSpace(got), "|")
		if len(f) < 2 || f[1] != want {
			t.Errorf("%s: CLAUDE_CONFIG_DIR %q, want %q", name, got, want)
		}
	}
	// cpb auth status reports the directory a launch passes.
	authStatusJSON = true
	t.Cleanup(func() { authStatusJSON = false })
	raw := captureStdout(t, func() {
		if err := runAuthStatus(nil, []string{"linked"}); err != nil {
			t.Fatal(err)
		}
	})
	var rows []map[string]any
	if err := json.Unmarshal([]byte(raw), &rows); err != nil || len(rows) != 1 || rows[0]["dir"] != target {
		t.Fatalf("auth status of a linked playbook: %v %s", err, raw)
	}
}
