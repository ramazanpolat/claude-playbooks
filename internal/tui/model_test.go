package tui

import (
	"errors"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// everyScreen are the ways to each screen and each step of an edit.
var everyScreen = map[string]func(*harness){
	"sessions":      func(hs *harness) { hs.keys("1") },
	"by account":    func(hs *harness) { hs.keys("g", "end") },
	"playbooks":     func(hs *harness) { hs.keys("2", "end") },
	"accounts":      func(hs *harness) { hs.keys("3", "end") },
	"envs":          func(hs *harness) { hs.keys("4", "down") },
	"defaults":      func(hs *harness) { hs.keys("5") },
	"log":           func(hs *harness) { hs.keys("y", "6") },
	"session page":  func(hs *harness) { hs.keys("o", "end") },
	"playbook page": func(hs *harness) { hs.on(kPlaybook, "router").keys("o", "end") },
	"account page":  func(hs *harness) { hs.on(kAccount, "home").keys("o") },
	"env page":      func(hs *harness) { hs.on(kEnv, "proxy").keys("o") },
	"statements":    func(hs *harness) { hs.on(kPlaybook, "router").keys("c") },
	"help":          func(hs *harness) { hs.keys("?") },
	"finder":        func(hs *harness) { hs.keys("f", "down") },
	"finder, do":    func(hs *harness) { hs.keys("f"); hs.typed("router set"); hs.keys("down", "down") },
	"menu":          func(hs *harness) { hs.on(kPlaybook, "router").keys("enter", "down") },
	"accounts of":   func(hs *harness) { hs.on(kPlaybook, "router").choose("Accounts"); hs.keys("space") },
	"model":         func(hs *harness) { hs.on(kPlaybook, "router").choose("Model"); hs.typed("x") },
	"variables":     func(hs *harness) { hs.on(kPlaybook, "router").choose("Variables") },
	"variable":      func(hs *harness) { hs.on(kPlaybook, "router").choose("Variables"); hs.keys("down", "enter") },
	"settings":      func(hs *harness) { hs.on(kPlaybook, "router").choose("Settings"); hs.keys("down", "enter") },
	"new playbook":  func(hs *harness) { hs.keys("2", "n") },
	"new account":   func(hs *harness) { hs.keys("3", "n", "enter") },
	"statement":     func(hs *harness) { hs.on(kEnv, "proxy").keys(":") },
	"plan":          func(hs *harness) { hs.on(kAccount, "work").choose("Make it the default") },
	"confirm":       func(hs *harness) { hs.m.ask = &confirm{path: "/home/me/DEV/app/router.cpb"} },
}

// Every screen is exactly the terminal's size, whatever that is, and none
// panics on one that is too small to be of use.
func TestScreensFitTheTerminal(t *testing.T) {
	cjk := strings.NewReplacer("alpha", "中文プレイブック名前がとても長い", "claude-opus-5-5", "模型名字🙂很长很长很长", "release notes", "发布说明🙂很长很长很长很长很长很长很长")
	for _, size := range [][2]int{{80, 24}, {103, 30}, {104, 30}, {60, 15}, {200, 60}, {40, 10}, {20, 5}, {10, 3}, {4, 2}, {1, 1}} {
		for what, do := range everyScreen {
			for _, wide := range []bool{false, true} {
				r := fixture()
				if wide {
					for _, k := range []string{"SHOW PLAYBOOKS --json", "SHOW SESSIONS --json"} {
						r.out[k] = cjk.Replace(r.out[k])
					}
				}
				hs := newHarnessIn(t, size[0], size[1], "/home/me/DEV/app", r)
				hs.frames = func(string) { hs.fits(what) }
				do(hs)
			}
		}
	}
	// Smaller while something is open, and larger again.
	for _, do := range everyScreen {
		hs := newHarness(t, 120, 40)
		do(hs)
		hs.frames = func(string) { hs.fits("after a resize") }
		hs.send(tea.WindowSizeMsg{Width: 30, Height: 6})
		hs.keys("down", "down", "up")
		hs.send(tea.WindowSizeMsg{Width: 90, Height: 30})
	}
}

// A name is text: what it holds of control characters moves no cursor.
func TestControlCharactersAreSpaces(t *testing.T) {
	// # stands for the start of a JSON escape by code.
	odd := strings.ReplaceAll("re#001b[2Jlease\\nnotes #009b31m\\\\n", "#", "\\"+"u")
	r := fixture()
	r.out["SHOW SESSIONS --json"] = strings.Replace(fixtureSessions, "release notes", odd, 1)
	hs := newHarnessIn(t, 100, 30, "/home/me/DEV/app", r)
	if got := hs.m.st.Sessions[0].title(); got != "re [2Jlease notes  31m\\n" {
		t.Fatalf("the name is %q", got)
	}
	hs.fits("sessions")
}

// A screen's footer names the statement whose output it shows, and every one
// named ran: the screen can be had in a script.
func TestScreensNameReadsThatRan(t *testing.T) {
	for what, stmt := range map[string]string{"sessions": "SHOW SESSIONS", "playbooks": "SHOW PLAYBOOKS", "accounts": "SHOW ACCOUNTS",
		"envs": "SHOW ENVS", "defaults": "SHOW DEFAULTS", "playbook page": "EXPLAIN PLAYBOOK router", "statements": "SHOW CREATE PLAYBOOK router --skip-secrets"} {
		hs := newHarness(t, 120, 40)
		everyScreen[what](hs)
		l := strings.Split(strings.TrimRight(hs.view(), "\n"), "\n")
		if !strings.HasSuffix(l[len(l)-1], "cpb "+stmt) {
			t.Errorf("%s: the footer is %q", what, l[len(l)-1])
		}
		if !has(hs.r.calls, stmt+" --json") && !has(hs.r.calls, stmt) {
			t.Errorf("%s names %q, which never ran (ran: %v)", what, stmt, hs.r.calls)
		}
		for _, c := range hs.r.calls {
			if !strings.HasPrefix(c, "SHOW ") && !strings.HasPrefix(c, "EXPLAIN ") {
				t.Errorf("%s: a read that is none: %s", what, c)
			}
		}
	}
}

// The board sorts itself as sessions change state; the cursor stays on its
// session, and on the nearest one once that has ended.
func TestSelectionFollows(t *testing.T) {
	hs := newHarness(t, 100, 30)
	outline := "77aa0006-403f-46da-8216-e39b2a71dae9"
	hs.on(kSession, outline)
	busy := strings.Replace(fixtureSessions, "\"status\":\"idle\",\"name\":\"outline\"", "\"status\":\"busy\",\"name\":\"outline\"", 1)
	if busy == fixtureSessions {
		t.Fatal("nothing changed")
	}
	hs.r.out["SHOW SESSIONS --json"] = busy
	at := hs.m.places[vSessions].at
	hs.run(hs.m.loadLive())
	if got := hs.m.current(); got.id != outline || hs.m.places[vSessions].at == at {
		t.Fatalf("on %v at %d, was at %d", got, hs.m.places[vSessions].at, at)
	}
	hs.r.out["SHOW SESSIONS --json"] = "[]"
	hs.run(hs.m.loadLive())
	hs.shows("No live Claude Code sessions", "<launcher> --resume")
	hs.keys("down", "enter", "y", "o", "space")
	hs.fits("no sessions")
}

func TestFolds(t *testing.T) {
	hs := newHarness(t, 100, 30)
	if v := hs.view(); strings.Contains(v, "letters") || !strings.Contains(v, "Quiet for a day or more 2  folded") {
		t.Fatalf("the quiet ones are not folded:\n%s", v)
	}
	hs.keys("end", "enter")
	hs.shows("letters")
	if s := hs.m.st.session(hs.m.current().id); s == nil || s.state(now) != stQuiet {
		t.Fatalf("opened, the cursor is on %v", hs.m.current())
	}
	hs.keys("space")
	if hs.m.current().kind != kGroup || strings.Contains(hs.view(), "letters") {
		t.Fatalf("not folded again:\n%s", hs.view())
	}
	// Going to a folded session opens its group.
	hs.on(kSession, "77aa0007-403f-46da-8216-e39b2a71dae9").shows("letters")
}

func TestStates(t *testing.T) {
	hs := newHarness(t, 100, 30)
	hs.shows("■ release notes", "● translate the guide", "○ outline", "□ fix the login test")
	for _, x := range []struct {
		used  float64
		hours int // to the reset of a week
		want  string
	}{{50, 84, ""}, {80, 84, "runs out in ~21h 00m"}, {100, 84, "used up"}, {5, 167, ""}, {10, 0, ""}} {
		w := &UsageWindow{UsedPercentage: x.used, ResetsAt: now.Add(time.Duration(x.hours) * time.Hour).Format(time.RFC3339)}
		if got := pace(w, oneWeek, now); got != x.want {
			t.Errorf("%v%% with %dh left: %q, want %q", x.used, x.hours, got, x.want)
		}
	}
}

func TestFinder(t *testing.T) {
	hs := newHarness(t, 100, 30)
	names := func() []string {
		var out []string
		for _, h := range hs.m.hits() {
			if s := hs.m.st.session(h.o.id); s != nil {
				out = append(out, s.title())
			} else {
				out = append(out, strings.TrimSpace(h.do+" "+h.o.id))
			}
		}
		return out
	}
	hs.keys("f")
	hs.typed("is:working @home")
	if got := names(); !reflect.DeepEqual(got, []string{"chapter two"}) {
		t.Fatalf("%q", got)
	}
	for q, want := range map[string][]string{
		"wt:":              {"translate the guide", "fix the login test"},
		"wt:login":         {"fix the login test"},
		"wt:dev/trees":     {"fix the login test"},
		"wt:guide-tr":      {"translate the guide"},
		"cwd:~/dev/app":    {"release notes", "fix the login test"},
		"cwd:app wt:login": {"fix the login test"},
		"cwd:trees":        nil,
		// An absolute path, as copied from a shell.
		"cwd:/home/me/dev/app":             {"release notes", "fix the login test"},
		"wt:/home/me/dev/trees/login-test": {"fix the login test"},
		"/home/me/dev/app":                 {"release notes", "fix the login test"},
		// The home folder's own name is in every path, so it finds nothing.
		"cwd:home/me":    nil,
		"fix/login-test": {"fix the login test"},
	} {
		hs.keys("ctrl+u")
		hs.typed(q)
		got := names()
		sort.Strings(got)
		sort.Strings(want)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: %q", q, got)
		}
	}
	hs.keys("ctrl+u")
	hs.typed("rout")
	if got := names(); got[0] != "router" {
		t.Fatalf("%q", got)
	}
	hs.keys("enter")
	if hs.m.find != nil || hs.m.current() != (obj{kPlaybook, "router"}) {
		t.Fatalf("on %v", hs.m.current())
	}
	// An action starts from here: its first step, on its object.
	hs.keys("ctrl+k")
	hs.typed("alpha rename")
	hs.keys("enter")
	hs.shows("Rename alpha")
	hs.keys("esc", "f")
	hs.typed("nothing like this")
	hs.shows("Nothing matches.")
	hs.keys("enter", "esc")
	if hs.m.find != nil {
		t.Fatal("still open")
	}
}

