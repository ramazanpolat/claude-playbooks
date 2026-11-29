package cmd

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ramazanpolat/claude-playbooks/internal/auth"
	"github.com/ramazanpolat/claude-playbooks/internal/config"
	"github.com/ramazanpolat/claude-playbooks/internal/manifest"
	"github.com/ramazanpolat/claude-playbooks/internal/playbook"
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

// An isolated linked playbook whose login Claude Code holds under its
// directory's Keychain name: cpb ask signs in with it, as the launch does,
// and the route view reports it.
func TestLinkedPlaybookAskAndRouteFindItsLogin(t *testing.T) {
	resetCommandTestState(t)
	aliasTestHome(t)
	clearRouteEnv(t)
	t.Setenv("CLAUDE_CODE_OAUTH_TOKEN", "")
	root := t.TempDir()
	config.PlaybooksDir = root
	target := filepath.Join(t.TempDir(), "pb")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := manifest.Write(target, &manifest.Manifest{IsolatedLogin: true}); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(root, "linked")); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(target))
	held := "Claude Code-credentials-" + hex.EncodeToString(sum[:])[:8]
	saved := auth.KeychainProbe
	auth.KeychainProbe = func(_, service string) auth.KeychainState {
		if service == held {
			return auth.KeychainPresent
		}
		return auth.KeychainAbsent
	}
	t.Cleanup(func() { auth.KeychainProbe = saved })

	pb, err := playbook.Require(root, "linked")
	if err != nil {
		t.Fatal(err)
	}
	in, err := askLoginSignIn(pb, "", false)
	if err != nil || in.mode != askLoginPlaybook || in.configDir != target {
		t.Fatalf("ask's sign-in: %+v %v", in, err)
	}
	if r := routeOf(t, "linked"); r.Auth != "oauth-login" {
		t.Fatalf("the route view: %+v", r)
	}
}
