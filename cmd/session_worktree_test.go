package cmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// gitWorktree makes what `git worktree add` leaves: main's .git folder and
// a worktree whose .git file names its folder there.
func gitWorktree(t *testing.T, main, wt, gitdir, head string) {
	t.Helper()
	admin := filepath.Join(main, ".git", "worktrees", filepath.Base(wt))
	for _, d := range []string{admin, filepath.Join(wt, "deep", "er")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if gitdir == "" {
		gitdir = admin
	}
	for f, s := range map[string]string{filepath.Join(wt, ".git"): "gitdir: " + gitdir + "\n", filepath.Join(admin, "HEAD"): head + "\n",
		filepath.Join(admin, "commondir"): "../..\n"} {
		if err := os.WriteFile(f, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestWorktreeOf(t *testing.T) {
	dir, _ := filepath.EvalSymlinks(t.TempDir())
	main := filepath.Join(dir, "app")
	at := func(n string) string { return filepath.Join(dir, "trees", n) }
	gitWorktree(t, main, at("fix"), "", "ref: refs/heads/claude/fix-login")
	gitWorktree(t, main, at("rel"), "../../app/.git/worktrees/rel", "ref: refs/heads/rel")
	gitWorktree(t, main, at("loose"), "", "0123456789012345678901234567890123456789")
	// A submodule has a .git file too, and is no worktree, also in a folder
	// named worktrees.
	submodule := func(at, gitdir string) string {
		dir, admin := filepath.Join(main, at), filepath.Join(main, ".git", "modules", at)
		for _, d := range []string{dir, admin} {
			if err := os.MkdirAll(d, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		for f, s := range map[string]string{filepath.Join(dir, ".git"): "gitdir: " + gitdir + "\n", filepath.Join(admin, "HEAD"): "ref: refs/heads/main\n"} {
			if err := os.WriteFile(f, []byte(s), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return dir
	}
	sub, subIn := submodule("lib", "../.git/modules/lib"), submodule("worktrees/lib", "../../.git/modules/worktrees/lib")
	for _, c := range []struct{ dir, path, branch string }{
		{at("fix"), at("fix"), "claude/fix-login"},
		{filepath.Join(at("fix"), "deep", "er"), at("fix"), "claude/fix-login"},
		{at("rel"), at("rel"), "rel"},
		{at("loose"), at("loose"), ""},
		{main, "", ""},
		{sub, "", ""},
		{subIn, "", ""},
		{dir, "", ""},
		{at("removed"), "", ""},
		{"not/absolute", "", ""},
		{"", "", ""},
	} {
		w := worktreeOf(c.dir)
		if (w == nil) != (c.path == "") {
			t.Fatalf("%s: %+v", c.dir, w)
		}
		if w != nil && (w.Path != c.path || deref(w.Branch, "") != c.branch) {
			t.Fatalf("%s: %s, %s", c.dir, w.Path, deref(w.Branch, "-"))
		}
	}
}

// A session started in the main checkout that works in a worktree shows it:
// the folders its transcript names come before the one it started in.
func TestSessionWorktree(t *testing.T) {
	root := sandboxDefaultRoot(t)
	writePlaybook(t, root, "alpha", nil)
	dir, _ := filepath.EvalSymlinks(t.TempDir())
	main, wt := filepath.Join(dir, "app"), filepath.Join(dir, "trees", "fix")
	gitWorktree(t, main, wt, "", "ref: refs/heads/claude/fix-login")
	a := filepath.Join(root, "alpha")
	writeSessionFile(t, a, 301, sidLive, main, "interactive", liveStart, time.Now())
	writeSessionFile(t, a, 302, sidOld, main, "interactive", liveStart, time.Now().Add(-time.Hour))
	fakeProcInfo(t, map[int]procInfo{301: {start: liveStart}, 302: {start: liveStart}})
	p := filepath.Join(a, "projects", encodeProjectDir(main), sidLive+".jsonl")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	lines := ""
	for _, c := range []string{main, wt, main} {
		b, _ := json.Marshal(map[string]string{"type": "user", "cwd": c})
		lines += string(b) + "\n"
	}
	if err := os.WriteFile(p, []byte(lines), 0o600); err != nil {
		t.Fatal(err)
	}
	var rows []struct {
		Cwd      string
		Worktree *struct{ Path, Branch string }
	}
	out := mustStmt(t, "SHOW SESSIONS --json")
	if err := json.Unmarshal([]byte(out), &rows); err != nil || len(rows) != 2 {
		t.Fatalf("%v\n%s", err, out)
	}
	if w := rows[0].Worktree; rows[0].Cwd != main || w == nil || w.Path != wt || w.Branch != "claude/fix-login" {
		t.Fatalf("%+v", rows[0])
	}
	if rows[1].Worktree != nil {
		t.Fatalf("no transcript, started in the main checkout: %+v", rows[1].Worktree)
	}
}
