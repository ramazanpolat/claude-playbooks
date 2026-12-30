package grammar

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

// strip zeroes positions so statements compare by content.
func strip(s *Stmt) *Stmt {
	out := *s
	out.Pos = Pos{}
	out.Clauses = nil
	for _, c := range s.Clauses {
		c.Pos = Pos{}
		if c.Group != nil {
			c.Group = strip(&Stmt{Clauses: c.Group}).Clauses
		}
		out.Clauses = append(out.Clauses, c)
	}
	return &out
}

func w(s string) []string { return strings.Fields(s) }

var validCases = []struct {
	name string
	args []string
	want Stmt
}{
	{"create env with vars",
		w("CREATE ENV router SET ANTHROPIC_BASE_URL=http://buildbox:8080/v1 ANTHROPIC_MODEL=glm-5.3"),
		Stmt{Verb: Create, Object: Env, Name: "router", Clauses: []Clause{
			{Kind: SetVar, Vars: []Var{{Key: "ANTHROPIC_BASE_URL", Value: "http://buildbox:8080/v1"}, {Key: "ANTHROPIC_MODEL", Value: "glm-5.3"}}}}}},
	{"keywords in any case, secret by reference",
		w("alter Env router set ANTHROPIC_AUTH_TOKEN from keychain:router-token"),
		Stmt{Verb: Alter, Object: Env, Name: "router", Clauses: []Clause{
			{Kind: SetRef, Vars: []Var{{Key: "ANTHROPIC_AUTH_TOKEN", Ref: "keychain:router-token"}}}}}},
	{"env unset",
		w("ALTER ENV router UNSET ANTHROPIC_MODEL"),
		Stmt{Verb: Alter, Object: Env, Name: "router", Clauses: []Clause{{Kind: UnsetVar, Keys: []string{"ANTHROPIC_MODEL"}}}}},
	{"env block with optional VAR, describe",
		[]string{"ALTER", "ENV", "e", "BLOCK", "VAR", "HTTP_PROXY", "NO_PROXY", "DESCRIPTION", "GLM via a local router"},
		Stmt{Verb: Alter, Object: Env, Name: "e", Clauses: []Clause{
			{Kind: BlockVar, Keys: []string{"HTTP_PROXY", "NO_PROXY"}},
			{Kind: Description, Arg: "GLM via a local router"}}}},
	{"env set with optional VAR",
		w("ALTER ENV e SET VAR A=1"),
		Stmt{Verb: Alter, Object: Env, Name: "e", Clauses: []Clause{{Kind: SetVar, Vars: []Var{{Key: "A", Value: "1"}}}}}},
	{"a variable named VAR",
		w("ALTER ENV e SET VAR=1"),
		Stmt{Verb: Alter, Object: Env, Name: "e", Clauses: []Clause{{Kind: SetVar, Vars: []Var{{Key: "VAR", Value: "1"}}}}}},
	{"empty value and a value holding '='",
		w("ALTER ENV e SET A= B=x=y"),
		Stmt{Verb: Alter, Object: Env, Name: "e", Clauses: []Clause{{Kind: SetVar, Vars: []Var{{Key: "A", Value: ""}, {Key: "B", Value: "x=y"}}}}}},
	{"use env list",
		w("ALTER PLAYBOOK work USE ENV glm-5.3 deepseek-flash"),
		Stmt{Verb: Alter, Object: Playbook, Name: "work", Clauses: []Clause{{Kind: UseEnv, Names: []string{"glm-5.3", "deepseek-flash"}}}}},
	{"add env first",
		w("ALTER PLAYBOOK k ADD ENV claude-work FIRST"),
		Stmt{Verb: Alter, Object: Playbook, Name: "k", Clauses: []Clause{{Kind: AddEnv, Names: []string{"claude-work"}, Where: First}}}},
	{"add env after",
		w("ALTER PLAYBOOK k ADD ENV router AFTER glm-5.3"),
		Stmt{Verb: Alter, Object: Playbook, Name: "k", Clauses: []Clause{{Kind: AddEnv, Names: []string{"router"}, Where: After, Anchor: "glm-5.3"}}}},
	{"add env defaults to last",
		w("ALTER PLAYBOOK k ADD ENV x"),
		Stmt{Verb: Alter, Object: Playbook, Name: "k", Clauses: []Clause{{Kind: AddEnv, Names: []string{"x"}, Where: Last}}}},
	{"drop env",
		w("ALTER PLAYBOOK k DROP ENV deepseek-flash"),
		Stmt{Verb: Alter, Object: Playbook, Name: "k", Clauses: []Clause{{Kind: DropEnv, Names: []string{"deepseek-flash"}}}}},
	{"block var, set var, unset var",
		w("ALTER PLAYBOOK k BLOCK VAR HTTP_PROXY SET VAR MAX_THINKING_TOKENS=8000 UNSET VAR FOO"),
		Stmt{Verb: Alter, Object: Playbook, Name: "k", Clauses: []Clause{
			{Kind: BlockVar, Keys: []string{"HTTP_PROXY"}}, {Kind: SetVar, Vars: []Var{{Key: "MAX_THINKING_TOKENS", Value: "8000"}}}, {Kind: UnsetVar, Keys: []string{"FOO"}}}}},
	{"playbook secret by reference",
		w("ALTER PLAYBOOK k SET VAR TOKEN FROM op://Vault/item/field"),
		Stmt{Verb: Alter, Object: Playbook, Name: "k", Clauses: []Clause{{Kind: SetRef, Vars: []Var{{Key: "TOKEN", Ref: "op://Vault/item/field"}}}}}},
	{"rename and alias",
		w("ALTER PLAYBOOK k RENAME TO toolkit-lab SET launcher = 'kl'"),
		Stmt{Verb: Alter, Object: Playbook, Name: "k", Clauses: []Clause{{Kind: RenameTo, Arg: "toolkit-lab"}, {Kind: Launcher, Arg: "kl"}}}},
	{"dotted launcher",
		w("ALTER PLAYBOOK k SET launcher = 'k.san'"),
		Stmt{Verb: Alter, Object: Playbook, Name: "k", Clauses: []Clause{{Kind: Launcher, Arg: "k.san"}}}},
	{"no alias",
		w("ALTER PLAYBOOK k SET launcher = ''"),
		Stmt{Verb: Alter, Object: Playbook, Name: "k", Clauses: []Clause{{Kind: NoLauncher}}}},
	{"existing playbook named like a keyword",
		w("ALTER PLAYBOOK sandbox SET launcher = ''"),
		Stmt{Verb: Alter, Object: Playbook, Name: "sandbox", Clauses: []Clause{{Kind: NoLauncher}}}},
	{"defaults use env",
		w("ALTER DEFAULTS USE ENV claude-default corp-proxy"),
		Stmt{Verb: Alter, Object: Defaults, Clauses: []Clause{{Kind: UseEnv, Names: []string{"claude-default", "corp-proxy"}}}}},
	{"defaults add before, drop",
		w("ALTER DEFAULTS ADD ENV x BEFORE y DROP ENV z"),
		Stmt{Verb: Alter, Object: Defaults, Clauses: []Clause{
			{Kind: AddEnv, Names: []string{"x"}, Where: Before, Anchor: "y"}, {Kind: DropEnv, Names: []string{"z"}}}}},
	{"replace env keeps the position",
		w("ALTER PLAYBOOK k REPLACE ENV acct-work WITH acct-personal"),
		Stmt{Verb: Alter, Object: Playbook, Name: "k", Clauses: []Clause{{Kind: ReplaceEnv, Names: []string{"acct-work", "acct-personal"}}}}},
	{"replace env with itself is no repetition",
		w("alter playbook k replace env a with a"),
		Stmt{Verb: Alter, Object: Playbook, Name: "k", Clauses: []Clause{{Kind: ReplaceEnv, Names: []string{"a", "a"}}}}},
	{"defaults replace env",
		w("ALTER DEFAULTS REPLACE ENV corp-proxy WITH home-proxy"),
		Stmt{Verb: Alter, Object: Defaults, Clauses: []Clause{{Kind: ReplaceEnv, Names: []string{"corp-proxy", "home-proxy"}}}}},
	{"defaults secret helper",
		w("ALTER DEFAULTS SET secret_helper = my-keychain-helper"),
		Stmt{Verb: Alter, Object: Defaults, Clauses: []Clause{{Kind: SetHelper, Arg: "my-keychain-helper"}}}},
	{"defaults unset helper with an env list",
		w("alter defaults reset secret_helper use env a"),
		Stmt{Verb: Alter, Object: Defaults, Clauses: []Clause{{Kind: UnsetHelper}, {Kind: UseEnv, Names: []string{"a"}}}}},
	{"create playbook from source with alias",
		w("CREATE PLAYBOOK toolkit-x FROM https://github.com/example/toolkit SET launcher = 'kx'"),
		Stmt{Verb: Create, Object: Playbook, Name: "toolkit-x", Clauses: []Clause{
			{Kind: From, Arg: "https://github.com/example/toolkit"}, {Kind: Launcher, Arg: "kx"}}}},
	{"create or alter playbook",
		w("CREATE OR ALTER PLAYBOOK p FROM repo SET model = m"),
		Stmt{Verb: Create, Object: Playbook, Name: "p", OrAlter: true, Clauses: []Clause{
			{Kind: From, Arg: "repo"}, {Kind: SetModel, Arg: "m"}}}},
	{"create or alter playbook with its env sets",
		w("CREATE OR ALTER PLAYBOOK sre FROM repo SET login = isolated USE ENV acct-work corp"),
		Stmt{Verb: Create, Object: Playbook, Name: "sre", OrAlter: true, Clauses: []Clause{
			{Kind: From, Arg: "repo"},
			{Kind: SetProperties, Settings: []Var{{Key: "login", Value: "isolated"}}},
			{Kind: UseEnv, Names: []string{"acct-work", "corp"}}}}},
	{"create or alter resets keys and states an empty env list",
		[]string{"CREATE", "OR", "ALTER", "PLAYBOOK", "x", "SET", "login", "=", "shared", "RESET", "model,", "agent", "USE", "ENV", ""},
		Stmt{Verb: Create, Object: Playbook, Name: "x", OrAlter: true, Clauses: []Clause{
			{Kind: SetProperties, Settings: []Var{{Key: "login", Value: "shared"}}},
			{Kind: UnsetModel}, {Kind: UnsetAgent},
			{Kind: UseEnv}}}},
	{"alter playbook empties its env list",
		[]string{"ALTER", "PLAYBOOK", "x", "USE", "ENV", ""},
		Stmt{Verb: Alter, Object: Playbook, Name: "x", Clauses: []Clause{{Kind: UseEnv}}}},
	{"create playbook with env sets before its SET list",
		w("CREATE PLAYBOOK glm USE ENV router SET login = isolated"),
		Stmt{Verb: Create, Object: Playbook, Name: "glm", Clauses: []Clause{
			{Kind: UseEnv, Names: []string{"router"}},
			{Kind: SetProperties, Settings: []Var{{Key: "login", Value: "isolated"}}}}}},
	{"create playbook if not exists with every option",
		w("CREATE PLAYBOOK IF NOT EXISTS second FROM repo BRANCH v0.5.0 SUBDIR dist SET launcher = '', sandbox.always = true, login = isolated"),
		Stmt{Verb: Create, Object: Playbook, Name: "second", IfNotExists: true, Clauses: []Clause{
			{Kind: From, Arg: "repo"}, {Kind: Branch, Arg: "v0.5.0"}, {Kind: Subdir, Arg: "dist"},
			{Kind: NoLauncher}, {Kind: SetSandboxKeys, Settings: []Var{{Key: "always", Value: "true"}}},
			{Kind: SetProperties, Settings: []Var{{Key: "login", Value: "isolated"}}}}}},
	{"keyword-shaped arguments are values, not names",
		w("CREATE PLAYBOOK x FROM link SUBDIR env BRANCH all"),
		Stmt{Verb: Create, Object: Playbook, Name: "x", Clauses: []Clause{
			{Kind: From, Arg: "link"}, {Kind: Subdir, Arg: "env"}, {Kind: Branch, Arg: "all"}}}},
	{"a keyword-shaped secret helper",
		w("ALTER DEFAULTS SET secret_helper = env"),
		Stmt{Verb: Alter, Object: Defaults, Clauses: []Clause{{Kind: SetHelper, Arg: "env"}}}},
	{"create playbook link",
		w("CREATE PLAYBOOK my-dev LINK ~/DEV/my-playbook"),
		Stmt{Verb: Create, Object: Playbook, Name: "my-dev", Clauses: []Clause{{Kind: Link, Arg: "~/DEV/my-playbook"}}}},
	{"create empty playbook",
		w("CREATE PLAYBOOK empty"),
		Stmt{Verb: Create, Object: Playbook, Name: "empty"}},
	{"create or replace env",
		w("CREATE OR REPLACE ENV e SET A=1"),
		Stmt{Verb: Create, Object: Env, Name: "e", OrReplace: true, Clauses: []Clause{{Kind: SetVar, Vars: []Var{{Key: "A", Value: "1"}}}}}},
	{"create env if not exists, no clauses",
		w("CREATE ENV IF NOT EXISTS e"),
		Stmt{Verb: Create, Object: Env, Name: "e", IfNotExists: true}},
	{"drop playbook if exists", w("DROP PLAYBOOK IF EXISTS toolkit-lab"),
		Stmt{Verb: Drop, Object: Playbook, Name: "toolkit-lab", IfExists: true}},
	{"drop env", w("drop env e"), Stmt{Verb: Drop, Object: Env, Name: "e"}},
	{"a credential stored knowingly",
		w("alter env e set ANTHROPIC_AUTH_TOKEN=abc ANTHROPIC_MODEL=glm as plaintext unset X"),
		Stmt{Verb: Alter, Object: Env, Name: "e", Clauses: []Clause{
			{Kind: SetVar, Vars: []Var{{Key: "ANTHROPIC_AUTH_TOKEN", Value: "abc"}, {Key: "ANTHROPIC_MODEL", Value: "glm"}}, Plaintext: true},
			{Kind: UnsetVar, Keys: []string{"X"}}}}},
	{"drop playbook without confirmation", w("DROP PLAYBOOK IF EXISTS k --yes"),
		Stmt{Verb: Drop, Object: Playbook, Name: "k", IfExists: true, Yes: true}},
	{"credential-looking keys holding settings",
		w("ALTER PLAYBOOK k SET VAR MAX_THINKING_TOKENS=8000 CLAUDE_CODE_MAX_OUTPUT_TOKENS=32000 AUTH_ENABLED=true API_KEY="),
		Stmt{Verb: Alter, Object: Playbook, Name: "k", Clauses: []Clause{{Kind: SetVar, Vars: []Var{
			{Key: "MAX_THINKING_TOKENS", Value: "8000"}, {Key: "CLAUDE_CODE_MAX_OUTPUT_TOKENS", Value: "32000"},
			{Key: "AUTH_ENABLED", Value: "true"}, {Key: "API_KEY", Value: ""}}}}}},
	{"show envs", w("SHOW ENVS"), Stmt{Verb: Show, Object: Envs}},
	{"a bare show lists the playbooks", w("show"), Stmt{Verb: Show, Object: Playbooks}},
	{"a bare show as json", w("SHOW --json"), Stmt{Verb: Show, Object: Playbooks, JSON: true}},
	{"show playbooks", w("show playbooks"), Stmt{Verb: Show, Object: Playbooks}},
	{"show defaults", w("SHOW DEFAULTS"), Stmt{Verb: Show, Object: Defaults}},
	{"show playbook", w("SHOW PLAYBOOK k"), Stmt{Verb: Show, Object: Playbook, Name: "k"}},
	{"show env", w("SHOW ENV e"), Stmt{Verb: Show, Object: Env, Name: "e"}},
	{"show create all", w("SHOW CREATE ALL"), Stmt{Verb: Show, Object: All, ShowCreate: true}},
	{"show create playbook", w("SHOW CREATE PLAYBOOK k"), Stmt{Verb: Show, Object: Playbook, Name: "k", ShowCreate: true}},
	{"show create env", w("SHOW CREATE ENV e"), Stmt{Verb: Show, Object: Env, Name: "e", ShowCreate: true}},
	{"show create all, skipping secrets", w("SHOW CREATE ALL --skip-secrets"),
		Stmt{Verb: Show, Object: All, ShowCreate: true, SkipSecrets: true}},
	{"show create playbook, skipping secrets", w("show create playbook k --skip-secrets"),
		Stmt{Verb: Show, Object: Playbook, Name: "k", ShowCreate: true, SkipSecrets: true}},
	{"explain", w("EXPLAIN PLAYBOOK work"), Stmt{Verb: Explain, Object: Playbook, Name: "work"}},
	{"explain as json", w("explain playbook k --json"), Stmt{Verb: Explain, Object: Playbook, Name: "k", JSON: true}},
	{"show playbooks as json", w("SHOW PLAYBOOKS --json"), Stmt{Verb: Show, Object: Playbooks, JSON: true}},
	{"show env as json", w("SHOW ENV e --json"), Stmt{Verb: Show, Object: Env, Name: "e", JSON: true}},
	{"apply dry run", w("APPLY playbook.cpb --dry-run"), Stmt{Verb: Apply, Files: []string{"playbook.cpb"}, DryRun: true}},
	{"apply", w("apply playbook.cpb"), Stmt{Verb: Apply, Files: []string{"playbook.cpb"}}},
	{"apply several files in order", w("APPLY base.cpb --dry-run machine.cpb"), Stmt{Verb: Apply, Files: []string{"base.cpb", "machine.cpb"}, DryRun: true}},
	{"apply with drops confirmed", w("APPLY playbook.cpb --yes --dry-run"), Stmt{Verb: Apply, Files: []string{"playbook.cpb"}, DryRun: true, Yes: true}},
	{"trailing commas separate K=V",
		w("ALTER ENV e SET A=1, B=2"),
		Stmt{Verb: Alter, Object: Env, Name: "e", Clauses: []Clause{{Kind: SetVar, Vars: []Var{{Key: "A", Value: "1"}, {Key: "B", Value: "2"}}}}}},
	{"a last value keeps its comma",
		w("ALTER ENV e SET A=x,"),
		Stmt{Verb: Alter, Object: Env, Name: "e", Clauses: []Clause{{Kind: SetVar, Vars: []Var{{Key: "A", Value: "x,"}}}}}},
	{"commas in name lists, lone comma",
		w("ALTER PLAYBOOK k USE ENV a, b , c"),
		Stmt{Verb: Alter, Object: Playbook, Name: "k", Clauses: []Clause{{Kind: UseEnv, Names: []string{"a", "b", "c"}}}}},
}

