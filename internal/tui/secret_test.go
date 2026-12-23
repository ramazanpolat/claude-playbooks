package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/ramazanpolat/claude-playbooks/internal/manifest"
)

// Nothing secret reaches a screen. cpb's --json withholds values; if a
// value ever came with "redacted": true anyway, the TUI would still show
// it redacted. A canary in every place a value could sit must appear on no
// screen, at either size, and neither must an account's identity.
func TestNoSecretOnAnyScreen(t *testing.T) {
	const canary = "sk-tui-canary-000000000000"
	plant := func(in, key, after string) string {
		old := "{\"key\":\"" + key + "\"," + after
		if strings.Count(in, old) != 1 {
			t.Fatalf("the canary was not planted at %s", key)
		}
		return strings.Replace(in, old, "{\"key\":\""+key+"\",\"value\":\""+canary+"\",\"redacted\":true"+strings.TrimPrefix(strings.TrimPrefix(after, "\"redacted\":true"), "\"ref\":\"keychain:sentry\""), 1)
	}
	playbooks := plant(fixturePlaybooks, "OPENAI_API_KEY", "\"redacted\":true")
	playbooks = plant(playbooks, "Authorization", "\"ref\":\"keychain:sentry\"")
	explain := plant(fixtureExplain, "OPENAI_API_KEY", "\"redacted\":true")
	for _, size := range [][2]int{{80, 24}, {120, 60}} {
		for what, do := range everyScreen {
			r := fixture()
			r.out["SHOW PLAYBOOKS --json"] = playbooks
			r.out["EXPLAIN PLAYBOOK router --json"] = explain
			hs := newHarnessIn(t, size[0], size[1], "/home/me/DEV/app", r)
			hs.frames = func(v string) {
				if s := ansi.Strip(v); strings.Contains(s, "canary") || strings.Contains(s, "someone@") {
					t.Fatalf("%s at %v shows it:\n%s", what, size, s)
				}
			}
			do(hs)
		}
	}
	hs := newHarness(t, 120, 60)
	hs.on(kPlaybook, "router").keys("o")
	hs.shows("FROM 'keychain:proxy-token'", "(redacted, plaintext)")
}

// A secret the user types where it does not belong: not on any screen drawn
// on the way, not in the log, on the clipboard or in a command's arguments.
func TestTypedSecretIsNeverShown(t *testing.T) {
	const secret = "sk-ant-api03-Zq81xLw0"
	run := func(what string, do func(hs *harness)) *harness {
		hs := newHarness(t, 100, 40)
		hs.frames = func(v string) {
			// The prefix alone names no secret; what follows it does.
			if strings.Contains(ansi.Strip(v), "api03-Z") {
				t.Fatalf("%s shows it:\n%s", what, ansi.Strip(v))
			}
		}
		do(hs)
		for _, c := range hs.r.applies {
			if strings.Contains(c.args, secret) {
				t.Fatalf("%s: in the arguments: %s", what, c.args)
			}
		}
		for _, e := range hs.m.log {
			if strings.Contains(e.text, secret) {
				t.Fatalf("%s: in the log: %s", what, e.text)
			}
		}
		for _, c := range hs.clip {
			if strings.Contains(c, secret) {
				t.Fatalf("%s: on the clipboard: %s", what, c)
			}
		}
		return hs
	}
	hs := run("a variable's value", func(hs *harness) {
		hs.on(kEnv, "proxy").choose("Variables")
		hs.keys("enter")
		hs.typed("FOO")
		hs.keys("down", "down")
		hs.typed(secret)
		hs.keys("enter")
	})
	if len(hs.r.applies) != 0 {
		t.Fatalf("it went to cpb: %v", hs.r.applies)
	}
	hs.shows("Set it as a secret reference")
	run("a variable named as one", func(hs *harness) {
		hs.on(kEnv, "proxy").choose("Variables")
		hs.keys("enter")
		hs.typed("MY_API_KEY")
		hs.keys("down", "down")
		hs.typed("api03-Zq81")
		hs.shows("••••••••••")
	})
	hs = run("an account's reference", func(hs *harness) {
		hs.keys("3", "n")
		hs.typed("acct")
		hs.keys("down", "down", "down", "down")
		hs.send(tea.PasteMsg{Content: secret})
		hs.keys("enter")
	})
	if len(hs.r.applies) != 0 {
		t.Fatalf("it went to cpb: %v", hs.r.applies)
	}
	for _, stmt := range []string{
		"ALTER ENV proxy SET VAR MY_API_KEY='" + secret + "'",
		"ALTER ENV proxy SET VAR FOO=" + secret,
		"CREATE ACCOUNT x SET provider = 'anthropic', api_key = '" + secret + "'",
		"CREATE ACCOUNT x SET provider = 'anthropic', api_key FROM '" + secret + "'",
		"ALTER PLAYBOOK alpha SET VAR PROXY='http://me:" + secret + "@host'",
		"CREATE ACCOUNT x SET provider = 'anthropic', api_key= '" + secret + "'",
		"CREATE ACCOUNT x SET provider = 'anthropic', api_key ='" + secret + "'",
	} {
		hs = run(stmt, func(hs *harness) {
			hs.keys("4", ":")
			hs.clear()
			hs.typed(stmt)
			hs.keys("enter", "y", "enter")
		})
		if n := len(hs.r.applies); n != 2 || !strings.Contains(hs.r.applies[1].stmts, secret) {
			t.Fatalf("%s: not what was typed: %v", stmt, hs.r.applies)
		}
	}
}

