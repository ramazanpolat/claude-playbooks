package cmd

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ramazanpolat/claude-playbooks/internal/config"
	"github.com/ramazanpolat/claude-playbooks/internal/envset"
	"github.com/ramazanpolat/claude-playbooks/internal/grammar"
)

const newSecret = "CREATE SECRET '" + testRef + "'"

// atTerminal says a person is there: onPty's terminal is the step's, not
// the test's own standard input.
func atTerminal(t *testing.T) {
	t.Helper()
	saved := secretInteractive
	secretInteractive = func(*os.File) bool { return true }
	t.Cleanup(func() { secretInteractive = saved })
}

// runSecret runs a statement line and returns what it printed on standard
// output and its error's text.
func runSecret(t *testing.T, line string) (string, string) {
	t.Helper()
	var err error
	out := captureStdout(t, func() { err = runStatement([]string{line}) })
	if err != nil {
		return out, err.Error()
	}
	return out, ""
}

func TestCreateSecretStoresWhatIsTyped(t *testing.T) {
	store, log := storeHelper(t)
	atTerminal(t)
	typeIt, finish := onPty(t)
	typeIt("one\r", false) // two entries that differ, then the value twice
	typeIt("two\r", false)
	typeIt(testValue+"\r", false)
	typeIt(testValue+"\r", false)
	out, errText := runSecret(t, newSecret)
	shown := finish()
	if errText != "" {
		t.Fatal(errText)
	}
	if v, ok := storedValue(store); !ok || v != testValue {
		t.Fatalf("stored %q %v", v, ok)
	}
	if !strings.Contains(out, "the two entries differ") || !strings.Contains(out, "Stored "+testRef) {
		t.Fatalf("output: %s", out)
	}
	if strings.Contains(out+shown+readLog(t, log), testValue) {
		t.Fatal("the value was shown, or was in an argument")
	}
	// It resolves now, and the name is taken.
	if err := checkRefsWith(helperState{}, refClauses("TOKEN", testRef)); err != nil {
		t.Fatal(err)
	}
	if _, errText := runSecret(t, newSecret); !strings.Contains(errText, "stored already") {
		t.Fatalf("a taken name: %q", errText)
	}
	if out, errText := runSecret(t, "CREATE SECRET IF NOT EXISTS '"+testRef+"'"); errText != "" || !strings.Contains(out, "unchanged") {
		t.Fatalf("IF NOT EXISTS: %q %q", out, errText)
	}
}

func TestCreateSecretStopsWithNothingStored(t *testing.T) {
	for name, keys := range map[string]string{"empty answer": "\r", "^C": "\x03"} {
		t.Run(name, func(t *testing.T) {
			store, log := storeHelper(t)
			atTerminal(t)
			typeIt, finish := onPty(t)
			typeIt(keys, false)
			_, errText := runSecret(t, newSecret)
			finish()
			if !strings.Contains(errText, "not stored") {
				t.Fatalf("error: %q", errText)
			}
			if _, ok := storedValue(store); ok || strings.Contains(readLog(t, log), "--store") {
				t.Fatal("something was stored")
			}
		})
	}
}

// A helper that cannot answer is neither "stored" nor "not stored": the
// statement fails, IF NOT EXISTS or not, and asks nobody.
func TestCreateSecretNeedsAnAnswer(t *testing.T) {
	for _, code := range []string{"1", "5"} {
		for _, line := range []string{newSecret, "CREATE SECRET IF NOT EXISTS '" + testRef + "'", newSecret + " --dry-run"} {
			_, log := storeHelper(t)
			atTerminal(t)
			t.Setenv("CHECK_EXIT", code)
			t.Setenv("CHECK_SAYS", "the test store is locked")
			out, errText := runSecret(t, line)
			if !strings.Contains(errText, "could not say whether") || !strings.Contains(errText, "the test store is locked") || out != "" {
				t.Fatalf("exit %s, %s: %q %q", code, line, out, errText)
			}
			if strings.Contains(readLog(t, log), "--store") {
				t.Fatal("--store was called")
			}
		}
	}
}