// The account is the last column to go, never cut below its name when there
// is room, and the headings stand over their columns.
func TestSessionColumns(t *testing.T) {
	for w, want := range map[int]string{
		40:  "",
		50:  "Account",
		60:  "Account Folder Playbook",
		80:  "Account Folder Playbook Worktree",
		146: "Account Folder Playbook Worktree",
	} {
		hs := newHarness(t, max(w, 80), 40)
		title, cols := hs.m.sessionColumns(w)
		var heads []string
		sum := title
		for _, c := range cols {
			heads = append(heads, c.head)
			sum += c.w
			if c.head == "Account" && c.w != len("gateway")+1 {
				t.Fatalf("%d: account is %d wide", w, c.w)
			}
		}
		sort.Strings(heads)
		if got := strings.Join(heads, " "); got != want || sum != w-11 || (len(cols) > 0 && title < titleLeast) {
			t.Fatalf("%d: %q, title %d, sum %d", w, got, title, sum)
		}
		if h := hs.m.sessionHead(w); width(h) != w {
			t.Fatalf("%d: heading is %d wide", w, width(h))
		}
	}
}

// A long name is cut only when the list has no room for it.
func TestSessionColumnsFit(t *testing.T) {
	hs := newHarness(t, 200, 40)
	long, tree := "an-account-with-a-name-of-forty-letters1", "claude/a-branch-with-quite-a-long-name-of-its-own"
	hs.m.st.Sessions[0].Account = &long
	hs.m.st.Sessions[0].Labels = &SessionLabels{Session: map[string]string{"worktree": tree}}
	row := func(w int) string { return ansi.Strip(hs.m.sessionLine(&hs.m.st.Sessions[0], false, w)) }
	if r := row(180); !strings.Contains(r, long) || !strings.Contains(r, tree) {
		t.Fatalf("cut with room to spare: %q", r)
	}
	if r := row(80); !strings.Contains(r, long) {
		t.Fatalf("the account goes before the other columns: %q", r)
	}
	for w := 20; w <= 200; w++ {
		if r := row(w); width(r) != w {
			t.Fatalf("%d: a row of %d", w, width(r))
		}
	}
}

