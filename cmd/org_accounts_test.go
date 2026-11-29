package cmd

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ramazanpolat/claude-playbooks/internal/manifest"
)

// An organization's playbook lists the accounts it may run on (USE
// ACCOUNT). Failover moves it only to one of them: an account DEFAULTS'
// failover list names first, which the playbook does not list, is passed
// over; with none of its own accounts left, the session stays where it is.
func TestFailoverStaysOnThePlaybooksOwnAccounts(t *testing.T) {
	for _, c := range []struct {
		name     string
		failover []string
		want     string // the token the session resumes with, "" for none
	}{
		{"an unlisted account first", []string{"personal", "org-b"}, "tok-b"},
		{"only an unlisted account", []string{"personal"}, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			root := sandboxDefaultRoot(t)
			writePlaybook(t, root, "org", &manifest.Manifest{Launcher: "", Env: &manifest.Env{Accounts: []string{"org-a", "org-b"}}})
			fakeProcs(t, nil)
			fastFailover(t, 0, time.Minute)
			tokenAccount(t, "org-a", "tok-a")
			tokenAccount(t, "org-b", "tok-b")
			tokenAccount(t, "personal", "tok-p")
			if err := writeFailoverDefaults(root, failoverDefaults{Failover: "on", Accounts: c.failover}); err != nil {
				t.Fatal(err)
			}
			work, _ := filepath.EvalSymlinks(t.TempDir())
			out := failoverStage(t, root, "tok-b tok-p")
			t.Setenv("FAKE_WAIT", "40") // a session left at its limit ends after about 4 seconds
			t.Chdir(work)

			var err error
			msg := captureStderr(t, func() { err = runRun(nil, []string{"org"}) })
			runs := standInRuns(t, out)
			for _, r := range runs {
				if r.token == "tok-p" {
					t.Fatalf("resumed on an account the playbook does not list: %+v\n%s", runs, msg)
				}
			}
			if c.want == "" {
				if len(runs) != 0 || strings.Contains(msg, "resuming this session on") {
					t.Fatalf("moved with none of its own accounts left: %+v\n%s", runs, msg)
				}
				return
			}
			if err != nil || len(runs) != 1 || runs[0].token != c.want || !strings.Contains(msg, "resuming this session on org-b") {
				t.Fatalf("%v: %+v\n%s", err, runs, msg)
			}
		})
	}
}

// The organization's install recipe uses CREATE OR ALTER, so a playbook the
// person installed before it had a list gets the login and the list when
// the recipe is applied, and applied again the recipe changes nothing. IF
// NOT EXISTS would have left that playbook as it was.
func TestOrganizationRecipeRestrictsAnInstalledPlaybook(t *testing.T) {
	root := sandboxDefaultRoot(t)
	t.Setenv("CPB_LAUNCHER_RECEIPT", filepath.Join(t.TempDir(), "launchers"))
	mustStmt(t, "CREATE PLAYBOOK work SET launcher = ''")

	skip := writePlaybookFile(t, "CREATE PLAYBOOK IF NOT EXISTS work SET launcher = '', login = 'isolated' USE ACCOUNT machine;\n")
	if out, err := apply(t, skip); err != nil || !strings.Contains(out, "0 created, 0 changed, 1 unchanged") {
		t.Fatalf("IF NOT EXISTS: %v\n%s", err, out)
	}
	if got := readEnv(t, filepath.Join(root, "work")); got != nil && len(got.Accounts) > 0 {
		t.Fatalf("IF NOT EXISTS wrote a list: %+v", got)
	}

	recipe := writePlaybookFile(t, "CREATE OR ALTER PLAYBOOK work SET launcher = '', login = 'isolated' USE ACCOUNT machine;\n")
	if out, err := apply(t, recipe); err != nil || !strings.Contains(out, "0 created, 1 changed") {
		t.Fatalf("recipe: %v\n%s", err, out)
	}
	m, err := manifest.Read(filepath.Join(root, "work"))
	if err != nil || m == nil || !m.IsolatedLogin || m.Env == nil || strings.Join(m.Env.Accounts, ",") != "machine" {
		t.Fatalf("after the recipe: %v %+v", err, m)
	}
	if out, err := apply(t, recipe); err != nil || !strings.Contains(out, "0 created, 0 changed, 1 unchanged") {
		t.Fatalf("recipe again: %v\n%s", err, out)
	}
}