func TestParseArgsValid(t *testing.T) {
	for _, tc := range validCases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseArgs(tc.args)
			if err != nil {
				t.Fatalf("ParseArgs(%q): %v", tc.args, err)
			}
			if !reflect.DeepEqual(strip(got), &tc.want) {
				t.Errorf("ParseArgs(%q)\n got %+v\nwant %+v", tc.args, *strip(got), tc.want)
			}
		})
	}
}

func TestParseArgsInvalid(t *testing.T) {
	cases := []struct {
		args []string
		want string
	}{
		{nil, "empty statement"},
		{w("FOO"), "not a statement"},
		{w("CREATE"), "CREATE needs an object"},
		{w("CREATE PLAYBOOK"), "missing <playbook>"},
		{w("CREATE PLAYBOOK branch"), `"branch" is a keyword and cannot name a playbook`},
		{w("CREATE OR ALTER ENV e"), "OR ALTER applies to PLAYBOOK only"},
		{w("CREATE OR ALTER PLAYBOOK IF NOT EXISTS p"), "OR ALTER and IF NOT EXISTS cannot be combined"},
		{w("CREATE OR REPLACE PLAYBOOK p"), "CREATE OR ALTER PLAYBOOK applies the SET list"},
		{w("CREATE PLAYBOOK p ADD ENV a"), "ADD ENV is for ALTER PLAYBOOK; CREATE takes the whole list"},
		{w("CREATE PLAYBOOK p RESET model"), "RESET is for ALTER PLAYBOOK and CREATE OR ALTER PLAYBOOK"},
		{w("CREATE PLAYBOOK IF NOT EXISTS p RESET model"), "RESET is for ALTER PLAYBOOK and CREATE OR ALTER PLAYBOOK"},
		{w("CREATE OR ALTER PLAYBOOK p LINK /x RESET model"), "model does not apply to LINK"},
		{w("CREATE OR ALTER PLAYBOOK p SET model = a RESET model"), "model is named twice"},
		{[]string{"ALTER", "PLAYBOOK", "p", "USE", "ENV", "", "a"}, "USE ENV '' is the empty list and takes no other set"},
		{[]string{"ALTER", "PLAYBOOK", "p", "DROP", "ENV", ""}, "DROP ENV needs at least one <env>"},
		{w("CREATE OR ALTER PLAYBOOK p USE ENV a DROP ENV b"), "DROP ENV is for ALTER PLAYBOOK; CREATE takes the whole list"},
		{w("CREATE PLAYBOOK p USE ENV a REPLACE ENV a WITH b"), "REPLACE ENV is for ALTER PLAYBOOK"},
		{w("CREATE PLAYBOOK p USE ENV a USE ENV b"), "USE ENV appears twice"},
		{w("CREATE PLAYBOOK p USE ENV"), "USE ENV needs at least one <env>"},
		{w("CREATE PLAYBOOK p LINK /x USE ENV a"), "USE ENV does not apply to LINK"},
		{w("CREATE ENV use"), `"use" is a keyword and cannot name an env set`},
		{w("CREATE OR REPLACE PLAYBOOK x"), "OR REPLACE applies to ENV only"},
		{w("CREATE OR REPLACE ENV IF NOT EXISTS e"), "cannot be combined"},
		{w("CREATE OR ENV e"), "expected REPLACE or ALTER after OR"},
		{w("CREATE ENV IF e"), "expected NOT EXISTS after IF"},
		{w("CREATE ENV bad/name"), "invalid env set name"},
		{w("CREATE ENV e UNSET A"), "nothing to forget"},
		{w("ALTER"), "ALTER needs an object"},
		{w("ALTER PLAYBOOK k"), "ALTER PLAYBOOK needs at least one clause"},
		{w("ALTER DEFAULTS"), "ALTER DEFAULTS needs at least one clause"},
		{w("ALTER PLAYBOOK k SET A=1"), "A is not a playbook property; a variable is SET VAR A=<value>"},
		{w("ALTER PLAYBOOK k BLOCK A"), "BLOCK inside ALTER PLAYBOOK takes VAR"},
		{w("ALTER PLAYBOOK k UNSET A"), "UNSET inside ALTER PLAYBOOK takes VAR"},
		{w("ALTER PLAYBOOK k FOO"), `unexpected "FOO"`},
		{w("ALTER PLAYBOOK k USE"), "USE takes ENV"},
		{w("ALTER PLAYBOOK k DROP FOO"), "DROP takes ENV"},
		{w("SHOW FOOS"), "SHOW needs an object"},
		{w("ALTER PLAYBOOK k USE ENV"), "USE ENV needs at least one <env>"},
		{w("ALTER PLAYBOOK k USE ENV a USE ENV b"), "USE ENV appears twice"},
		{w("ALTER PLAYBOOK k SET launcher = 'a', launcher = ''"), "launcher is named twice in one statement"},
		{w("ALTER PLAYBOOK k SET VAR A=1 BLOCK VAR A"), "A appears twice"},
		{w("ALTER PLAYBOOK k SET VAR A=1 A=2"), "A appears twice"},
		{w("ALTER PLAYBOOK k USE ENV a DROP ENV a"), "env set a appears twice"},
		{w("ALTER PLAYBOOK k ADD ENV a AFTER a"), "relative to itself"},
		{w("ALTER PLAYBOOK k ADD a"), "ADD takes ENV"},
		{w("ALTER PLAYBOOK k REPLACE a WITH b"), "REPLACE takes ENV"},
		{w("ALTER PLAYBOOK k REPLACE ENV a b"), "expected WITH after REPLACE ENV a"},
		{w("ALTER PLAYBOOK k REPLACE ENV a WITH"), "missing <env>"},
		{w("ALTER PLAYBOOK k REPLACE ENV a WITH b DROP ENV b"), "env set b appears twice"},
		{w("ALTER DEFAULTS REPLACE ENV a"), "expected WITH after REPLACE ENV a"},
		{w("CREATE ENV with"), "is a keyword"},
		{w("ALTER PLAYBOOK k ADD ENV a BEFORE"), "missing <env>"},
		{w("ALTER PLAYBOOK k RENAME kx"), "expected TO after RENAME"},
		{w("ALTER PLAYBOOK k RENAME TO use"), "is a keyword"},
		{w("ALTER PLAYBOOK k LAUNCHER"), "LAUNCHER is a property now: SET launcher = '<name>'"},
		{w("ALTER PLAYBOOK k LAUNCHER kl"), "LAUNCHER is a property now: SET launcher = '<name>'"},
		{w("ALTER PLAYBOOK k SET launcher = 'set'"), "a launcher name is never a keyword"},
		{w("ALTER PLAYBOOK k SET launcher = 'a/b'"), "invalid launcher name"},
		{w("ALTER PLAYBOOK k SET launcher = 'cpb'"), "invalid launcher name"},
		{w("CREATE PLAYBOOK ../outside"), "invalid playbook name"},
		{w("CREATE PLAYBOOK a.b"), "invalid playbook name"},
		{[]string{"ALTER", "PLAYBOOK", "old", "RENAME", "TO", "bad name"}, "invalid playbook name"},
		{w("ALTER PLAYBOOK k NO"), "NO LAUNCHER is a property now: SET launcher = ''"},
		{w("ALTER PLAYBOOK k SET AGENT a"), "SET AGENT is a property now: SET agent = '<agent>'"},
		{w("ALTER PLAYBOOK k UNSET AGENT"), "UNSET AGENT is gone: RESET agent"},
		{w("ALTER PLAYBOOK k SET MODEL m"), "SET MODEL is a property now: SET model = '<model>'"},
		{w("ALTER PLAYBOOK k UNSET MODEL"), "UNSET MODEL is gone: RESET model"},
		{w("ALTER DEFAULTS SET VAR A=1"), "VAR is not a DEFAULTS property (secret_helper, failover, failover_accounts, failover_max_context, machine_models, label_vars)"},
		{w("ALTER DEFAULTS SET IF UNSET label_vars = A"), "SET IF UNSET is for playbook properties, not DEFAULTS: ALTER DEFAULTS SET <key> = '<value>' (secret_helper, failover, failover_accounts, failover_max_context, machine_models, label_vars)"},
		{[]string{"ALTER", "DEFAULTS", "SET", "IF", "UNSET", "failover_accounts", "=", "['a', 'b']"}, "SET IF UNSET is for playbook properties, not DEFAULTS"},
		{w("ALTER DEFAULTS UNSET SECRET"), "UNSET SECRET HELPER is gone: RESET secret_helper"},
		{w("ALTER DEFAULTS SET SECRET HELPER"), "SET SECRET HELPER is a property now: SET secret_helper = '<command>'"},
		{[]string{"ALTER", "DEFAULTS", "SET", "secret_helper", "=", "helper --flag"}, "one command"},
		{w("ALTER DEFAULTS SET secret_helper = h RESET secret_helper"), "secret_helper is named twice"},
		{w("ALTER PLAYBOOK k SET secret_helper = h"), "not a playbook property"},
		{w("ALTER PLAYBOOK k SET STATUSLINE x"), "SET STATUSLINE is a property now"},
		{w("ALTER PLAYBOOK k SET STATUSLINE PREVIOUS"), "gone with the status line history"},
		{w("ALTER PLAYBOOK k UNSET STATUSLINE REFRESH"), "RESET statusline.refresh"},
		{w("ALTER PLAYBOOK k UNSET MODEL PICKER"), "RESET model_picker"},
		{w("ALTER DEFAULTS USE FOO x"), "USE takes ENV"},
		{w("ALTER ENV e SET"), "SET needs <key>=<value> or <key> FROM '<ref>'"},
		{w("ALTER ENV e SET 1BAD=x"), "invalid variable name before '='"},
		{w("ALTER ENV e SET CLAUDE_CONFIG_DIR=x"), "managed by cpb"},
		{w("ALTER ENV e SET A"), "expected FROM after the key"},
		{w("ALTER ENV e SET A FROM"), "FROM needs '<ref>'"},
		{w("ALTER ENV e SET A FROM plainword"), "not a secret reference"},
		{w("ALTER ENV e BLOCK"), "BLOCK needs at least one <key>"},
		{w("ALTER ENV e BLOCK 9x"), "BLOCK takes variable names"},
		{w("ALTER ENV e UNSET CLAUDE_CONFIG_DIR"), "managed by cpb"},
		{w("ALTER ENV e DESCRIPTION"), "DESCRIPTION needs '<text>'"},
		{w("ALTER ENV e DESCRIPTION a DESCRIPTION b"), "DESCRIPTION appears twice"},
		{w("ALTER ENV e USE ENV x"), `unexpected "USE"`},
		{w("DROP"), "DROP needs an object"},
		{w("DROP ENV"), "missing <env>"},
		{w("DROP PLAYBOOK IF k"), "expected EXISTS after IF"},
		{w("DROP PLAYBOOK k extra"), `unexpected "extra"`},
		{w("SHOW CREATE"), "SHOW CREATE needs an object"},
		{w("SHOW CREATE ENVS"), "SHOW CREATE needs an object"},
		{w("SHOW ENVS extra"), `unexpected "extra"`},
		{w("SHOW ENVS --skip-secrets"), "unexpected word"},
		{w("SHOW CREATE ALL --json"), "unexpected word"},
		{w("DROP ENV e --json"), "unexpected word"},
		{w("SHOW CREATE ALL --dry-run"), "unexpected word"},
		{w("EXPLAIN ENV e"), "EXPLAIN needs PLAYBOOK"},
		{w("APPLY"), "APPLY needs <file>"},
		{w("APPLY f --force"), "unexpected word"},
		{w("CREATE PLAYBOOK x BRANCH main"), "BRANCH needs FROM <source>"},
		{w("CREATE PLAYBOOK x SUBDIR d"), "SUBDIR needs FROM <source>"},
		{w("CREATE PLAYBOOK x FROM a LINK b"), "FROM and LINK cannot be combined"},
		{w("CREATE PLAYBOOK x LINK d BRANCH main"), "BRANCH needs FROM <source>"},
		{w("CREATE PLAYBOOK x LINK d SUBDIR s"), "SUBDIR needs FROM <source>"},
		{w("CREATE PLAYBOOK x SET launcher = 'a', launcher = ''"), "launcher is named twice in one statement"},
		{w("CREATE PLAYBOOK x NO LAUNCHER"), "NO LAUNCHER is a property now: SET launcher = ''"},
		{w("CREATE PLAYBOOK x SANDBOX"), "SANDBOX is a property now"},
		{w("DROP ENV e --yes"), `unexpected word`},
		{w("ALTER ENV e SET ANTHROPIC_AUTH_TOKEN=abc"), "ANTHROPIC_AUTH_TOKEN looks like a credential"},
		{w("ALTER ENV e SET A=1 ANTHROPIC_AUTH_TOKEN=abc"), "add AS PLAINTEXT"},
		{w("ALTER ENV e SET A=1 AS"), "expected PLAINTEXT after AS"},
		{w("ALTER ENV e SET A FROM keychain:x AS PLAINTEXT"), "AS PLAINTEXT applies to literal values"},
		{w("ALTER PLAYBOOK k SET VAR GITHUB_TOKEN=ghp_x"), "use SET VAR GITHUB_TOKEN FROM '<ref>'"},
		{w("ALTER ENV e SET GITHUB_TOKEN=ghp_x"), "use SET GITHUB_TOKEN FROM '<ref>'"},
		{w("CREATE ENV e SET DB_PASSWORD=hunter2"), "needs a secret helper"},
		{w("CREATE PLAYBOOK x FROM"), "FROM needs <source>"},
		{w("CREATE PLAYBOOK x FROM a FROM b"), "FROM appears twice"},
	}
	for _, tc := range cases {
		_, err := ParseArgs(tc.args)
		if err == nil {
			t.Errorf("ParseArgs(%q): no error, want %q", tc.args, tc.want)
			continue
		}
		if !strings.Contains(err.Error(), tc.want) {
			t.Errorf("ParseArgs(%q): error %q, want it to contain %q", tc.args, err, tc.want)
		}
	}
}

