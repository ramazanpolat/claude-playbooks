package tui

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"flag"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

var update = flag.Bool("update", false, "rewrite testdata/*.golden")

var now = time.Date(2026, 9, 28, 12, 0, 0, 0, time.UTC)

// applyCall is one APPLY: its statements, which went on stdin, and its
// arguments, which are what a process list shows.
type applyCall struct{ stmts, args string }

func (c applyCall) dry() bool { return strings.Contains(c.args, "--dry-run") }

// fakeRunner answers cpb commands from canned outputs and records them.
type fakeRunner struct {
	mu      sync.Mutex
	out     map[string]string
	calls   []string
	applies []applyCall
	// plan answers a dry run, "" for a plain change; refuse fails the apply.
	plan   string
	notes  string
	refuse string
}

func (f *fakeRunner) Run(args ...string) ([]byte, error) {
	k := strings.Join(args, " ")
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, k)
	if v, ok := f.out[k]; ok {
		if strings.HasPrefix(v, "ERR:") {
			return nil, errors.New(strings.TrimPrefix(v, "ERR:"))
		}
		return []byte(v), nil
	}
	return nil, errors.New("fake: no answer for " + k)
}

func (f *fakeRunner) Apply(stmts string, args ...string) ([]byte, string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := applyCall{stmts, strings.Join(args, " ")}
	f.applies = append(f.applies, c)
	if !c.dry() {
		if f.refuse != "" {
			return nil, f.refuse, errors.New("exit status 1")
		}
		return nil, f.notes, nil
	}
	p := f.plan
	if p == "" {
		w := strings.Fields(strings.TrimSuffix(stmts, ";\n"))
		kind := map[string]string{"PLAYBOOK": "\"playbook\"", "ENV": "\"env\""}[w[1]]
		target := "null"
		if kind != "" {
			target = fmt.Sprintf("{\"kind\":%s,\"name\":%q}", kind, w[2])
		}
		p = planOf(w[0], w[1], target, "changed", "", "")
	}
	return []byte(p), f.notes, nil
}

// planOf is APPLY --dry-run --json for one statement.
func planOf(verb, object, target, verdict, actions, reason string) string {
	why := "null"
	if reason != "" {
		b, _ := json.Marshal(reason)
		why = string(b)
	}
	n := map[string]int{verdict: 1}
	return fmt.Sprintf("{\"schema\":1,\"ok\":%v,\"error\":null,\"statements\":[{\"index\":1,\"verb\":%q,\"object\":%q,\"target\":%s,\"statement\":\"%s %s\",\"verdict\":%q,\"reason\":%s,\"actions\":[%s]}],"+
		"\"summary\":{\"created\":%d,\"changed\":%d,\"unchanged\":%d,\"dropped\":%d}}", reason == "", verb, object, target, verb, object, verdict, why, actions,
		n["created"], n["changed"], n["unchanged"], n["dropped"])
}