func TestCopies(t *testing.T) {
	hs := newHarness(t, 120, 40)
	hs.keys("y")
	hs.on(kPlaybook, "router").keys("y", "c", "y", "esc")
	hs.choose("Rename")
	hs.typed("2")
	hs.keys("enter", "y")
	want := []string{"cd '/home/me/DEV/app' && al --resume bfb2d221-403f-46da-8216-e39b2a71dae9", "cpb SHOW PLAYBOOK router", fixtureCreate,
		"cpb 'ALTER PLAYBOOK router RENAME TO router2'"}
	if !reflect.DeepEqual(hs.clip, want) {
		t.Fatalf("copied %q", hs.clip)
	}
}

func TestPollsOnlyWhileSessionsShow(t *testing.T) {
	hs := newHarness(t, 120, 40)
	for k, want := range map[string]bool{"1": true, "2": true, "3": true, "4": false, "5": false, "6": false} {
		hs.keys(k)
		if hs.m.polling() != want {
			t.Errorf("view %s: polling %v", k, !want)
		}
	}
	hs.keys("1")
	hs.m.loadLive() // under way
	if hs.m.polling() {
		t.Error("a second read while one runs")
	}
}

func TestFilter(t *testing.T) {
	hs := newHarness(t, 120, 40)
	hs.keys("2", "/")
	hs.send(tea.PasteMsg{Content: "rou"})
	hs.keys("enter")
	if its := hs.m.items(); len(its) != 1 || its[0].o.id != "router" {
		t.Fatalf("filtered: %v", its)
	}
	hs.keys("esc")
	if len(hs.m.items()) != 3 {
		t.Fatal("esc did not clear it")
	}
	// Backspace removes a whole character, not a byte.
	hs.keys("/")
	hs.send(tea.PasteMsg{Content: "ğü"})
	hs.keys("backspace")
	if hs.m.filter != "ğ" {
		t.Fatalf("after one backspace: %q", hs.m.filter)
	}
	hs.keys("backspace")
	if hs.m.filter != "" {
		t.Fatalf("after two: %q", hs.m.filter)
	}
	// Letters that are keys elsewhere are text here.
	hs.typed("q")
	if hs.quit || hs.m.filter != "q" {
		t.Fatalf("quit %v, filter %q", hs.quit, hs.m.filter)
	}
}