// Errors must never repeat a value, a reference, or anything that may be
// one: a value with an unquoted space, a secret typed where FROM belongs, a
// token pasted as a reference, a key-shaped token.
func TestErrorsNeverEchoSecrets(t *testing.T) {
	const secret = "s3cr3t-Tok3n-9f8e"
	cases := [][]string{
		{"ALTER", "PLAYBOOK", "k", "SET", "VAR", "TOKEN=abc", secret},
		{"ALTER", "ENV", "e", "SET", "TOKEN", secret},
		{"ALTER", "ENV", "e", "SET", "TOKEN", "FROM", secret},
		{"ALTER", "ENV", "e", "SET", "A=1", secret},
		{"ALTER", "ENV", "e", "DESCRIPTION", "x", secret},
		{"ALTER", "ENV", "e", "SET", "A", "FROM", "keychain:x", secret},
		{"ALTER", "ENV", "e", "BLOCK", secret},
		{"ALTER", "PLAYBOOK", "k", secret},
		{"ALTER", "ENV", "e", "SET", "ghp_" + "abcDEF123456", "x"},
		{"ALTER", "ENV", "e", "SET", "ANTHROPIC_AUTH_TOKEN=" + secret},
		{"ALTER", "PLAYBOOK", "k", "SET", "VAR", "API_KEY=" + secret},
		{"ALTER", "ENV", "op://vault/" + secret, "SET", "A=1"},
		{"CREATE", "PLAYBOOK", secret + "/x"},
		{"ALTER", "PLAYBOOK", "k", "LAUNCHER", secret + "/x"},
		{"ALTER", "PLAYBOOK", "k", "SET", "launcher", "=", secret + "/x"},
		{"ALTER", "PLAYBOOK", "k", "SET", "agent=" + secret + "/x"},
		{"ALTER", "PLAYBOOK", "k", "SET", "model", "=", secret + " x"},
	}
	for _, args := range cases {
		_, err := ParseArgs(args)
		if err == nil {
			t.Errorf("ParseArgs(%q): no error", args)
			continue
		}
		for _, bad := range []string{secret, "abcDEF123456"} {
			if strings.Contains(err.Error(), bad) {
				t.Errorf("ParseArgs(%q): error %q echoes a possible secret", args, err)
			}
		}
	}
}

