package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// A change is planned before it is applied, applied as planned, and only on
// enter; the log keeps it.
func TestAppliesOnlyWhatWasPlanned(t *testing.T) {
	hs := newHarness(t, 100, 30)
	hs.on(kPlaybook, "alpha").choose("Accounts")
	hs.keys("down", "space", "enter")
	want := "ALTER PLAYBOOK alpha USE ACCOUNT work, gateway;\n"
	if a := hs.r.applies; len(a) != 1 || !a[0].dry() || a[0].stmts != want {
		t.Fatalf("the plan: %v", a)
	}
	for _, k := range []string{"y", "n", "space", "down", "q", "esc", "esc", "esc"} {
		hs.keys(k)
	}
	if len(hs.r.applies) != 1 || hs.m.flow != nil || hs.quit {
		t.Fatalf("another key did something: %v", hs.r.applies)
	}
	hs.choose("Accounts")
	hs.keys("down", "space", "enter", "enter")
	a := hs.r.applies
	if len(a) != 3 || a[2].dry() || a[2].stmts != want || a[2].args != "" {
		t.Fatalf("the apply: %v", a)
	}
	hs.shows("Done: ALTER PLAYBOOK alpha USE ACCOUNT work, gateway")
	if l := hs.m.log[len(hs.m.log)-1]; l.what != "applied" || l.text+";\n" != want {
		t.Fatalf("the log: %+v", l)
	}
	if n := strings.Count(strings.Join(hs.r.calls, "\n"), "SHOW PLAYBOOKS --json"); n != 2 {
		t.Fatalf("read %d times: %v", n, hs.r.calls)
	}
}

// What cpb refuses cannot be applied, and says why; what fails to apply
// stays, with the error, and is not tried again by the same enter.
func TestRefusedAndFailed(t *testing.T) {
	hs := newHarness(t, 100, 30)
	hs.r.plan = planOf("DROP", "ENV", "{\"kind\":\"env\",\"name\":\"proxy\"}", "refused", "", "/dev/stdin:1: env set \"proxy\" is used by router; nothing was written")
	hs.on(kEnv, "proxy").choose("Drop it")
	hs.shows("  env set \"proxy\" is used by router  ")
	hs.keys("enter", "enter")
	if len(hs.r.applies) != 1 {
		t.Fatalf("applied what was refused: %v", hs.r.applies)
	}
	hs = newHarness(t, 100, 30)
	hs.r.refuse = "Error: /dev/stdin: line 1: the disk is full; nothing was written\n"
	hs.on(kEnv, "tools").choose("Drop it")
	hs.keys("enter")
	hs.shows("the disk is full")
	if v := hs.view(); strings.Contains(v, "stdin") || strings.Contains(v, "Done") {
		t.Fatal(v)
	}
	hs.keys("enter")
	if len(hs.r.applies) != 2 || hs.m.log[len(hs.m.log)-1].what != "failed" {
		t.Fatalf("%v, log %v", hs.r.applies, hs.m.log)
	}
	// A cpb that answers no JSON: its words, not a decoding error.
	hs = newHarness(t, 100, 30)
	hs.r.plan, hs.r.notes = " ", "Error: the registry is locked\n"
	hs.on(kEnv, "tools").choose("Drop it")
	hs.shows("the registry is locked")
}

// A playbook is deleted only once its name is typed, and only then is cpb
// told --yes.
func TestDropTakesTheNameTyped(t *testing.T) {
	hs := newHarness(t, 100, 30)
	target := "{\"kind\":\"playbook\",\"name\":\"writer\"}"
	hs.r.plan = planOf("DROP", "PLAYBOOK", target, "dropped", "{\"type\":\"delete\",\"what\":\"playbook\",\"path\":\"/home/me/.claude-playbooks/writer\",\"bytes\":48211233}", "")
	hs.on(kPlaybook, "writer").choose("Drop it")
	hs.shows("Deletes ~/.claude-playbooks/writer, 48.2 MB", "3 live sessions of writer", "Type writer to delete")
	hs.keys("enter", "y", "enter")
	hs.send(tea.PasteMsg{Content: "writer"})
	hs.keys("enter", "backspace")
	hs.typed("write")
	hs.keys("enter")
	if len(hs.r.applies) != 1 {
		t.Fatalf("dropped without its name: %v", hs.r.applies)
	}
	hs.keys("r", "enter")
	if a := hs.r.applies; len(a) != 2 || a[1].args != "--yes" {
		t.Fatalf("%v", a)
	}
	// Typed as a statement, it is the same.
	hs = newHarness(t, 100, 30)
	hs.r.plan = planOf("DROP", "PLAYBOOK", target, "dropped", "", "")
	hs.keys("4", ":")
	hs.clear()
	hs.typed("cpb DROP PLAYBOOK writer;")
	hs.keys("enter", "enter")
	if a := hs.r.applies; len(a) != 1 || a[0].stmts != "DROP PLAYBOOK writer;\n" {
		t.Fatalf("%v", a)
	}
}