func TestCreateSecretNameTakenMeanwhile(t *testing.T) {
	store, _ := storeHelper(t)
	atTerminal(t)
	t.Setenv("FAIL_STORE", "1")
	storeStepReading = func() {
		if err := os.WriteFile(filepath.Join(store, strings.NewReplacer(":", "_", "/", "_").Replace(testRef)), []byte("theirs"), 0o600); err != nil {
			t.Error(err)
		}
	}
	t.Cleanup(func() { storeStepReading = nil })
	typeIt, finish := onPty(t)
	typeIt(testValue+"\r", false)
	typeIt(testValue+"\r", false)
	_, errText := runSecret(t, newSecret)
	finish()
	if !strings.Contains(errText, "exists now, though there was none when cpb looked") || !strings.Contains(errText, "never replaced") {
		t.Fatalf("error: %q", errText)
	}
	if v, _ := storedValue(store); v != "theirs" {
		t.Fatalf("the other program's value is gone: %q", v)
	}
}

func TestCreateSecretOnlyAtAPersonsTerminal(t *testing.T) {
	_, log := storeHelper(t)
	_, errText := runSecret(t, newSecret) // the test's standard input is no terminal
	if !strings.Contains(errText, "not on a terminal") || !strings.Contains(errText, `cpb "CREATE SECRET '`+testRef+`'"`) {
		t.Fatalf("no terminal: %q", errText)
	}
	atTerminal(t)
	t.Setenv("CLAUDECODE", "1")
	if _, errText = runSecret(t, newSecret); !strings.Contains(errText, "inside an agent's session") {
		t.Fatalf("agent session: %q", errText)
	}
	// A dry run asks nothing, so it needs neither.
	if out, errText := runSecret(t, newSecret+" --dry-run"); errText != "" || !strings.Contains(out, "would be asked for") {
		t.Fatalf("dry run: %q %q", out, errText)
	}
	if strings.Contains(readLog(t, log), "--store") {
		t.Fatal("--store was called")
	}
}

// A store that cannot take a value now (a locked Keychain on a Mac reached
// over ssh) gives its reason, and no value is asked for.
func TestCreateSecretStoreNotReady(t *testing.T) {
	_, log := storeHelper(t)
	asDefaultHelper(t, log)
	atTerminal(t)
	t.Setenv("READY_EXIT", "5")
	_, finish := onPty(t)
	var out, errText string
	said := captureStderr(t, func() { out, errText = runSecret(t, "CREATE SECRET 'cpb:tok'") })
	finish()
	if !strings.Contains(errText, "cannot take a value now") || !strings.Contains(said, "locked and cannot ask for its password here") || strings.Contains(out, "Type the value") {
		t.Fatalf("%q %q %q", out, said, errText)
	}
	if strings.Contains(readLog(t, log), "--store") {
		t.Fatal("--store was called")
	}
}

func TestCreateSecretJSON(t *testing.T) {
	storeHelper(t)
	atTerminal(t)
	check := func(line string, stored bool) {
		t.Helper()
		out, errText := runSecret(t, line)
		var got map[string]any
		if errText != "" || json.Unmarshal([]byte(out), &got) != nil {
			t.Fatalf("%s: %q %q", line, out, errText)
		}
		if len(got) != 3 || got["reference"] != testRef || got["store"] != "helper" || got["stored"] != stored {
			t.Fatalf("%s: %v", line, got)
		}
	}
	check(newSecret+" --dry-run --json", false)
	typeIt, finish := onPty(t)
	typeIt(testValue+"\r", false)
	typeIt(testValue+"\r", false)
	check(newSecret+" --json", true)
	finish()
	check("CREATE SECRET IF NOT EXISTS '"+testRef+"' --json", true)
}

// No output repeats a word that may be the value, whatever the command
// line's shape.
func TestStatementRepeatsNoWordAfterAQuotedOne(t *testing.T) {
	err := runStatement([]string{newSecret, testValue})
	if err == nil || strings.Contains(err.Error(), testValue) {
		t.Fatalf("%v", err)
	}
	if err = runStatement([]string{"CREATE", "SECRET", testRef, testValue}); err == nil || strings.Contains(err.Error(), testValue) {
		t.Fatalf("%v", err)
	}
}