// The fixture is what cpb's --json prints: a credential is already
// redacted (no value), a reference is a reference.
const fixturePlaybooks = `[
 {"name":"alpha","description":"Day-to-day work","version":"v1.2.0","path":"/home/me/.claude-playbooks/alpha","source":{"url":"https://github.com/example/work-playbook","branch":"v1.2.0","subdir":null},"linked":null,"launcher":"al","envs":[],"vars":[],"sandbox":{"always":false},"login":"shared","accounts":["work"],"account":"work","global_instructions":"excluded","failover":"inherited","marketplaces":[],"plugins":[],"agent":null,"mcp_servers":[],"tools":{"allow":["Bash(git:*)"],"deny":[]},"skills":[],"statusline":{"command":"$HOME/bin/my-status","refresh":10},"model":"claude-opus-5-5","model_picker":null},
 {"name":"router","description":null,"version":null,"path":"/home/me/.claude-playbooks/router","source":null,"linked":null,"launcher":"rt","envs":["proxy"],"vars":[{"key":"OPENAI_API_KEY","redacted":true,"plaintext":true},{"key":"MY_FLAG","value":"1"}],"sandbox":{"always":false},"login":"isolated","accounts":["gateway"],"account":"gateway","global_instructions":"excluded","failover":"off","marketplaces":[{"name":"team","source":{"source":"github","repo":"x/y"}}],"plugins":[{"id":"reviewer@team","enabled":true}],"agent":"reviewer:reviewer","mcp_servers":[{"name":"sentry","transport":"http","url":"https://mcp.sentry.dev/mcp","env":[],"headers":[{"key":"Authorization","ref":"keychain:sentry"}]}],"tools":{"allow":[],"deny":[]},"skills":[{"name":"notes","source":"/home/me/notes","branch":null,"subdir":null,"mode":"link"}],"statusline":{"command":null,"refresh":null},"model":"glm-5.3","model_picker":{"mode":"append","options":[{"model":"glm-5.3","label":"GLM","description":null,"behaves_as":null}]}},
 {"name":"writer","description":"Drafts and edits","version":"v0.3.0","path":"/home/me/.claude-playbooks/writer","source":null,"linked":null,"launcher":"wr","envs":[],"vars":[],"sandbox":{"always":false},"login":"shared","accounts":[],"account":"home","global_instructions":"inherited","failover":"inherited","marketplaces":[],"plugins":[],"agent":null,"mcp_servers":[],"tools":{"allow":[],"deny":[]},"skills":[],"statusline":{"command":null,"refresh":null},"model":null,"model_picker":null}
]`

const fixtureUsage = `[
 {"account":"home","accounts":["home"],"identity":null,"playbooks":["writer"],"live_sessions":3,"sessions_at_limit":0,"state":"reported","five_hour":{"used_percentage":41,"left_percentage":59,"resets_at":"2026-09-28T14:00:00.000Z","reset":false},"seven_day":{"used_percentage":72,"left_percentage":28,"resets_at":"2026-10-01T12:00:00.000Z","reset":false},"spend_limit":null,"seen_at":"2026-09-28T11:59:00.000Z","seen_by":null},
 {"account":"spare","accounts":["spare"],"identity":null,"playbooks":[],"live_sessions":0,"sessions_at_limit":0,"state":"not_seen","five_hour":null,"seven_day":null,"spend_limit":null,"seen_at":null,"seen_by":null},
 {"account":"work","accounts":["work"],"identity":null,"playbooks":["alpha"],"live_sessions":3,"sessions_at_limit":1,"state":"reported","five_hour":{"used_percentage":26,"left_percentage":74,"resets_at":"2026-09-28T13:20:00.000Z","reset":false},"seven_day":{"used_percentage":100,"left_percentage":0,"resets_at":"2026-10-01T12:00:00.000Z","reset":false},"spend_limit":null,"seen_at":"2026-09-28T11:58:00.000Z","seen_by":{"session_id":"bfb2d226-403f-46da-8216-e39b2a71dae9","playbook":"alpha"}},
 {"account":"gateway","accounts":["gateway"],"identity":null,"playbooks":["router"],"live_sessions":1,"sessions_at_limit":0,"state":"not_reported","five_hour":null,"seven_day":null,"spend_limit":null,"seen_at":null,"seen_by":null}
]`

const fixtureAccounts = `[
 {"name":"gateway","description":"Local gateway","provider":"gateway","base_url":"http://localhost:4000","auth":"auth_token","auth_ref":"keychain:gateway","auth_plaintext":false,"identity":null,"access":"listed","models":{"model":"glm-5.3"},"used_by":["router"],"default":false},
 {"name":"home","description":null,"provider":"anthropic","base_url":null,"auth":"claude_token","auth_ref":"keychain:home","auth_plaintext":false,"identity":"someone@example.com","access":"any","models":{},"used_by":[],"default":true},
 {"name":"spare","description":null,"provider":"anthropic","base_url":null,"auth":"claude_token","auth_ref":"keychain:spare","auth_plaintext":false,"identity":null,"access":"any","models":{},"used_by":[],"default":false},
 {"name":"work","description":"Paid by work","provider":"anthropic","base_url":null,"auth":"claude_token","auth_ref":"keychain:work","auth_plaintext":false,"identity":null,"access":"any","models":{},"used_by":["alpha"],"default":false}
]`