func TestReadError(t *testing.T) {
	r := fixture()
	r.out["SHOW PLAYBOOKS --json"] = "ERR:DEFAULTS cannot be read"
	hs := newHarnessIn(t, 80, 24, "/", r)
	hs.shows("cpb could not be read", "DEFAULTS cannot be read")
	hs.keys("enter", "n", "esc", "r")
	r.out["SHOW PLAYBOOKS --json"] = fixturePlaybooks
	hs.keys("r")
	hs.shows("release notes")
}

// Colour is on top of marks that say the same: without it (bubbletea takes
// it out under NO_COLOR) no state is lost. Until the terminal has said what
// its background is, the selection is reverse video; then it is a colour
// that reads on that background.
func TestColours(t *testing.T) {
	hs := newHarness(t, 100, 30)
	line := func() string {
		for _, l := range strings.Split(hs.m.render(), "\n") {
			if strings.Contains(l, "release notes") {
				return l
			}
		}
		return ""
	}
	if !strings.Contains(line(), "\x1b[1;7m") {
		t.Fatalf("no reverse video: %q", line())
	}
	hs.send(tea.BackgroundColorMsg{Color: newTheme(true, true).sel})
	if l := line(); strings.Contains(l, ";7m") || !strings.Contains(l, "48;2;41;50;61") {
		t.Fatalf("on dark: %q", l)
	}
	hs.send(tea.BackgroundColorMsg{Color: newTheme(false, true).sel})
	if l := line(); !strings.Contains(l, "48;2;223;232;240") {
		t.Fatalf("on light: %q", l)
	}
}