// The suggested command gives cpb the statement for the same reference when
// it is pasted into bash or zsh, for any reference the grammar takes.
func TestCreateSecretCommandPastes(t *testing.T) {
	refs := []string{"cpb:arena-key", "cpb:a.b_c-1", "op://Vault/My item/field", "keychain:it's", "x:$HOME", "x:`id`", `x:a\b"c`, "x:!!", "x:a;b --c", "x:é*?[a]", "x:'$(id)'!"}
	config.PlaybooksDir = ""
	t.Setenv(config.PlaybooksDirEnv, "")
	if got := createSecretCommand(refs[0]); got != `cpb "CREATE SECRET 'cpb:arena-key'"` {
		t.Fatal(got)
	}
	ran := 0
	for _, sh := range []string{"bash", "zsh"} {
		path, err := exec.LookPath(sh)
		if err != nil {
			continue
		}
		ran++
		for _, ref := range refs {
			line := createSecretCommand(ref)
			if strings.Contains(ref, "!") && strings.HasPrefix(line, `cpb "`) {
				t.Fatalf("%s: an interactive shell expands the ! in %s", ref, line)
			}
			out, err := exec.Command(path, "-c", "cpb() { printf '%s|%s' $# \"$1\"; }\n"+line).Output()
			if err != nil {
				t.Fatalf("%s: %s: %v", sh, line, err)
			}
			arg, ok := strings.CutPrefix(string(out), "1|")
			st, perr := grammar.ParseLine(arg)
			if !ok || perr != nil || st.Object != grammar.Secret || st.Name != ref {
				t.Fatalf("%s: %s gave %q (%v)", sh, line, out, perr)
			}
		}
	}
	if ran == 0 {
		t.Skip("neither bash nor zsh here")
	}
}

// A statement and a launch that meet a cpb: reference with no value name the
// command that stores it; a store that cannot answer never does.
func TestNotStoredNamesTheCommand(t *testing.T) {
	const want = `cpb "CREATE SECRET 'cpb:tok'"`
	_, log := storeHelper(t)
	if err := checkRefsWith(helperState{}, refClauses("TOKEN", "cpb:tok")); err == nil || !strings.Contains(err.Error(), "TOKEN: cpb:tok is not stored on this machine") || !strings.Contains(err.Error(), want) {
		t.Fatalf("statement: %v", err)
	}
	if err := checkRefsWith(helperState{}, refClauses("TOKEN", "cpb:sk-ant-api03-abcdefghijklmnop")); err == nil || strings.Contains(err.Error(), "CREATE SECRET") {
		t.Fatalf("a name CREATE SECRET refuses: %v", err)
	}
	if err := checkRefsWith(helperState{}, refClauses("TOKEN", "vault:tok")); err == nil || !strings.Contains(err.Error(), "could not resolve the reference for TOKEN") {
		t.Fatalf("another scheme: %v", err)
	}
	if err := checkRefsWith(helperState{set: true, h: &envset.Helper{Command: os.Getenv(envset.SecretHelperEnv), From: "setting"}}, refClauses("TOKEN", "cpb:tok")); err == nil || strings.Contains(err.Error(), "CREATE SECRET") {
		t.Fatalf("a helper this run sets: %v", err)
	}
	t.Setenv("CHECK_EXIT", "5")
	if err := checkRefsWith(helperState{}, refClauses("TOKEN", "cpb:tok")); err == nil || strings.Contains(err.Error(), "CREATE SECRET") {
		t.Fatalf("cannot answer: %v", err)
	}
	m := asDefaultHelper(t, log)
	launch := func() error {
		_, _, _, err := secretHelperExec(m, []string{"TOKEN=cpb:tok", "--", "true"}, os.Environ())
		return err
	}
	if err := launch(); err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("launch: %v", err)
	}
	m.unavailable = true
	if err := launch(); err == nil || strings.Contains(err.Error(), "CREATE SECRET") {
		t.Fatalf("launch, the store cannot answer: %v", err)
	}
}