const weekLimit = `{"window":"seven_day","resets_at":"2026-10-01T12:00:00.000Z"}`

func fixtureSession(id, pb, launcher, account, name, cwd, status, active, model, tty, limit, accountLimit string) string {
	q := func(s string) string {
		if s == "" {
			return "null"
		}
		b, _ := json.Marshal(s)
		return string(b)
	}
	or := func(s string) string {
		if s == "" {
			return "null"
		}
		return s
	}
	full := id + "-403f-46da-8216-e39b2a71dae9"
	return fmt.Sprintf(`{"playbook":%q,"config_dir":"/home/me/.claude-playbooks/%s","pid":%d,"session_id":%q,"cwd":%q,"kind":"interactive","status":%q,"name":%s,"claude_version":"2.1.283","started_at":"2026-09-26T03:00:00.000Z","last_active":%q,"model":%s,"launcher":%q,"resume":%q,"tty":%s,"account":%s,"at_limit":%s,"account_at_limit":%s}`,
		pb, pb, 40000+int(id[7]), full, cwd, status, q(name), active, q(model), launcher, "cd '"+cwd+"' && "+launcher+" --resume "+full, q(tty), q(account), or(limit), or(accountLimit))
}

// with is a session row with more fields.
func with(row, fields string) string { return strings.TrimSuffix(row, "}") + "," + fields + "}" }

var fixtureSessions = "[" + strings.Join([]string{
	fixtureSession("bfb2d221", "alpha", "al", "work", "release notes", "/home/me/DEV/app", "idle", "2026-09-28T11:20:06.000Z", "claude-opus-5-5", "ttys039", weekLimit, weekLimit),
	with(fixtureSession("bfb2d222", "alpha", "al", "work", "fix the login test", "/home/me/DEV/app", "idle", "2026-09-28T09:00:00.000Z", "claude-opus-5-5", "ttys041", "", weekLimit),
		`"worktree":{"path":"/home/me/DEV/trees/login-test","branch":"fix/login-test"}`),
	fixtureSession("bfb2d223", "alpha", "al", "work", "", "/home/me/DEV/site", "idle", "2026-09-26T12:00:00.000Z", "claude-opus-5-5", "ttys042", "", weekLimit),
	with(fixtureSession("01e9cca4", "router", "rt", "gateway", "translate the guide", "/home/me/DEV/docs", "busy", "2026-09-28T11:59:40.000Z", "glm-5.3", "", "", ""),
		`"labels":{"session":{"worktree":"guide-tr"}},"worktree":null`),
	fixtureSession("77aa0005", "writer", "wr", "home", "chapter two", "/home/me/book", "busy", "2026-09-28T11:59:06.000Z", "claude-sonnet-5-6", "ttys050", "", ""),
	fixtureSession("77aa0006", "writer", "wr", "home", "outline", "/home/me/book", "idle", "2026-09-28T11:32:00.000Z", "claude-sonnet-5-6", "ttys051", "", ""),
	fixtureSession("77aa0007", "writer", "wr", "home", "letters", "/home/me/letters", "idle", "2026-09-25T11:32:00.000Z", "claude-sonnet-5-6", "ttys052", "", ""),
}, ",\n") + "]"

const fixtureEnvs = `[
 {"name":"base","description":"","vars":[{"key":"X","value":"1"}],"used_by":[],"default":true},
 {"name":"proxy","description":"LLM proxy","vars":[{"key":"ANTHROPIC_BASE_URL","value":"http://localhost:8080/v1"},{"key":"ANTHROPIC_AUTH_TOKEN","ref":"keychain:proxy-token"}],"used_by":["router"],"default":false},
 {"name":"tools","description":"Paths of the tools","vars":[{"key":"EDITOR","value":"vim"}],"used_by":[],"default":false}
]`