func TestErrorPosition(t *testing.T) {
	_, err := ParseArgs(w("ALTER PLAYBOOK k FOO"))
	var pe *Error
	if !errors.As(err, &pe) {
		t.Fatalf("want *Error, got %T", err)
	}
	if pe.Pos.Word != 4 || pe.AtEnd {
		t.Errorf("pos %+v AtEnd %v, want word 4, not at end", pe.Pos, pe.AtEnd)
	}
	if !strings.HasPrefix(err.Error(), "word 4: ") {
		t.Errorf("error %q should start with its position", err)
	}
	_, err = ParseArgs(w("ALTER PLAYBOOK"))
	if !errors.As(err, &pe) || !pe.AtEnd || pe.Pos.Word != 3 {
		t.Errorf("a statement that runs out should report AtEnd at word 3, got %+v", pe)
	}
}

func TestParseFile(t *testing.T) {
	src := `-- playbook.cpb (mymac), from: cpb SHOW CREATE ALL > playbook.cpb

CREATE OR REPLACE ENV router
  DESCRIPTION 'GLM via a local router'
  SET ANTHROPIC_BASE_URL=http://buildbox:8080/v1 ANTHROPIC_MODEL=glm-5.3
  SET ANTHROPIC_AUTH_TOKEN FROM 'keychain:router-token';

CREATE OR REPLACE ENV claude-default
  BLOCK HTTP_PROXY;

ALTER DEFAULTS USE ENV claude-default;

CREATE PLAYBOOK IF NOT EXISTS work
  FROM https://github.com/example/toolkit BRANCH v3.12.2 SET launcher = 'ki';

ALTER PLAYBOOK work
  USE ENV router
  SET VAR MAX_THINKING_TOKENS=8000
  BLOCK VAR CLAUDE_CODE_OAUTH_TOKEN;
`
	stmts, err := ParseFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if len(stmts) != 5 {
		t.Fatalf("got %d statements, want 5", len(stmts))
	}
	want := []string{
		"CREATE OR REPLACE ENV router DESCRIPTION 'GLM via a local router' SET ANTHROPIC_BASE_URL=http://buildbox:8080/v1 ANTHROPIC_MODEL=glm-5.3 SET ANTHROPIC_AUTH_TOKEN FROM 'keychain:router-token'",
		"CREATE OR REPLACE ENV claude-default BLOCK HTTP_PROXY",
		"ALTER DEFAULTS USE ENV claude-default",
		"CREATE PLAYBOOK IF NOT EXISTS work FROM https://github.com/example/toolkit BRANCH v3.12.2 SET launcher = 'ki'",
		"ALTER PLAYBOOK work USE ENV router SET VAR MAX_THINKING_TOKENS=8000 BLOCK VAR CLAUDE_CODE_OAUTH_TOKEN",
	}
	for i, s := range stmts {
		if got := s.String(); got != want[i] {
			t.Errorf("statement %d:\n got %s\nwant %s", i+1, got, want[i])
		}
	}
	if p := stmts[3].Pos; p.Line != 13 || p.Col != 1 {
		t.Errorf("statement 4 at %v, want line 13, col 1", p)
	}
}