// A misspelt statement is no question to repeat: a word of it may be the
// value. Plain words still get the hint.
func TestMisspeltCreateSecretIsNotRepeated(t *testing.T) {
	for _, line := range []string{
		"CREAT SECRET 'cpb:a' " + testValue,
		"SECRET 'cpb:a' " + testValue,
		"cpb CREATE SECRET 'cpb:a' " + testValue,
		"; CREATE SECRET 'cpb:a' " + testValue,
		"-- note\nCREATE SECRET 'cpb:a' " + testValue,
		"STORE 'cpb:a' " + testValue,
	} {
		if err := runStatement([]string{line}); err == nil || strings.Contains(err.Error(), testValue) {
			t.Errorf("%q: %v", line, err)
		}
	}
	if err := runStatement([]string{"which playbook uses glm"}); err == nil || !strings.Contains(err.Error(), "cpb ask 'which playbook uses glm'") {
		t.Fatalf("a question: %v", err)
	}
}

// A step cpb ask proposes may hold the value beside the reference: it is
// not shown, recorded or put in the JSON.
func TestAskShowsNoWordOfABadCreateSecret(t *testing.T) {
	for _, args := range [][]string{
		{"CREATE", "SECRET", "cpb:a", testValue},
		{"cpb", "CREATE", "SECRET", "cpb:a", "AS", testValue},
		{"CREATE SECRET 'cpb:a' " + testValue},
		{"CREATE", "SECRET", "cpb:<name>", testValue},
		{"CREATE", "OR", "REPLACE", "SECRET", testValue},
		{"; CREATE SECRET 'cpb:a' " + testValue},
		{";", "CREATE", "SECRET", "cpb:a", testValue},
		{";CREATE", "SECRET", "cpb:a", testValue},
		{"-- a note\nCREATE SECRET 'cpb:a' " + testValue},
		{"-- " + testValue + "\nCREATE SECRET 'cpb:a'"},
		{"CREATE -- one two three\nSECRET 'cpb:a' " + testValue},
		{"CREATE SECRET 'cpb:a' -- " + testValue},
		{"CREATE SECRET 'cpb:a';-- " + testValue},
		{"\ufeffCREATE SECRET 'cpb:a' " + testValue},
		{"SHOW PLAYBOOKS;CREATE SECRET 'cpb:a' " + testValue},
		{"--json", "CREATE", "SECRET", "cpb:a", testValue},
		{testValue, "CREATE", "SECRET", "cpb:a"},
		{"CREATE SECRET 'cpb:a " + testValue},
	} {
		p := &askPlan{Steps: []askStep{{Args: args}}}
		checkAskPlan(p, t.TempDir())
		var b strings.Builder
		printAskPlan(&b, p, "")
		j, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		if p.Steps[0].Status != stepRejected || strings.Contains(b.String()+string(j)+askRecordText(time.Now(), "", "id", "r", p), testValue) {
			t.Errorf("%q: %s %s", args, p.Steps[0].Status, b.String())
		}
	}
	p := &askPlan{Steps: []askStep{{Args: []string{"CREATE", "SECRET", "cpb:a"}}, {Args: []string{"CREATE", "SECRET", "cpb:<name>"}}}}
	checkAskPlan(p, t.TempDir())
	if s := p.Steps[0]; s.Status != stepOK || len(s.Guards) != 1 || s.Guards[0].Kind != guardCredential || !s.writes {
		t.Fatalf("a good step: %+v", s)
	}
	if s := p.Steps[1]; s.Status != stepPlaceholder || !strings.Contains(s.Command, "cpb:<name>") {
		t.Fatalf("a step to fill in: %+v", s)
	}
	for _, args := range [][]string{{"; CREATE SECRET 'cpb:a';"}, {"run", "p", "create a secret"}} {
		if createsSecret(args) && checkAskSecret(args) != nil {
			t.Errorf("%q is refused", args)
		}
	}
}

// The command names the registry in use, whose helper keeps the value.
func TestCreateSecretCommandNamesTheRegistry(t *testing.T) {
	saved := config.PlaybooksDir
	t.Cleanup(func() { config.PlaybooksDir = saved })
	const want = `cpb --playbooks-dir '/tmp/my books' "CREATE SECRET 'cpb:a'"`
	config.PlaybooksDir = "/tmp/my books"
	if got := createSecretCommand("cpb:a"); got != want {
		t.Fatal(got)
	}
	config.PlaybooksDir = ""
	t.Setenv(config.PlaybooksDirEnv, "/tmp/my books")
	if got := createSecretCommand("cpb:a"); got != want {
		t.Fatal(got)
	}
}