const fixtureDefaults = `{"envs":["base"],"secret_helper":"cpb-secret-file","secret_helper_from":"setting","account":"home","failover":"off","failover_accounts":[]}`

const fixtureExplain = `{"playbook":"router","vars":[{"key":"X","value":"1","layer":{"kind":"defaults","name":"base"}},{"key":"ANTHROPIC_BASE_URL","value":"http://localhost:8080/v1","layer":{"kind":"env","name":"proxy"}},{"key":"ANTHROPIC_AUTH_TOKEN","ref":"keychain:proxy-token","layer":{"kind":"env","name":"proxy"}},{"key":"OPENAI_API_KEY","redacted":true,"plaintext":true,"layer":{"kind":"playbook"}},{"key":"MY_FLAG","value":"1","layer":{"kind":"playbook"}}],"secret_helper":null}`

const fixtureCreate = "-- playbook.cpb, from: cpb SHOW CREATE PLAYBOOK router --skip-secrets\nCREATE PLAYBOOK IF NOT EXISTS router SET launcher = 'rt';\nALTER PLAYBOOK router USE ENV proxy SET VAR MY_FLAG=1;\n-- OPENAI_API_KEY: a credential literal, skipped (--skip-secrets)\n"

func fixture() *fakeRunner {
	return &fakeRunner{out: map[string]string{
		"SHOW PLAYBOOKS --json":                      fixturePlaybooks,
		"SHOW SESSIONS --json":                       fixtureSessions,
		"SHOW USAGE --json":                          fixtureUsage,
		"SHOW ACCOUNTS --json":                       fixtureAccounts,
		"SHOW ENVS --json":                           fixtureEnvs,
		"SHOW DEFAULTS --json":                       fixtureDefaults,
		"EXPLAIN PLAYBOOK router --json":             fixtureExplain,
		"EXPLAIN PLAYBOOK alpha --json":              "{\"playbook\":\"alpha\",\"vars\":[],\"secret_helper\":null}",
		"SHOW CREATE PLAYBOOK router --skip-secrets": fixtureCreate,
		"SHOW CREATE ENV proxy --skip-secrets":       "CREATE ENV IF NOT EXISTS proxy SET ANTHROPIC_AUTH_TOKEN FROM 'keychain:proxy-token';\n",
		"SHOW CREATE PLAYBOOK alpha --skip-secrets":  "CREATE PLAYBOOK IF NOT EXISTS alpha SET launcher = 'al';\n",
	}}
}

type harness struct {
	t    *testing.T
	m    *Model
	r    *fakeRunner
	clip []string
	quit bool
	// hold keeps apply answers back, to look at a screen while one runs.
	hold bool
	held []Msg
	// frames, when set, gets every screen drawn on the way.
	frames func(string)
}

func newHarness(t *testing.T, w, h int) *harness {
	return newHarnessIn(t, w, h, "/home/me/DEV/app", fixture())
}

func newHarnessIn(t *testing.T, w, h int, cwd string, r *fakeRunner) *harness {
	t.Helper()
	hs := &harness{t: t, r: r}
	hs.m = New(Options{Runner: r, Now: func() time.Time { return now }, Home: "/home/me", Cwd: cwd, Poll: time.Nanosecond,
		Clipboard: func(s string) error { hs.clip = append(hs.clip, s); return nil }})
	hs.send(tea.WindowSizeMsg{Width: w, Height: h})
	hs.run(hs.m.loadAll())
	return hs
}

// send delivers msg, then runs the command it returns, once, unless it is a
// timer (the harness never waits).
func (hs *harness) send(msg Msg) {
	hs.run(hs.m.update(msg))
	if hs.frames != nil {
		hs.frames(hs.m.render())
	}
}

