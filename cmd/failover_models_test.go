package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ramazanpolat/claude-playbooks/internal/account"
	"github.com/ramazanpolat/claude-playbooks/internal/config"
	"github.com/ramazanpolat/claude-playbooks/internal/playbook"
)

// setModels states an account's models list: nil for none.
func setModels(t *testing.T, name string, models []string) {
	t.Helper()
	dir := account.Dir(config.ResolvePlaybooksDir())
	a, err := account.Must(dir, name)
	if err != nil {
		t.Fatal(err)
	}
	a.Models = models
	if err := account.Write(dir, a); err != nil {
		t.Fatal(err)
	}
}

// answerLine is a transcript line of an answer by model, written at at.
func answerLine(model string, at time.Time) string {
	return fmt.Sprintf(`{"type":"assistant","timestamp":%q,"message":{"model":%q}}`+"\n", rfc3339(at), model)
}

// A session moves only to an account whose models list holds its model, the
// model of its last real answer; it stays, and one line says why per account,
// when none does.
func TestFailoverMovesOnlyWhereTheModelIs(t *testing.T) {
	root := sandboxDefaultRoot(t)
	me := os.Getpid()
	meStart := procStartOf(me)
	if meStart == "" {
		t.Skip("no process start times here")
	}
	writePlaybook(t, root, "alpha", nil)
	pb, err := playbook.Find(root, "alpha")
	if err != nil || pb == nil {
		t.Fatal(err)
	}
	now := time.Now()
	const opus, sonnet = "claude-opus-5-5", "claude-sonnet-5-6"
	limit := fmt.Sprintf(`{"type":"assistant","timestamp":%q,"isApiErrorMessage":true,"error":"rate_limit","message":{"model":"<synthetic>"},"quotaLimits":{"status":"rejected","rateLimitType":"seven_day","resetsAt":%d}}`+"\n",
		rfc3339(now), now.Add(3*time.Hour).Unix())
	stopped := fmt.Sprintf(`{"type":"assistant","timestamp":%q,"isApiErrorMessage":true,"error":"model_not_found","message":{"model":"<synthetic>"}}`+"\n", rfc3339(now))
	blob := `{"type":"api-request-blob","data":"` + strings.Repeat("x", 2*transcriptTailBytes) + `"}` + "\n"
	before := now.Add(-2 * time.Hour) // before the launch

	for _, c := range []struct {
		name       string
		b, c       []string // the lists of acc-b and acc-c, nil for none
		machine    []string
		accounts   []string // DEFAULTS' failover_accounts; acc-b, acc-c when nil
		transcript string   // what comes before the limit; an opus answer when ""
		launch     []string // claude's arguments at the launch
		during     func()   // what changes once the launch runs
		to, model  string   // to "" when it stays
		why        []string // what the line holds then
	}{
		{name: "on both", b: []string{"claude-opus-*"}, c: []string{"claude-*"}, to: "acc-b", model: opus},
		{name: "on the second only", b: []string{"claude-sonnet-*", "claude-haiku-*"}, c: []string{"claude-sonnet-*", "claude-opus-*"}, to: "acc-c", model: opus},
		{name: "on none", b: []string{"claude-sonnet-*"}, c: []string{"claude-haiku-*"},
			why: []string{"the session's model, " + opus, "acc-b cannot use it", "acc-c cannot use it"}},
		{name: "not known", c: []string{"claude-sonnet-*"},
			why: []string{opus, "acc-b: which models it has is not known (ALTER ACCOUNT acc-b SET models = [", "acc-c cannot use it"}},
		{name: "not known is passed over, not taken", c: []string{"claude-opus-5-5"}, to: "acc-c", model: opus},
		{name: "an empty list is nothing usable, not no list", b: []string{}, accounts: []string{"acc-b"}, why: []string{"acc-b cannot use it"}},
		{name: "a pattern matches the whole id", b: []string{"opus", "claude-opus-5"}, accounts: []string{"acc-b"}, why: []string{"acc-b cannot use it"}},
		{name: "the model changed during the session", b: []string{"claude-opus-*"}, c: []string{"claude-sonnet-*"}, launch: []string{"--model", opus},
			transcript: answerLine(opus, now) + answerLine(sonnet, now), to: "acc-c", model: sonnet},
		{name: "the list changed after the launch", b: []string{"claude-opus-*"}, c: []string{"claude-opus-*"},
			during: func() { setModels(t, "acc-b", []string{"claude-sonnet-*"}) }, to: "acc-c", model: opus},
		{name: "Claude Code's own lines are no answers", b: []string{"*"},
			transcript: answerLine(opus, now) + answerLine("<synthetic>", now) + stopped + stopped, to: "acc-b", model: opus},
		{name: "an error line is no answer whatever model it names", b: []string{"claude-opus-*"},
			transcript: answerLine(opus, now) + strings.Replace(stopped, "<synthetic>", sonnet, 1), to: "acc-b", model: opus},
		{name: "a subagent's line is no answer of the session", b: []string{"claude-opus-*"},
			transcript: answerLine(opus, now) + strings.Replace(answerLine(sonnet, now), "{", `{"isSidechain":true,`, 1), to: "acc-b", model: opus},
		{name: "the last answer is far back", b: []string{"claude-opus-*"}, transcript: answerLine(opus, now) + blob, to: "acc-b", model: opus},
		{name: "a [1m] at the end is its plain id", b: []string{"claude-opus-*-5"}, transcript: "{}\n", launch: []string{"--model", opus + "[1m]"}, to: "acc-b", model: opus + "[1m]"},
		{name: "no answer yet: the launch's model", b: []string{"claude-sonnet-*"}, c: []string{"claude-opus-*"}, transcript: "{}\n",
			launch: []string{"--verbose", "--model=" + opus}, to: "acc-c", model: opus},
		{name: "answers from before the launch: its model first", b: []string{"claude-sonnet-*"}, c: []string{"claude-opus-*"}, transcript: answerLine(sonnet, before),
			launch: []string{"--resume", failSID, "--model", opus}, to: "acc-c", model: opus},
		{name: "answers from before the launch, which named none", b: []string{"claude-sonnet-*"}, transcript: answerLine(sonnet, before), to: "acc-b", model: sonnet},
		{name: "no answer and no model named", b: []string{"*"}, c: []string{"*"}, transcript: "{}\n", why: []string{"the session's model is not known"}},
		{name: "another kind that has it", accounts: []string{"router (any provider)"}, transcript: answerLine("glm-5.3", now), to: "router", model: "glm-5.3"},
		{name: "another kind that does not", accounts: []string{"router (any provider)"}, why: []string{"router cannot use it"}},
		{name: "the machine's own login", machine: []string{"claude-opus-*"}, accounts: []string{"machine"}, to: account.Machine, model: opus},
		{name: "the machine's own login without it", machine: []string{}, accounts: []string{"machine"}, why: []string{"machine cannot use it"}},
		{name: "the machine's own login, not known", accounts: []string{"machine"},
			why: []string{"machine: which models it has is not known (ALTER DEFAULTS SET machine_models = ["}},
	} {
		t.Run(c.name, func(t *testing.T) {
			fastFailover(t, 0, 30*time.Minute)
			tokenAccount(t, "acc-a", "a")
			tokenAccount(t, "acc-b", "b")
			tokenAccount(t, "acc-c", "c")
			putAccount(t, account.Account{Name: "router", Provider: account.Gateway, BaseURL: "http://localhost:4000/v1", Auth: account.Auth{Kind: account.None}, Models: []string{"glm-*"}})
			setModels(t, "acc-b", c.b)
			setModels(t, "acc-c", c.c)
			accounts := c.accounts
			if accounts == nil {
				accounts = []string{"acc-b", "acc-c"}
			}
			if err := writeFailoverDefaults(root, failoverDefaults{Failover: "on", Accounts: accounts, MachineModels: c.machine}); err != nil {
				t.Fatal(err)
			}
			var w *failoverWatch
			said := captureStderr(t, func() {
				w, err = failoverWatchFor(failoverWatchInput{pb: pb, configDir: pb.Path, wd: t.TempDir(), from: "acc-a", claudeArgs: c.launch})
			})
			if err != nil || w == nil {
				t.Fatalf("watch: %v %v", w, err)
			}
			// The launch says which listed accounts have no list.
			for name, list := range map[string][]string{"acc-b": c.b, "acc-c": c.c, "machine": c.machine} {
				listed := strings.Contains(strings.Join(accounts, " "), name)
				if got := strings.Contains(said, name); got != (listed && list == nil) {
					t.Errorf("at the launch, on %s: %q", name, said)
				}
			}
			if c.during != nil {
				c.during()
			}
			dir, transcript, _ := writeWatched(t, failSID, "interactive", "idle", me, meStart, now.Add(3*time.Hour), now, "seven_day", 1000)
			head := c.transcript
			if head == "" {
				head = answerLine(opus, now)
			}
			b, _ := os.ReadFile(transcript)
			var first struct {
				Cwd string `json:"cwd"`
			}
			if json.Unmarshal([]byte(strings.SplitN(string(b), "\n", 2)[0]), &first) != nil {
				t.Fatal("no folder")
			}
			q, _ := json.Marshal(first.Cwd)
			last := strings.Replace(limit, "{", `{"cwd":`+string(q)+",", 1)
			if err := os.WriteFile(transcript, []byte(head+last), 0o600); err != nil {
				t.Fatal(err)
			}
			w.configDir, w.canRunOn, w.fullAccounts, w.since = dir, nil, nil, now.Add(-time.Hour)

			got := w.check(me)
			if c.to != "" {
				if got == nil || got.sw.To != c.to || got.sw.model != c.model {
					t.Fatalf("got %+v, want %s on %s; %s", got, c.to, c.model, notes(w))
				}
				return
			}
			if got != nil {
				t.Fatalf("moved to %s with model %q", got.sw.To, got.sw.model)
			}
			if len(w.episode.notes) != 1 || strings.Contains(notes(w), "\n") {
				t.Fatalf("not one line: %q", w.episode.notes)
			}
			for _, s := range c.why {
				if !strings.Contains(notes(w), s) {
					t.Errorf("the line lacks %q: %s", s, notes(w))
				}
			}
		})
	}
}

