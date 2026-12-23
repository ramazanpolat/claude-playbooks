package tui

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ramazanpolat/claude-playbooks/internal/testenv"
)

// These run the TUI on cpb itself, built from this tree, over a registry of
// their own in a temporary HOME: what the forms write is the grammar's, and
// what a plan says is what applying it does.

func realCpb(t *testing.T) (*harness, ExecRunner) {
	t.Helper()
	if testing.Short() {
		t.Skip("builds cpb")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "cpb")
	if out, err := exec.Command("go", "build", "-o", bin, "../..").CombinedOutput(); err != nil {
		t.Fatalf("building cpb: %v\n%s", err, out)
	}
	path, err := testenv.HermeticPath()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(path) })
	helper := filepath.Join(dir, "helper")
	if err := os.WriteFile(helper, []byte("#!/bin/sh\n[ \"$1\" = --check ] && exit 0\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(dir, "home")
	reg := filepath.Join(home, "registry")
	if err := os.MkdirAll(reg, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", path)
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("XDG_STATE_HOME", "")
	t.Setenv("CPB_SECRET_HELPER", helper)
	r := ExecRunner{Bin: bin, Prefix: []string{"--playbooks-dir", reg}}
	hs := &harness{t: t}
	hs.m = New(Options{Runner: r, Now: time.Now, Home: home, Cwd: dir, Poll: time.Nanosecond,
		Clipboard: func(s string) error { hs.clip = append(hs.clip, s); return nil }})
	hs.run(hs.m.loadAll())
	if hs.m.err != "" {
		t.Fatal(hs.m.err)
	}
	return hs, r
}

// clear empties the field the cursor is in.
func (hs *harness) clear() { hs.keys("ctrl+u") }

// confirm applies the plan on the screen, which must be ready.
func (hs *harness) confirm(want ...string) {
	hs.t.Helper()
	s, ok := hs.m.flow.top().(*planStep)
	if !ok || !s.ready() {
		hs.t.Fatalf("no plan to apply:\n%s", hs.view())
	}
	hs.shows(want...)
	hs.keys("enter")
	if hs.m.flow != nil {
		hs.t.Fatalf("it was not applied:\n%s", hs.view())
	}
}

func TestEditsOnRealCpb(t *testing.T) {
	hs, r := realCpb(t)
	st := func() *State { return &hs.m.st }

	// A set, a second one, and an account, from the forms.
	for _, n := range []string{"base", "env"} { // "env" is a word of the grammar
		hs.keys("4", "n")
		hs.typed(n)
		hs.keys("down")
		hs.typed("It's " + n)
		hs.keys("enter")
		hs.confirm("CREATE ENV")
		if hs.m.view != vEnvs || hs.m.current() != (obj{kEnv, n}) {
			t.Fatalf("after creating %s: on %v", n, hs.m.current())
		}
	}
	if e := st().env("env"); e == nil || e.Description != "It's env" {
		t.Fatalf("env sets: %+v", st().Envs)
	}
	for _, n := range []string{"one", "two"} {
		hs.keys("3", "n")
		hs.typed(n)
		hs.keys("down", "down", "down", "down")
		hs.typed("keychain:" + n)
		hs.keys("enter")
		hs.confirm("CREATE ACCOUNT " + n)
	}
	hs.keys("n")
	hs.typed("gate")
	hs.keys("down", "right", "down")
	hs.typed("http://localhost:4000")
	hs.keys("down", "right", "down")
	hs.typed("keychain:gate")
	hs.keys("down")
	hs.typed("glm-5.3")
	hs.keys("enter")
	hs.confirm("CREATE ACCOUNT gate")
	if a := st().account("gate"); a == nil || a.Provider != "gateway" || a.Models["model"] != "glm-5.3" {
		t.Fatalf("accounts: %+v", st().Accounts)
	}

	// A playbook, and each of its settings.
	hs.keys("2", "n")
	hs.typed("alpha")
	hs.keys("enter")
	hs.confirm("CREATE PLAYBOOK alpha", "Creates playbook alpha.")
	p := func() *Playbook {
		if x := st().playbook("alpha"); x != nil {
			return x
		}
		t.Fatalf("no alpha: %+v", st().Playbooks)
		return nil
	}
	hs.choose("Accounts")
	hs.keys("space", "down", "space", "enter") // the first two of gate, one, two
	hs.confirm("Accounts after  gate, one")
	if got := strings.Join(p().Accounts, " "); got != "gate one" {
		t.Fatalf("accounts %q", got)
	}
	hs.choose("Accounts")
	hs.keys("]", "enter")
	hs.confirm()
	if got := strings.Join(p().Accounts, " "); got != "one gate" {
		t.Fatalf("after moving the first down: %q", got)
	}
	hs.choose("Accounts")
	hs.keys("space", "up", "space", "enter")
	hs.confirm("USE ACCOUNT ''")
	if len(p().Accounts) != 0 {
		t.Fatalf("after removing all: %q", p().Accounts)
	}
	hs.choose("Model")
	hs.typed("my-model")
	hs.keys("enter")
	hs.confirm()
	if deref(p().Model) != "my-model" {
		t.Fatalf("model %v", p().Model)
	}
	hs.choose("Model")
	hs.keys("enter")
	hs.confirm("RESET model")
	if p().Model != nil {
		t.Fatalf("model %v", *p().Model)
	}
	hs.choose("Env sets")
	hs.keys("down", "space", "enter")
	hs.confirm("USE ENV")
	if got := strings.Join(p().Envs, " "); got != "env" {
		t.Fatalf("env sets %q", got)
	}
	setVar := func(first string, keys ...string) {
		hs.choose("Variables")
		if first != "" {
			hs.typed(first)
		}
		hs.keys("enter")
		hs.keys(keys...)
	}
	setVar("", "down", "down")
	hs.typed("it's a value")
	hs.keys("up", "up")
	hs.typed("GREETING")
	hs.keys("enter")
	hs.confirm("SET VAR GREETING=")
	setVar("", "down", "right", "down")
	hs.typed("keychain:x")
	hs.keys("up", "up")
	hs.typed("MY_TOKEN")
	hs.keys("enter")
	hs.confirm("SET VAR MY_TOKEN FROM 'keychain:x'")
	if v := p().Vars; len(v) != 2 || deref(v[0].Value)+deref(v[1].Value) != "it's a value" || deref(v[0].Ref)+deref(v[1].Ref) != "keychain:x" {
		t.Fatalf("variables %+v", v)
	}
	setVar("GREETING", "right", "right", "enter")
	hs.confirm("BLOCK VAR GREETING")
	setVar("GREETING", "right", "enter")
	hs.confirm("UNSET VAR GREETING")
	if v := p().Vars; len(v) != 1 {
		t.Fatalf("variables %+v", v)
	}
	hs.choose("Settings")
	hs.clear()
	hs.typed("al")
	hs.keys("down", "right", "down", "right", "down", "right", "down", "down")
	hs.typed("~/bin/line --it's")
	hs.keys("down")
	hs.typed("5")
	hs.keys("enter")
	hs.confirm("login = 'isolated'")
	if x := p(); deref(x.Launcher) != "al" || x.LoginProperty != "isolated" || x.GlobalInstructions != "inherited" || x.Failover != "on" ||
		deref(x.Statusline.Command) != "~/bin/line --it's" || x.Statusline.Refresh == nil || *x.Statusline.Refresh != 5 {
		t.Fatalf("settings %+v", x)
	}
	hs.choose("Settings")
	hs.keys("down", "down", "down", "down", "down")
	hs.clear()
	hs.keys("enter")
	hs.confirm("RESET statusline")
	if p().Statusline.Command != nil {
		t.Fatalf("status line %+v", p().Statusline)
	}

	// The defaults, an account's settings, a set's use.
	hs.keys("5")
	hs.choose("Default env sets")
	hs.keys("space", "enter")
	hs.confirm()
	hs.choose("Default account")
	hs.typed("two")
	hs.keys("enter")
	hs.confirm()
	hs.choose("Failover")
	hs.keys("right", "down")
	hs.typed("one, two")
	hs.keys("enter")
	hs.confirm()
	if d := st().Defaults; strings.Join(d.Envs, " ") != "base" || deref(d.Account) != "two" || d.Failover != "on" || strings.Join(d.FailoverAccounts, " ") != "one two" {
		t.Fatalf("defaults %+v", d)
	}
	hs.choose("Failover")
	hs.keys("right", "down")
	hs.clear()
	hs.keys("enter")
	hs.confirm("RESET failover_accounts")
	hs.choose("Default account")
	hs.typed("none")
	hs.keys("enter")
	hs.confirm("USE ACCOUNT ''")
	hs.on(kAccount, "one").choose("Settings")
	hs.keys("right", "down")
	hs.typed("The first one")
	hs.keys("enter")
	hs.confirm()
	if a := st().account("one"); a.Access != "listed" || deref(a.Description) != "The first one" {
		t.Fatalf("account %+v", a)
	}
	hs.on(kAccount, "two").choose("Give it to a playbook")
	hs.keys("enter")
	hs.confirm("USE ACCOUNT two")
	hs.on(kEnv, "base").choose("Attach it to a playbook")
	hs.keys("enter")
	hs.confirm("ADD ENV base")

	// What cpb refuses stays on the screen with its reason, and cannot be
	// applied; what is so already has nothing to apply.
	hs.on(kEnv, "env").choose("Drop it")
	if s := hs.m.flow.top().(*planStep); s.ready() || s.err == "" {
		t.Fatalf("a set in use can be dropped:\n%s", hs.view())
	}
	hs.keys("enter", "esc", "esc")
	hs.keys(":")
	hs.clear()
	hs.typed("ALTER PLAYBOOK alpha USE ACCOUNT two;")
	hs.keys("enter")
	hs.shows("Nothing to change")
	hs.keys("enter", ":")
	hs.clear()
	hs.typed("ALTER PLAYBOOK alpha FROB x")
	hs.keys("enter")
	if s := hs.m.flow.top().(*planStep); s.ready() || s.err == "" || strings.Contains(s.err, "stdin") {
		t.Fatalf("a statement that is none:\n%s", hs.view())
	}
	hs.keys("esc", "esc")

	// Rename follows the playbook; dropping it takes its name.
	hs.on(kPlaybook, "alpha").choose("Rename")
	hs.clear()
	hs.typed("model") // also a word of the grammar
	hs.keys("enter")
	hs.confirm("RENAME TO 'model'")
	if hs.m.current() != (obj{kPlaybook, "model"}) {
		t.Fatalf("after the rename: on %v", hs.m.current())
	}
	hs.choose("Drop it")
	hs.keys("enter")
	if st().playbook("model") == nil {
		t.Fatal("dropped before its name was typed")
	}
	hs.typed("model")
	hs.confirm("Deletes playbook model.", "its history with it")
	if len(st().Playbooks) != 0 {
		t.Fatalf("still there: %+v", st().Playbooks)
	}
	hs.on(kEnv, "env").choose("Drop it")
	hs.confirm()
	if out, _ := r.Run("SHOW", "ENVS", "--json"); !json.Valid(out) || strings.Contains(string(out), "It's env") {
		t.Fatalf("env sets: %s", out)
	}
}

// What cpb itself says of an INCLUDE and of an account's identity.
func TestIncludeAndIdentityOnRealCpb(t *testing.T) {
	hs, _ := realCpb(t)
	inc := filepath.Join(hs.m.o.Home, "more.cpb")
	if err := os.WriteFile(inc, []byte("CREATE ENV fromfile;\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"INCLUDE '" + inc + "'", "CREATE ENV typed; INCLUDE '" + inc + "'"} {
		hs.keys("4", ":")
		hs.clear()
		hs.typed(s)
		hs.keys("enter")
		hs.shows("INCLUDE reads another file")
		hs.keys("enter", "esc", "esc")
	}
	if n := len(hs.m.st.Envs); n != 0 {
		t.Fatalf("%d env sets were made", n)
	}
	hs.keys(":")
	hs.clear()
	hs.typed("CREATE ACCOUNT a SET provider = 'anthropic', auth = 'claude_login', identity = 'someone@example.com', description = 'mine'")
	hs.keys("enter")
	hs.confirm()
	hs.on(kAccount, "a").keys("c")
	hs.shows("auth = 'claude_login', description = 'mine';", "identity label is left out")
	if strings.Contains(hs.view(), "someone@") {
		t.Fatalf("shown:\n%s", hs.view())
	}
}