func (hs *harness) run(cmd Cmd) {
	if cmd == nil {
		return
	}
	msg := cmd()
	switch msg := msg.(type) {
	case tea.BatchMsg:
		for _, c := range msg {
			hs.run(c)
		}
		return
	case tea.QuitMsg:
		hs.quit = true
		return
	case nil, tickMsg:
		return
	case applyMsg:
		if hs.hold {
			hs.held = append(hs.held, msg)
			return
		}
	}
	// tea's own messages (SetClipboard) are the program's business.
	if strings.HasPrefix(reflect.TypeOf(msg).String(), "tea.") {
		return
	}
	hs.send(msg)
}

// keyMsg is the key bubbletea delivers for a name or a character.
func keyMsg(k string) tea.KeyPressMsg {
	codes := map[string]rune{"enter": tea.KeyEnter, "esc": tea.KeyEscape, "right": tea.KeyRight, "left": tea.KeyLeft, "down": tea.KeyDown,
		"up": tea.KeyUp, "backspace": tea.KeyBackspace, "tab": tea.KeyTab, "end": tea.KeyEnd, "home": tea.KeyHome, "pgdown": tea.KeyPgDown}
	if c, ok := codes[k]; ok {
		return tea.KeyPressMsg{Code: c}
	}
	if k == "space" {
		return tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
	}
	if c, ok := strings.CutPrefix(k, "ctrl+"); ok {
		return tea.KeyPressMsg{Code: rune(c[0]), Mod: tea.ModCtrl}
	}
	r := []rune(k)[0]
	return tea.KeyPressMsg{Code: r, Text: k}
}

func (hs *harness) keys(ks ...string) {
	for _, k := range ks {
		hs.send(keyMsg(k))
	}
}

// typed types a string, a key a character.
func (hs *harness) typed(s string) {
	for _, r := range s {
		if r == ' ' {
			hs.keys("space")
		} else {
			hs.keys(string(r))
		}
	}
}

// choose opens the menu of what is selected and takes the entry named.
func (hs *harness) choose(label string) {
	hs.t.Helper()
	hs.keys("enter")
	hs.pick(label)
}

func (hs *harness) pick(label string) {
	hs.t.Helper()
	s, ok := hs.m.flow.top().(*menu)
	if !ok {
		hs.t.Fatalf("no menu:\n%s", hs.view())
	}
	for i, a := range s.as {
		if a.label == label {
			s.at = i
			hs.keys("enter")
			return
		}
	}
	hs.t.Fatalf("no %q in the menu:\n%s", label, hs.view())
}

// on selects an object.
func (hs *harness) on(k kind, id string) *harness {
	hs.m.reveal(obj{k, id})
	if got := hs.m.current(); got != (obj{k, id}) {
		hs.t.Fatalf("on %v, want %s", got, id)
	}
	return hs
}

// view is the screen without its colours; goldens are of this.
func (hs *harness) view() string {
	l := strings.Split(ansi.Strip(hs.m.render()), "\n")
	for i := range l {
		l[i] = strings.TrimRight(l[i], " ")
	}
	return strings.Join(l, "\n") + "\n"
}

func (hs *harness) shows(want ...string) {
	hs.t.Helper()
	v := hs.view()
	for _, w := range want {
		if !strings.Contains(v, w) {
			hs.t.Fatalf("not on the screen: %q\n%s", w, v)
		}
	}
}

// fits fails when the screen is not exactly the terminal's size.
func (hs *harness) fits(what string) {
	hs.t.Helper()
	l := strings.Split(hs.m.render(), "\n")
	if len(l) != hs.m.h {
		hs.t.Fatalf("%s: %d lines on a screen of %d:\n%s", what, len(l), hs.m.h, hs.view())
	}
	for _, x := range l {
		if w := width(x); w > hs.m.w {
			hs.t.Fatalf("%s: a line of %d cells on a screen of %d: %q", what, w, hs.m.w, ansi.Strip(x))
		}
	}
}

func golden(t *testing.T, name, got string) {
	t.Helper()
	p := filepath.Join("testdata", name+".golden")
	if *update {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("%v (run go test -update)", err)
	}
	if string(want) != got {
		t.Errorf("%s differs:\n--- got\n%s\n--- want\n%s", name, got, want)
	}
}