// The property on every surface: set, shown, written back, planned, and an
// empty list kept apart from none.
func TestModelsProperty(t *testing.T) {
	root := sandboxDefaultRoot(t)
	tokenAccount(t, "acc-b", "b")
	setModels(t, "acc-b", nil)
	putAccount(t, account.Account{Name: "router", Provider: account.Gateway, BaseURL: "http://localhost:4000/v1", Auth: account.Auth{Kind: account.None}})
	writePlaybook(t, root, "alpha", nil)
	shown := func(stmt, field string) string {
		t.Helper()
		var v map[string]json.RawMessage
		if err := json.Unmarshal([]byte(mustStmt(t, stmt+" --json")), &v); err != nil {
			t.Fatal(err)
		}
		var b strings.Builder
		_ = json.NewEncoder(&b).Encode(v[field])
		return strings.TrimSpace(b.String())
	}
	mustStmt(t, "ALTER DEFAULTS SET failover = 'on', failover_accounts = ['router', 'machine']")
	if out := mustStmt(t, "EXPLAIN PLAYBOOK alpha"); !strings.Contains(out, "ALTER ACCOUNT router SET models = [") || !strings.Contains(out, "ALTER DEFAULTS SET machine_models = [") {
		t.Fatalf("EXPLAIN does not say which accounts have no list:\n%s", out)
	}
	for _, c := range []struct{ list, json, human string }{
		{"['claude-opus-*', 'claude-sonnet-*']", `["claude-opus-*","claude-sonnet-*"]`, "claude-opus-*, claude-sonnet-*"},
		{"[]", "[]", "none usable"},
	} {
		mustStmt(t, "ALTER ACCOUNT router SET models = "+c.list)
		mustStmt(t, "ALTER DEFAULTS SET machine_models = "+c.list)
		if got := shown("SHOW ACCOUNT router", "usable_models"); got != c.json {
			t.Errorf("SHOW ACCOUNT --json %s: %s", c.list, got)
		}
		if got := shown("SHOW DEFAULTS", "machine_models"); got != c.json {
			t.Errorf("SHOW DEFAULTS --json %s: %s", c.list, got)
		}
		for _, s := range []string{"SHOW ACCOUNT router", "SHOW DEFAULTS"} {
			if out := mustStmt(t, s); !strings.Contains(out, c.human) {
				t.Errorf("%s %s:\n%s", s, c.list, out)
			}
		}
		if out := mustStmt(t, "EXPLAIN PLAYBOOK alpha"); strings.Contains(out, "models = [") {
			t.Errorf("EXPLAIN names an account that has a list:\n%s", out)
		}
		// SHOW CREATE gives the same state back, from nothing.
		create := mustStmt(t, "SHOW CREATE ALL --skip-secrets")
		if !strings.Contains(create, "models = "+c.list) || !strings.Contains(create, "machine_models = "+c.list) {
			t.Fatalf("SHOW CREATE:\n%s", create)
		}
		mustStmt(t, "ALTER ACCOUNT router RESET models")
		mustStmt(t, "ALTER DEFAULTS RESET machine_models")
		if a, b := shown("SHOW ACCOUNT router", "usable_models"), shown("SHOW DEFAULTS", "machine_models"); a != "null" || b != "null" {
			t.Fatalf("RESET: %s %s", a, b)
		}
		file := writePlaybookFile(t, create)
		for _, want := range []string{"0 created, 2 changed", "0 created, 0 changed"} {
			plan, err := apply(t, file, "--dry-run")
			if err != nil || !strings.Contains(plan, want) {
				t.Fatalf("the plan (%s): %v\n%s", want, err, plan)
			}
			if out, err := apply(t, file); err != nil || !strings.Contains(out, want) {
				t.Fatalf("the run (%s): %v\n%s", want, err, out)
			}
		}
		if a, b := shown("SHOW ACCOUNT router", "usable_models"), shown("SHOW DEFAULTS", "machine_models"); a != c.json || b != c.json {
			t.Fatalf("applied: %s %s, want %s", a, b, c.json)
		}
	}
	// A dry run sees what its earlier statements leave: the same counts.
	twice := writePlaybookFile(t, "ALTER DEFAULTS SET machine_models = ['claude-haiku-*'];\nALTER DEFAULTS SET machine_models = ['claude-haiku-*'];\n"+
		"ALTER ACCOUNT router SET models = ['glm-*'];\nALTER ACCOUNT router SET models = ['glm-*'];\n")
	for _, args := range [][]string{{"--dry-run"}, nil} {
		if out, err := apply(t, twice, args...); err != nil || !strings.Contains(out, "2 changed, 2 unchanged") {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
	}
	for _, s := range []string{"ALTER ACCOUNT acc-b SET models = ['claude-opus-5-5[1m]']", "ALTER ACCOUNT acc-b SET models = ['two words']", "ALTER DEFAULTS SET machine_models = 'a?'", "ALTER ACCOUNT acc-b SET models = ''"} {
		if err := stmtErr(t, s); err == nil || !strings.Contains(err.Error(), "models") {
			t.Errorf("%s: %v", s, err)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(account.Dir(root), "acc-b.toml")); strings.Contains(string(b), "models") {
		t.Errorf("a refused list was stored:\n%s", b)
	}
}
