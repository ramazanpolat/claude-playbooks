package cmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/ramazanpolat/claude-playbooks/internal/account"
	"github.com/ramazanpolat/claude-playbooks/internal/config"
	"github.com/ramazanpolat/claude-playbooks/internal/manifest"
)

const gatewayAccount = "CREATE ACCOUNT open SET provider = 'gateway', base_url = 'http://127.0.0.1:9/v1', auth = 'none', " +
	"model = 'deep-v4', opus_model = 'kimi-k3', sonnet_model = 'deep-v4', haiku_model = 'deep-flash'"

const openRows = "ALTER ACCOUNT open ADD MODEL 'kimi-k3' LABEL 'Kimi K3' DESCRIPTION 'Open weights, long context' " +
	"ADD MODEL 'deep-v4' LABEL 'DeepSeek V4' BEHAVES AS 'claude-sonnet-5-5' ADD MODEL 'glm-5.3'"

// ALTER ACCOUNT ADD MODEL / DROP MODEL keep the rows in the account file,
// keyed by model id as a playbook's are; SET model_picker.mode keeps 'only'
// and nothing for 'append'; SHOW ACCOUNT, its --json and SHOW CREATE say
// them back, and SHOW CREATE's statement states the same account again.
func TestAccountModelRows(t *testing.T) {
	root := sandboxRoot(t, "pbs")
	if _, err := quotedStmt(t, gatewayAccount); err != nil {
		t.Fatal(err)
	}
	out, err := quotedStmt(t, openRows)
	if err != nil || !strings.Contains(out, "Altered ACCOUNT open") || !strings.Contains(out, "model row  glm-5.3") {
		t.Fatalf("ADD MODEL: %v\n%s", err, out)
	}
	if out, err := quotedStmt(t, openRows); err != nil || !strings.Contains(out, "ACCOUNT open unchanged") {
		t.Fatalf("a repeat changed something: %v\n%s", err, out)
	}
	// In place: only the field stated changes, and the row keeps its place.
	if _, err := quotedStmt(t, "ALTER ACCOUNT open ADD MODEL 'kimi-k3' DESCRIPTION 'The flagship'"); err != nil {
		t.Fatal(err)
	}
	a := readAccount(t, root, "open")
	if len(a.Picker.Options) != 3 || a.Picker.Options[0].Model != "kimi-k3" || *a.Picker.Options[0].Label != "Kimi K3" ||
		*a.Picker.Options[0].Description != "The flagship" || a.Picker.Options[2].Label != nil || *a.Picker.Options[1].BehavesAs != "claude-sonnet-5-5" {
		t.Fatalf("rows: %+v", a.Picker.Options)
	}
	info, err := os.Stat(filepath.Join(account.Dir(root), "open.toml"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("the account file: %v %v", info, err)
	}

	// The mode: 'only' is kept, 'append' is the default and kept as nothing.
	if _, err := quotedStmt(t, "ALTER ACCOUNT open SET model_picker.mode = 'only'"); err != nil {
		t.Fatal(err)
	}
	if a := readAccount(t, root, "open"); a.Picker.Mode != account.PickerOnly {
		t.Fatalf("mode: %q", a.Picker.Mode)
	}
	human := mustStmt(t, "SHOW ACCOUNT open")
	if strings.Contains(human, "deep-flash (") {
		t.Fatalf("a slot with no row got a label:\n%s", human)
	}
	for _, want := range []string{"opus_model = kimi-k3 (Kimi K3)", "sonnet_model = deep-v4 (DeepSeek V4)", "haiku_model = deep-flash",
		"Model picker", "only: kimi-k3 (Kimi K3), deep-v4 (DeepSeek V4), glm-5.3"} {
		if !strings.Contains(human, want) {
			t.Fatalf("SHOW ACCOUNT lacks %q:\n%s", want, human)
		}
	}
	var v struct {
		ModelPicker *struct {
			Mode    string `json:"mode"`
			Options []struct {
				Model     string  `json:"model"`
				Label     *string `json:"label"`
				BehavesAs *string `json:"behaves_as"`
			} `json:"options"`
		} `json:"model_picker"`
	}
	if err := json.Unmarshal([]byte(mustStmt(t, "SHOW ACCOUNT open --json")), &v); err != nil || v.ModelPicker == nil || v.ModelPicker.Mode != "only" ||
		len(v.ModelPicker.Options) != 3 || v.ModelPicker.Options[2].Label != nil || *v.ModelPicker.Options[1].BehavesAs != "claude-sonnet-5-5" {
		t.Fatalf("SHOW ACCOUNT --json: %v %+v", err, v.ModelPicker)
	}

	// SHOW CREATE states it whole, and running that statement changes
	// nothing.
	dump := mustStmt(t, "SHOW CREATE ACCOUNT open")
	for _, want := range []string{"model_picker.mode = 'only'", "ADD MODEL 'kimi-k3' LABEL 'Kimi K3' DESCRIPTION 'The flagship'",
		"ADD MODEL 'deep-v4' LABEL 'DeepSeek V4' BEHAVES AS 'claude-sonnet-5-5'", "ADD MODEL 'glm-5.3'"} {
		if !strings.Contains(dump, want) {
			t.Fatalf("SHOW CREATE ACCOUNT lacks %q:\n%s", want, dump)
		}
	}
	before := readAccount(t, root, "open")
	f := writePlaybookFile(t, dump+"\n")
	if out, err := apply(t, f); err != nil {
		t.Fatalf("APPLY of SHOW CREATE: %v\n%s", err, out)
	}
	if after := readAccount(t, root, "open"); !reflect.DeepEqual(before, after) {
		t.Fatalf("SHOW CREATE did not state the same account:\n%+v\n%+v", before, after)
	}

	if _, err := quotedStmt(t, "ALTER ACCOUNT open SET model_picker.mode = 'append'"); err != nil {
		t.Fatal(err)
	}
	if a := readAccount(t, root, "open"); a.Picker.Mode != "" {
		t.Fatalf("append kept as %q", a.Picker.Mode)
	}
	if dump := mustStmt(t, "SHOW CREATE ACCOUNT open"); strings.Contains(dump, "model_picker.mode") {
		t.Fatalf("SHOW CREATE wrote the default mode:\n%s", dump)
	}

	// DROP of a row that is not there is refused; the last DROP leaves no
	// picker.
	if _, err := quotedStmt(t, "ALTER ACCOUNT open DROP MODEL 'gone'"); err == nil || !strings.Contains(err.Error(), "the account has no model row for it") {
		t.Fatalf("DROP of a row that is not there: %v", err)
	}
	if _, err := quotedStmt(t, "ALTER ACCOUNT open DROP MODEL 'kimi-k3' DROP MODEL 'deep-v4' DROP MODEL 'glm-5.3'"); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(filepath.Join(account.Dir(root), "open.toml")); strings.Contains(string(data), "model_picker") {
		t.Fatalf("the last DROP left the picker:\n%s", data)
	}
	if human := mustStmt(t, "SHOW ACCOUNT open"); !strings.Contains(human, "Model picker") || strings.Contains(human, "kimi-k3 (") {
		t.Fatalf("SHOW ACCOUNT with no rows:\n%s", human)
	}

	// CREATE states the rows with the account; CREATE OR REPLACE replaces
	// them whole.
	if _, err := quotedStmt(t, "CREATE ACCOUNT fresh SET provider = 'gateway', base_url = 'http://127.0.0.1:9/v1', auth = 'none' ADD MODEL 'a' LABEL 'A' ADD MODEL 'b'"); err != nil {
		t.Fatal(err)
	}
	if a := readAccount(t, root, "fresh"); len(a.Picker.Options) != 2 {
		t.Fatalf("CREATE with rows: %+v", a.Picker)
	}
	if _, err := quotedStmt(t, "CREATE OR REPLACE ACCOUNT fresh SET provider = 'gateway', base_url = 'http://127.0.0.1:9/v1', auth = 'none' ADD MODEL 'c'"); err != nil {
		t.Fatal(err)
	}
	if a := readAccount(t, root, "fresh"); len(a.Picker.Options) != 1 || a.Picker.Options[0].Model != "c" {
		t.Fatalf("CREATE OR REPLACE kept old rows: %+v", a.Picker)
	}
	// A dry run writes nothing.
	f = writePlaybookFile(t, "ALTER ACCOUNT fresh ADD MODEL 'd';\n")
	if _, err := apply(t, f, "--dry-run"); err != nil {
		t.Fatal(err)
	}
	if a := readAccount(t, root, "fresh"); len(a.Picker.Options) != 1 {
		t.Fatalf("a dry run wrote a row: %+v", a.Picker)
	}
}

// A launch on an account offers its rows after the playbook's own, a model
// id once; a playbook's mode 'only' keeps them (they are the route's
// models); the account's mode decides only when the playbook states none;
// a slot whose model has a labelled row is named by it; --account picks the
// rows of the account it names.
func TestLaunchOffersAccountModelRows(t *testing.T) {
	root := sandboxRoot(t, "pbs")
	writePlaybook(t, root, "plain", &manifest.Manifest{IsolatedLogin: true})
	writePlaybook(t, root, "own", &manifest.Manifest{IsolatedLogin: true})
	if err := os.WriteFile(filepath.Join(root, "own", "settings.json"),
		[]byte(`{"modelPicker": {"options": [{"model": "glm-5.3", "label": "Mine"}, {"model": "my-row"}]}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	writePlaybook(t, root, "only", &manifest.Manifest{IsolatedLogin: true})
	if err := os.WriteFile(filepath.Join(root, "only", "settings.json"),
		[]byte(`{"modelPicker": {"options": [{"model": "my-row"}], "replaceBuiltInOptions": true}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	writePlaybook(t, root, "append", &manifest.Manifest{IsolatedLogin: true})
	if err := os.WriteFile(filepath.Join(root, "append", "settings.json"),
		[]byte(`{"modelPicker": {"replaceBuiltInOptions": false}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	claudeLog := stubClaude(t)
	if _, err := quotedStmt(t, gatewayAccount); err != nil {
		t.Fatal(err)
	}
	if _, err := quotedStmt(t, openRows); err != nil {
		t.Fatal(err)
	}
	// An account with no rows changes nothing.
	putAccount(t, account.Account{Name: "bare", Provider: account.Gateway, BaseURL: "http://127.0.0.1:9/v1", Auth: account.Auth{Kind: account.None}, OpusModel: "kimi-k3"})
	if err := runRun(nil, []string{"--account", "bare", "plain", "--version"}); err != nil {
		t.Fatal(err)
	}
	env, args := stubLaunch(t, claudeLog)
	if strings.Contains(args, "--settings") || env["ANTHROPIC_DEFAULT_OPUS_MODEL_NAME"] != "" {
		t.Fatalf("an account with no rows changed the launch: %s %q", args, env["ANTHROPIC_DEFAULT_OPUS_MODEL_NAME"])
	}

	all := []string{"kimi-k3", "deep-v4", "glm-5.3"}
	for _, tc := range []struct {
		pb   string
		want []string
		only any // replaceBuiltInOptions in the picker passed; nil for absent
	}{
		{"plain", all, nil},
		{"own", []string{"glm-5.3", "my-row", "kimi-k3", "deep-v4"}, nil},
		{"only", []string{"my-row", "kimi-k3", "deep-v4", "glm-5.3"}, true},
	} {
		if err := runRun(nil, []string{"--account", "open", tc.pb, "--version"}); err != nil {
			t.Fatalf("%s: %v", tc.pb, err)
		}
		s := launchSettingsArg(t, claudeLog)
		if got := pickerModels(t, s); !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("%s: picker %v, want %v", tc.pb, got, tc.want)
		}
		mp := s["modelPicker"].(map[string]any)
		if mp["replaceBuiltInOptions"] != tc.only {
			t.Fatalf("%s: mode %v", tc.pb, mp["replaceBuiltInOptions"])
		}
		// The playbook's own row wins a duplicate.
		if tc.pb == "own" && mp["options"].([]any)[0].(map[string]any)["label"] != "Mine" {
			t.Fatalf("own: the duplicate kept the account's row: %v", mp)
		}
		if tc.pb == "plain" {
			row := mp["options"].([]any)[1].(map[string]any)
			if row["label"] != "DeepSeek V4" || row["behavesAs"] != "claude-sonnet-5-5" {
				t.Fatalf("the row's fields: %v", row)
			}
		}
	}
	// The slots: a labelled row names its slot, a row with no label does
	// not, and the default model has no name.
	env, _ = stubLaunch(t, claudeLog)
	if env["ANTHROPIC_DEFAULT_OPUS_MODEL_NAME"] != "Kimi K3" || env["ANTHROPIC_DEFAULT_OPUS_MODEL_DESCRIPTION"] != "Open weights, long context" ||
		env["ANTHROPIC_DEFAULT_SONNET_MODEL_NAME"] != "DeepSeek V4" || env["ANTHROPIC_DEFAULT_SONNET_MODEL_DESCRIPTION"] != "" ||
		env["ANTHROPIC_DEFAULT_HAIKU_MODEL_NAME"] != "" {
		t.Fatalf("slot names: %v", env)
	}
	if settings, _ := os.ReadFile(filepath.Join(root, "plain", "settings.json")); strings.Contains(string(settings), "kimi") {
		t.Fatalf("the rows were written into settings.json: %s", settings)
	}

	// The account's mode 'only' decides when the playbook states none, and
	// gives way to one it states.
	if _, err := quotedStmt(t, "ALTER ACCOUNT open SET model_picker.mode = 'only'"); err != nil {
		t.Fatal(err)
	}
	for pb, want := range map[string]any{"plain": true, "append": false} {
		if err := runRun(nil, []string{"--account", "open", pb, "--version"}); err != nil {
			t.Fatal(err)
		}
		s := launchSettingsArg(t, claudeLog)
		if got := s["modelPicker"].(map[string]any)["replaceBuiltInOptions"]; got != want {
			t.Fatalf("%s: mode %v, want %v", pb, got, want)
		}
	}

	// The playbook's first account is used with no flag; its own --settings
	// leaves the picker alone but the slot names stay.
	mustStmt(t, "ALTER PLAYBOOK plain USE ACCOUNT open")
	if err := runRun(nil, []string{"plain", "--settings", `{"theme":"light"}`, "--version"}); err != nil {
		t.Fatal(err)
	}
	env, args = stubLaunch(t, claudeLog)
	if strings.Contains(args, "modelPicker") || env["ANTHROPIC_DEFAULT_OPUS_MODEL_NAME"] != "Kimi K3" {
		t.Fatalf("own --settings: %s %q", args, env["ANTHROPIC_DEFAULT_OPUS_MODEL_NAME"])
	}

	// EXPLAIN says it, from the same decision.
	ex := mustStmt(t, "EXPLAIN PLAYBOOK plain")
	if !strings.Contains(ex, "Model picker at launch: adds kimi-k3, deep-v4, glm-5.3 from account open; mode 'only' from account open") {
		t.Fatalf("EXPLAIN:\n%s", ex)
	}
	var j struct {
		At *struct {
			Account     string   `json:"account"`
			Added       []string `json:"added"`
			Mode        *string  `json:"mode"`
			ModeApplied bool     `json:"mode_applied"`
			Skipped     *string  `json:"skipped"`
		} `json:"account_model_picker_at_launch"`
	}
	if err := json.Unmarshal([]byte(mustStmt(t, "EXPLAIN PLAYBOOK plain --json")), &j); err != nil || j.At == nil || j.At.Account != "open" ||
		!reflect.DeepEqual(j.At.Added, all) || j.At.Mode == nil || *j.At.Mode != "only" || !j.At.ModeApplied || j.At.Skipped != nil {
		t.Fatalf("EXPLAIN --json: %v %+v", err, j.At)
	}
	mustStmt(t, "ALTER PLAYBOOK append USE ACCOUNT open")
	if ex := mustStmt(t, "EXPLAIN PLAYBOOK append"); !strings.Contains(ex, "account open's mode 'only' gives way to the playbook's own mode") {
		t.Fatalf("EXPLAIN append:\n%s", ex)
	}
	// A playbook on no account: no line, null in JSON.
	if ex := mustStmt(t, "EXPLAIN PLAYBOOK own"); strings.Contains(ex, "from account") {
		t.Fatalf("EXPLAIN own:\n%s", ex)
	}
	if err := json.Unmarshal([]byte(mustStmt(t, "EXPLAIN PLAYBOOK own --json")), &j); err != nil || j.At != nil {
		t.Fatalf("EXPLAIN own --json: %v %+v", err, j.At)
	}
}

// On an Anthropic account the DEFAULTS rows follow the account's rows, and
// a mode 'only' that comes from the account keeps them out, saying whose.
func TestAccountRowsBeforeDefaultsRows(t *testing.T) {
	root := sandboxRoot(t, "pbs")
	writePlaybook(t, root, "p", &manifest.Manifest{IsolatedLogin: true})
	claudeLog := stubClaude(t)
	if _, err := quotedStmt(t, "ALTER DEFAULTS ADD MODEL 'opus' LABEL 'Opus (newest)' ADD MODEL 'claude-opus-4-8'"); err != nil {
		t.Fatal(err)
	}
	putAccount(t, account.Account{Name: "direct", Provider: account.Anthropic, Auth: account.Auth{Kind: account.APIKey, Value: "sk-test"},
		Picker: account.Picker{Options: []account.ModelRow{{Model: "claude-opus-4-8", Label: strPtr("Opus 4.8 (pinned)")}, {Model: "claude-sonnet-4-6"}}}})
	mustStmt(t, "ALTER PLAYBOOK p USE ACCOUNT direct")
	if err := runRun(nil, []string{"p", "--version"}); err != nil {
		t.Fatal(err)
	}
	s := launchSettingsArg(t, claudeLog)
	if got := pickerModels(t, s); !reflect.DeepEqual(got, []string{"claude-opus-4-8", "claude-sonnet-4-6", "opus"}) {
		t.Fatalf("picker %v", got)
	}
	if row := s["modelPicker"].(map[string]any)["options"].([]any)[0].(map[string]any); row["label"] != "Opus 4.8 (pinned)" {
		t.Fatalf("the account's row lost to DEFAULTS: %v", row)
	}
	if ex := mustStmt(t, "EXPLAIN PLAYBOOK p"); !strings.Contains(ex, "Model picker at launch: adds opus from DEFAULTS") ||
		!strings.Contains(ex, "Model picker at launch: adds claude-opus-4-8, claude-sonnet-4-6 from account direct") {
		t.Fatalf("EXPLAIN:\n%s", ex)
	}
	a, _ := account.Read(account.Dir(config.ResolvePlaybooksDir()), "direct")
	a.Picker.Mode = account.PickerOnly
	putAccount(t, *a)
	if ex := mustStmt(t, "EXPLAIN PLAYBOOK p"); !strings.Contains(ex, "Model picker at launch: adds nothing ("+pickerSkipAccountOnly+")") {
		t.Fatalf("EXPLAIN with the account's mode:\n%s", ex)
	}
	if err := runRun(nil, []string{"p", "--version"}); err != nil {
		t.Fatal(err)
	}
	if got := pickerModels(t, launchSettingsArg(t, claudeLog)); !reflect.DeepEqual(got, []string{"claude-opus-4-8", "claude-sonnet-4-6"}) {
		t.Fatalf("picker with the account's mode: %v", got)
	}
}

// What an account statement refuses: DROP MODEL in a CREATE, ADD without
// MODEL, a row twice, a mode the picker does not have.
func TestAccountModelRowRefusals(t *testing.T) {
	sandboxRoot(t, "pbs")
	if _, err := quotedStmt(t, gatewayAccount); err != nil {
		t.Fatal(err)
	}
	for stmt, want := range map[string]string{
		"CREATE ACCOUNT x SET provider = 'gateway', base_url = 'http://127.0.0.1:9/v1', auth = 'none' DROP MODEL 'a'": "DROP MODEL is for ALTER ACCOUNT",
		"ALTER ACCOUNT open ADD ENV e":                         "takes MODEL",
		"ALTER ACCOUNT open ADD MODEL 'a' ADD MODEL 'a'":       "model a appears twice",
		"ALTER ACCOUNT open ADD MODEL 'a' DROP MODEL 'a'":      "model a appears twice",
		"ALTER ACCOUNT open SET model_picker.mode = 'sorted'":  "model_picker.mode takes 'append' or 'only'",
		"ALTER ACCOUNT open ADD MODEL 'two words'":             "ADD MODEL needs",
		"ALTER ACCOUNT open ADD MODEL 'a' BEHAVES AS 'x y'":    "BEHAVES AS needs a one-line value",
		"ALTER ACCOUNT open RESET model_picker.mode, provider": "provider is the account itself",
	} {
		if _, err := quotedStmt(t, stmt); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("%s: %v, want %q", stmt, err, want)
		}
	}
	if _, err := quotedStmt(t, "ALTER ACCOUNT open RESET model_picker.mode"); err != nil {
		t.Fatalf("RESET model_picker.mode: %v", err)
	}
}

// A field a row states names its slot even when empty: the account's layer
// comes last, so an empty LABEL clears a name the shell (or an env set) gave;
// a field the row leaves out keeps the lower layer's value.
func TestEmptyRowFieldClearsSlotName(t *testing.T) {
	root := sandboxRoot(t, "pbs")
	writePlaybook(t, root, "plain", &manifest.Manifest{IsolatedLogin: true})
	claudeLog := stubClaude(t)
	if _, err := quotedStmt(t, gatewayAccount); err != nil {
		t.Fatal(err)
	}
	if _, err := quotedStmt(t, "ALTER ACCOUNT open ADD MODEL 'kimi-k3' LABEL '' ADD MODEL 'deep-v4' LABEL 'DeepSeek V4'"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ANTHROPIC_DEFAULT_OPUS_MODEL_NAME", "from the shell")
	t.Setenv("ANTHROPIC_DEFAULT_SONNET_MODEL_DESCRIPTION", "kept")
	if err := runRun(nil, []string{"--account", "open", "plain", "--version"}); err != nil {
		t.Fatal(err)
	}
	env, _ := stubLaunch(t, claudeLog)
	if got, ok := env["ANTHROPIC_DEFAULT_OPUS_MODEL_NAME"]; !ok || got != "" {
		t.Fatalf("LABEL '' left the shell's name: %q (set %v)", got, ok)
	}
	if env["ANTHROPIC_DEFAULT_SONNET_MODEL_NAME"] != "DeepSeek V4" || env["ANTHROPIC_DEFAULT_SONNET_MODEL_DESCRIPTION"] != "kept" {
		t.Fatalf("sonnet slot: %q, %q", env["ANTHROPIC_DEFAULT_SONNET_MODEL_NAME"], env["ANTHROPIC_DEFAULT_SONNET_MODEL_DESCRIPTION"])
	}
}