func TestParseFileQuotedKeywords(t *testing.T) {
	stmts, err := ParseFile(`ALTER ENV e BLOCK 'SET' A; ALTER PLAYBOOK 'use' SET launcher = ''`)
	if err != nil {
		t.Fatal(err)
	}
	if got := stmts[0].Clauses[0].Keys; !reflect.DeepEqual(got, []string{"SET", "A"}) {
		t.Errorf("quoted keyword key: got %q", got)
	}
	if stmts[1].Name != "use" {
		t.Errorf("name %q, want use", stmts[1].Name)
	}
}

func TestParseFileRefusesReadsAndApply(t *testing.T) {
	for src, want := range map[string]string{
		"SHOW ENVS;":            "SHOW only reads",
		"EXPLAIN PLAYBOOK k;":   "EXPLAIN only reads",
		"APPLY other.cpb;":      "APPLY cannot appear inside a playbook file",
		"ALTER PLAYBOOK k FOO;": `unexpected "FOO"`,
	} {
		_, err := ParseFile(src)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("ParseFile(%q): error %v, want %q", src, err, want)
		}
	}
}

func TestParseFileReportsEveryError(t *testing.T) {
	_, err := ParseFile("FOO;\nALTER ENV e SET A=1;\nBAR;")
	if err == nil {
		t.Fatal("no error")
	}
	for _, want := range []string{"line 1, col 1", "line 3, col 1"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not mention %s", err, want)
		}
	}
}