// What a plan would fetch, run, replace and warn about is all in its box.
func TestPlanSaysWhatItDoes(t *testing.T) {
	hs := newHarness(t, 120, 40)
	hs.r.notes = "Note: a note of cpb's\nWarning: /dev/stdin:1: said twice\n"
	p := planOf("ALTER", "PLAYBOOK", "{\"kind\":\"playbook\",\"name\":\"alpha\"}", "changed",
		"{\"type\":\"command\",\"argv\":[\"claude\",\"plugin\",\"install\",\"x@y\"],\"network\":true},"+
			"{\"type\":\"delete\",\"what\":\"skill\",\"path\":\"/home/me/.claude-playbooks/alpha/skills/s\",\"bytes\":2048},"+
			"{\"type\":\"skill\",\"op\":\"copy\",\"name\":\"s\",\"source\":\"https://me:pw@example.com/s\"}", "")
	hs.r.plan = strings.Replace(p, "\"reason\":null", "\"reason\":null,\"warnings\":[{\"message\":\"said twice\"},{\"message\":\"said once\"}]", 1)
	hs.on(kPlaybook, "alpha").choose("Type another change")
	hs.typed("SET agent = 'a:b'")
	hs.keys("enter")
	hs.shows("Runs claude plugin install x@y, from the network.", "Deletes ~/.claude-playbooks/alpha/skills/s, 2.0 kB. This",
		"Copies the skill s from https://•••••@example.com/s.", "a note of cpb's", "said once")
	if n := strings.Count(hs.view(), "said twice"); n != 1 {
		t.Fatalf("said %d times:\n%s", n, hs.view())
	}
}

// A plan longer than the box: enter shows the rest of it before it applies.
func TestLongPlanIsShownWhole(t *testing.T) {
	hs := newHarness(t, 80, 24)
	hs.keys("2", ":")
	hs.clear()
	hs.typed("ALTER PLAYBOOK alpha SET statusline.command = '" + strings.Repeat("echo word; ", 150) + "'")
	hs.keys("enter")
	hs.shows("enter shows them")
	if strings.Contains(hs.view(), "Changes playbook alpha.") {
		t.Fatalf("it fits, so this tests nothing:\n%s", hs.view())
	}
	for i := 0; !strings.Contains(hs.view(), "Changes playbook alpha."); i++ {
		if n := len(hs.r.applies); n != 1 || i > 20 {
			t.Fatalf("%d calls after %d pages:\n%s", n, i, hs.view())
		}
		hs.keys("enter")
	}
	hs.keys("up")
	hs.shows("enter shows them")
	hs.keys("down", "enter")
	if n := len(hs.r.applies); n != 2 || hs.r.applies[1].stmts != hs.r.applies[0].stmts {
		t.Fatalf("not applied at its end: %v\n%s", hs.r.applies, hs.view())
	}
}

// An included file is read again by the apply, so it could do what the plan
// did not show.
func TestIncludeIsRefused(t *testing.T) {
	hs := newHarness(t, 100, 30)
	hs.r.plan = strings.Replace(planOf("DROP", "PLAYBOOK", "{\"kind\":\"playbook\",\"name\":\"alpha\"}", "dropped", "", ""),
		"\"schema\":1", "\"schema\":1,\"files\":[\"/dev/stdin\",\"/home/me/x.cpb\"]", 1)
	if !strings.Contains(hs.r.plan, "x.cpb") {
		t.Fatal("not planted")
	}
	hs.keys("2", ":")
	hs.clear()
	hs.typed("INCLUDE '/home/me/x.cpb'")
	hs.keys("enter")
	hs.shows("INCLUDE reads another file")
	hs.typed("alpha")
	hs.keys("enter")
	if n := len(hs.r.applies); n != 1 {
		t.Fatalf("it was applied: %v", hs.r.applies)
	}
}

// While a statement is applied nothing interrupts it: ctrl+c quits after it.
func TestQuitWaitsForAnApply(t *testing.T) {
	hs := newHarness(t, 100, 30)
	hs.hold = true
	hs.on(kEnv, "tools").choose("Drop it")
	hs.keys("enter", "enter", "esc", "ctrl+c")
	if hs.quit || len(hs.held) != 1 || len(hs.r.applies) != 2 {
		t.Fatalf("quit %v, %d held, %v", hs.quit, len(hs.held), hs.r.applies)
	}
	hs.shows("applying…", "Quitting once the statement is through")
	hs.send(hs.held[0])
	if !hs.quit {
		t.Fatal("it did not quit afterwards")
	}
}

// An answer to a plan the user has left changes nothing.
func TestPlanLeftBehind(t *testing.T) {
	hs := newHarness(t, 100, 30)
	m := hs.m
	hs.on(kEnv, "tools")
	late := m.plan(change{stmt: "DROP ENV tools"})
	hs.keys("esc")
	m.plan(change{stmt: "DROP ENV proxy"})
	hs.send(late())
	if s := m.flow.top().(*planStep); s.res != nil || s.ready() {
		t.Fatal("another plan's answer was taken")
	}
}

// esc goes back a step at a time and a form keeps what was typed.
func TestBackKeepsTheForm(t *testing.T) {
	hs := newHarness(t, 100, 30)
	hs.keys("4", "n")
	hs.typed("mine")
	hs.keys("enter")
	hs.shows("CREATE ENV mine")
	hs.keys("esc")
	hs.shows("New env set", "mine▏")
	hs.keys("esc")
	if hs.m.flow != nil {
		t.Fatal("still open")
	}
}

func TestStatementsAreQuoted(t *testing.T) {
	for in, want := range map[string]string{"alpha": "alpha", "a.b-c_1": "a.b-c_1", "env": "'env'", "Model": "'Model'", "two words": "'two words'",
		"it's": "'it''s'", "": "''", "x;DROP": "'x;DROP'"} {
		if got := name(in); got != want {
			t.Errorf("name(%q) = %s, want %s", in, got, want)
		}
	}
	hs := newHarness(t, 100, 30)
	hs.on(kEnv, "tools").choose("Description")
	hs.clear()
	hs.typed("a'; DROP ENV proxy; -- \\")
	hs.keys("enter")
	if got := hs.r.applies[0].stmts; got != "ALTER ENV tools DESCRIPTION 'a''; DROP ENV proxy; -- \\';\n" {
		t.Fatalf("%q", got)
	}
}