// The program view is render on the alternate screen.
func TestViewIsAltScreen(t *testing.T) {
	hs := newHarness(t, 100, 30)
	if v := hs.m.View(); !v.AltScreen || v.Content != hs.m.render() {
		t.Fatal("View is not render on the alternate screen")
	}
}

// partialRunner answers key with its fixture output and an error, as cpb
// does for a list that left out a playbook whose manifest cannot be read.
type partialRunner struct {
	*fakeRunner
	key, msg string
}

func (p partialRunner) Run(args ...string) ([]byte, error) {
	out, err := p.fakeRunner.Run(args...)
	if strings.Join(args, " ") == p.key {
		return out, errors.New(p.msg)
	}
	return out, err
}

// TestPartialRead: a read that left a playbook out keeps its rows, and a
// line of its own says which playbook was left out and why.
func TestPartialRead(t *testing.T) {
	r := partialRunner{fixture(), "SHOW PLAYBOOKS --json", "playbook \"bad\" is left out: unknown key \"bogus_key\" in /home/me/.claude-playbooks/bad/.playbook:2"}
	st, err := loadState(r)
	var p *PartialRead
	if !errors.As(err, &p) || len(st.Playbooks) != 3 || len(st.Envs) != 3 || len(st.Accounts) != 4 || len(st.Sessions) != 7 {
		t.Fatalf("%v: %d playbooks, %d envs, %d accounts, %d sessions", err, len(st.Playbooks), len(st.Envs), len(st.Accounts), len(st.Sessions))
	}
	m := New(Options{Runner: r, Now: func() time.Time { return now }})
	m.update(stateMsg{st, err})
	if v := m.render(); !strings.Contains(v, "release notes") || !strings.Contains(v, "playbook \"bad\" is left out") || strings.Contains(v, "cpb could not be read") {
		t.Fatal(v)
	}
	m.update(liveMsg{st.Sessions[:1], st.Usage, &PartialRead{Msg: "playbook \"late\" is left out"}})
	if len(m.st.Sessions) != 1 {
		t.Fatalf("a partial sessions read was dropped: %d", len(m.st.Sessions))
	}
	if v := m.render(); !strings.Contains(v, "playbook \"late\" is left out") {
		t.Fatalf("a poll that left a playbook out does not say so:\n%s", v)
	}
	m.update(liveMsg{st.Sessions, st.Usage, nil})
	if v := m.render(); strings.Contains(v, "is left out") {
		t.Fatalf("a clean poll kept the warning:\n%s", v)
	}
	m.err = "a read failed"
	m.update(liveMsg{st.Sessions, st.Usage, nil})
	if m.err != "a read failed" {
		t.Fatalf("a clean poll cleared another error: %q", m.err)
	}
}