func TestExpect(t *testing.T) {
	cases := []struct {
		args []string
		want []string
	}{
		{nil, []string{"CREATE", "ALTER", "DROP", "SHOW", "EXPLAIN", "APPLY"}},
		{w("CREATE"), []string{"OR", "PLAYBOOK", "ENV", "ACCOUNT", "SECRET"}},
		{w("CREATE PLAYBOOK"), []string{"IF", "<playbook>"}},
		{w("ALTER"), []string{"PLAYBOOK", "ENV", "DEFAULTS", "ACCOUNT"}},
		{w("ALTER PLAYBOOK"), []string{"<playbook>"}},
		{w("ALTER PLAYBOOK k"), alterPlaybookStarters},
		{w("ALTER PLAYBOOK k USE"), []string{"ENV", "ACCOUNT"}},
		{w("ALTER PLAYBOOK k USE ENV a"), append([]string{"<env>"}, alterPlaybookStarters...)},
		{w("ALTER PLAYBOOK k ADD ENV a"), append([]string{"FIRST", "LAST", "BEFORE", "AFTER"}, alterPlaybookStarters...)},
		{w("ALTER ENV e SET"), []string{"VAR", "<key>=<value>", "<key>"}},
		{w("ALTER ENV e SET A=1"), append([]string{"<key>=<value>", "AS"}, envStarters...)},
		{w("ALTER ENV e SET A=1 AS"), []string{"PLAINTEXT"}},
		{w("ALTER DEFAULTS"), defaultsStarters},
		{w("ALTER DEFAULTS SET"), []string{"secret_helper", "failover", "failover_accounts", "failover_max_context", "machine_models", "label_vars"}},
		{w("SHOW"), []string{"CREATE", "PLAYBOOKS", "ENVS", "ACCOUNTS", "DEFAULTS", "PLAYBOOK", "ENV", "ACCOUNT", "SESSIONS", "USAGE", "ASK", "--json"}},
		{w("SHOW SESSIONS"), []string{"FOR", "--json"}},
		{w("APPLY f"), []string{"<file>", "--dry-run", "--yes", "--json"}},
		{w("CREATE PLAYBOOK x BRANCH main"), createPlaybookStarters}, // FROM may still follow
		{w("DROP PLAYBOOK k"), []string{"--yes"}},
		{w("SHOW CREATE ALL"), []string{"--skip-secrets"}},
		{w("SHOW PLAYBOOKS"), []string{"--json"}},
		{w("EXPLAIN PLAYBOOK k"), []string{"--json"}},
		{w("SHOW CREATE ENV e"), []string{"--skip-secrets"}},
		{w("DROP ENV e"), nil},
		{w("ALTER FOO"), nil},
	}
	for _, tc := range cases {
		if got := Expect(tc.args); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("Expect(%q)\n got %q\nwant %q", tc.args, got, tc.want)
		}
	}
}