// However cpb lets a value be spelled, a credential's name hides it: one
// with no known prefix, and with a space in it.
func TestMaskEverySpelling(t *testing.T) {
	for _, stmt := range []string{"CREATE ACCOUNT x SET provider = 'anthropic', @", "ALTER ENV x SET VAR @", "ALTER PLAYBOOK p SET VAR A=1, @", "SET a='x',@"} {
		for _, eq := range []string{"=", " = ", "= ", " =", "  =\t"} {
			for _, v := range []string{"canary", "'canary'", "\"canary\"", "'my canary'", "\"my canary\"", "'it''s canary'", "can'ary canary'", "'my canary", "canary,", "'my canary',"} {
				in := strings.Replace(stmt, "@", "api_key"+eq+v, 1)
				got := maskStatement(in + " RESET x")
				if strings.Contains(got, "ary") || strings.Contains(got, "my") {
					t.Errorf("%s\n got %s", in, got)
				}
				if utf8.RuneCountInString(got) != utf8.RuneCountInString(in+" RESET x") {
					t.Errorf("%s: masked to another length: %s", in, got)
				}
			}
		}
	}
	for _, in := range []string{"SET VAR 'API_KEY=my canary'", "SET VAR \"API_KEY\" = 'my canary'", "HEADER 'X-Any' 'my canary'", "HEADER 'X-Any' = 'my canary'", "HEADER X-Any='my canary'"} {
		if got := maskStatement(in); strings.Contains(got, "canary") {
			t.Errorf("%s\n got %s", in, got)
		}
	}
	const prose = "The playbook's login isn't used; account x's token is a reference"
	if got := maskText(prose); got != prose {
		t.Errorf("a sentence was masked: %s", got)
	}
	if got := maskText("it's API_KEY=canary and sk-ant-canary"); strings.Contains(got, "canary") {
		t.Errorf("a sentence shows it: %s", got)
	}
}

