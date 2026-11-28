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