func TestIsStatement(t *testing.T) {
	for args, want := range map[string]bool{
		"":                                   false,
		"create work":                        true, // refused by the parser: CREATE needs PLAYBOOK or ENV
		"create":                             true,
		"create playbook x":                  true,
		"CREATE ENV e":                       true,
		"create or replace env e":            true,
		"alter playbook k SET launcher = ''": true,
		"drop playbook k":                    true,
		"show envs":                          true,
		"explain playbook k":                 true,
		"apply playbook.cpb":                 true,
		"DESCRIBE playbooks":                 true,
		"desc vars":                          true,
		"env k set A=1":                      false,
		"install https://x":                  false,
		"list":                               false,
	} {
		if got := IsStatement(w(args)); got != want {
			t.Errorf("IsStatement(%q) = %v, want %v", args, got, want)
		}
	}
}

func TestKeywordsAreReserved(t *testing.T) {
	for _, k := range []string{"playbook", "ENV", "Defaults", "branch", "all", "router", "--dry-run"} {
		if got := IsKeyword(k); got != (k != "--dry-run" && k != "router") {
			t.Errorf("IsKeyword(%q) = %v", k, got)
		}
	}
	// The words of removed clauses only trigger their hints: a name, a
	// launcher or a model id may be one.
	for _, k := range []string{"launcher", "no", "sandbox", "agent", "secret", "helper", "picker", "only", "append", "refresh"} {
		if IsKeyword(k) {
			t.Errorf("IsKeyword(%q): a removed clause's word is reserved", k)
		}
	}
	for _, src := range []string{"CREATE PLAYBOOK sandbox;", "CREATE PLAYBOOK no SET launcher = 'launcher';", "ALTER PLAYBOOK only SET model = 'picker';"} {
		st, err := ParseFile(src)
		if err != nil {
			t.Errorf("%s: %v", src, err)
			continue
		}
		if again, err := ParseFile(st[0].String() + ";"); err != nil || !reflect.DeepEqual(strip(again[0]), strip(st[0])) {
			t.Errorf("%s: round trip %v %s", src, err, st[0].String())
		}
	}
}