// SHOW CREATE has the identity label. The screen and the clipboard do not;
// the file e exports, which must make the same account, does.
func TestIdentityIsLeftOutOfStatements(t *testing.T) {
	const create = "CREATE OR REPLACE ACCOUNT home\n  SET provider = 'anthropic', claude_token FROM 'keychain:home', identity = 'it''s, someone@example.com'"
	for _, tail := range []string{";\n", ", description = 'x, identity = y';\n"} {
		r := fixture()
		r.out["SHOW CREATE ACCOUNT home --skip-secrets"] = create + tail
		dir := t.TempDir()
		hs := newHarnessIn(t, 120, 40, dir, r)
		hs.on(kAccount, "home").keys("c")
		hs.shows("claude_token FROM 'keychain:home'"+strings.TrimSpace(tail), "identity label is left out")
		hs.keys("y")
		if v := hs.view() + strings.Join(hs.clip, ""); len(hs.clip) != 1 || strings.Contains(v, "someone@") {
			t.Fatalf("shown or copied:\n%s", v)
		}
		hs.keys("esc", "e")
		if b, err := os.ReadFile(filepath.Join(dir, "home.cpb")); err != nil || !strings.Contains(string(b), "someone@") {
			t.Fatalf("the export: %v\n%s", err, b)
		}
	}
	if s := "CREATE OR REPLACE ACCOUNT a\n  SET description = 'my identity = x';\n"; withoutIdentity(s) != s {
		t.Errorf("changed: %s", withoutIdentity(s))
	}
}

// The TUI imports nothing of cpb's engine, so it has the rule for names
// again; it must be the same one.
func TestCredentialKeyIsCpbs(t *testing.T) {
	for _, k := range []string{"GITHUBTOKEN", "MY_secret", "MYSQL_PWD", "COMPASS_URL", "PATH", "AUTHOR", "SOME_AUTH", "API_KEY", "MY_APIKEY", "KEYBOARD",
		"PUBLIC_KEY", "PUB_KEYS", "PUBLIC_SECRET", "PASS", "GH_PAT", "X", "", "KEYS", "DB_PASSPHRASE", "CREDENTIALS_FILE"} {
		if got, want := credentialKey(k), manifest.LooksLikeSecretKey(k); got != want {
			t.Errorf("%s: %v, cpb says %v", k, got, want)
		}
	}
	for _, v := range []string{"", "8000", "-1", "true", "False", "1.5", "abc"} {
		if got, want := plainSetting(v), manifest.PlainSetting(v); got != want {
			t.Errorf("value %q: %v, cpb says %v", v, got, want)
		}
	}
}

func TestMaskStatement(t *testing.T) {
	for in, want := range map[string]string{
		"ALTER ENV x SET VAR A=1":                               "ALTER ENV x SET VAR A=1",
		"ALTER ENV x SET VAR API_KEY=abc":                       "ALTER ENV x SET VAR API_KEY=•••",
		"ALTER ENV x SET VAR API_KEY = 'a b'":                   "ALTER ENV x SET VAR API_KEY = •••••",
		"ALTER ENV x SET VAR API_KEY FROM 'keychain:k'":         "ALTER ENV x SET VAR API_KEY FROM 'keychain:k'",
		"ALTER ENV x SET VAR U='https://me:pw@host/'":           "ALTER ENV x SET VAR U='https://•••••@host/'",
		"ALTER ENV x SET VAR U='https://me:pw":                  "ALTER ENV x SET VAR U='https://•••••",
		"ALTER ENV x SET VAR U='http://localhost:4000/v1'":      "ALTER ENV x SET VAR U='http://localhost:4000/v1'",
		"ALTER PLAYBOOK p SET model = 'claude-opus-5-5'":        "ALTER PLAYBOOK p SET model = 'claude-opus-5-5'",
		"CREATE PLAYBOOK p FROM 'https://github.com/x/y'":       "CREATE PLAYBOOK p FROM 'https://github.com/x/y'",
		"ALTER ENV x SET VAR MAX_THINKING_TOKENS=1000":          "ALTER ENV x SET VAR MAX_THINKING_TOKENS=1000",
		"ALTER ENV x SET VAR KEYBOARD=us, SSH_PUBLIC_KEY='a b'": "ALTER ENV x SET VAR KEYBOARD=us, SSH_PUBLIC_KEY='a b'",
	} {
		got := maskStatement(in)
		if got != want {
			t.Errorf("%s\n got %s\nwant %s", in, got, want)
		}
		if utf8.RuneCountInString(got) != utf8.RuneCountInString(in) {
			t.Errorf("%s: masked to another length: %s", in, got)
		}
	}
}
