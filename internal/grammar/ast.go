// Package grammar parses cpb's statement grammar,
//
//	cpb <VERB> <OBJECT> <name> <clause> <clause> ...
//
// from command-line arguments or from a playbook file (playbook.cpb). It is pure:
// it reads no files beyond the source it is handed, checks nothing on disk,
// and runs nothing. Whether a playbook exists, whether an env set is in use,
// and whether a secret reference resolves are the engine's questions; this
// package answers only "is this a well-formed statement, and which one".
//
// The spec is SPEC.md.
package grammar

// Verb is a statement's first word.
type Verb string

const (
	Create  Verb = "CREATE"
	Alter   Verb = "ALTER"
	Drop    Verb = "DROP"
	Show    Verb = "SHOW"
	Explain Verb = "EXPLAIN"
	Apply   Verb = "APPLY"
	Include Verb = "INCLUDE" // playbook files only: INCLUDE '<path>'
	Use     Verb = "USE"     // playbook files only: USE PLAYBOOK <name>
)

// Object is what a statement acts on or reads.
type Object string

const (
	Playbook  Object = "PLAYBOOK"
	Env       Object = "ENV"
	Defaults  Object = "DEFAULTS"
	Playbooks Object = "PLAYBOOKS"
	Envs      Object = "ENVS"
	Account   Object = "ACCOUNT"  // since v4.2.0: where requests go and how they authenticate
	Accounts  Object = "ACCOUNTS" // SHOW ACCOUNTS
	All       Object = "ALL"      // SHOW CREATE ALL
	Sessions  Object = "SESSIONS" // SHOW SESSIONS: the live Claude Code sessions of cpb's config dirs
	Usage     Object = "USAGE"    // SHOW USAGE: how much of each allowance is used, from cpb's usage log
	// The cpb ask store: SHOW ASK HISTORY lists the records of answered
	// asks, newest first; SHOW ASK RECORD <id> shows one in full.
	AskHistory Object = "ASK HISTORY"
	AskRecord  Object = "ASK RECORD"
	// Secret is a secret reference whose value CREATE SECRET asks a person
	// for and hands to the secret helper; Name is the reference. The value
	// is never part of the statement.
	Secret Object = "SECRET"
)

// Kind names a clause. The values are the clause as written, so a test
// failure or a debug print reads like the statement.
type Kind string

const (
	SetVar      Kind = "SET"         // SET [VAR] K=V ...
	SetRef      Kind = "SET FROM"    // SET [VAR] K FROM '<ref>'
	BlockVar    Kind = "BLOCK"       // BLOCK [VAR] K ...
	UnsetVar    Kind = "UNSET"       // UNSET [VAR] K ...
	Description Kind = "DESCRIPTION" // DESCRIPTION '<text>'
	UseEnv      Kind = "USE ENV"     // USE ENV a b ...
	AddEnv      Kind = "ADD ENV"     // ADD ENV a [FIRST | LAST | BEFORE b | AFTER b]
	DropEnv     Kind = "DROP ENV"    // DROP ENV a b ...
	ReplaceEnv  Kind = "REPLACE ENV" // REPLACE ENV old WITH new: Names is [old, new]
	RenameTo    Kind = "RENAME TO"   // RENAME TO n
	// Accounts (since v4.2.0): USE ACCOUNT a, b in ALTER PLAYBOOK, CREATE
	// PLAYBOOK and ALTER DEFAULTS; an account's SET pairs (Settings, a
	// credential's reference in Ref) and RESET keys.
	UseAccount   Kind = "USE ACCOUNT"
	SetAccount   Kind = "SET <account key>"
	ResetAccount Kind = "RESET <account key>"
	// The launcher property: SET launcher = '<name>', SET launcher = ''
	// (none), RESET launcher (back to the playbook's name).
	Launcher        Kind = "SET launcher"
	NoLauncher      Kind = "SET launcher = ''"
	DefaultLauncher Kind = "RESET launcher"
	From            Kind = "FROM"   // CREATE PLAYBOOK ... FROM <source>
	Branch          Kind = "BRANCH" // CREATE PLAYBOOK ... BRANCH <ref>
	Subdir          Kind = "SUBDIR" // CREATE PLAYBOOK ... SUBDIR <dir>
	Link            Kind = "LINK"   // CREATE PLAYBOOK ... LINK <dir>

	// Playbook properties (properties.go): CREATE PLAYBOOK ... SET k = 'v',
	// ... gives the starting values, ALTER PLAYBOOK ... SET k = 'v', ...
	// changes them, and ALTER PLAYBOOK ... RESET k, ... puts them back to
	// the default. Settings holds (Key, Value); RESET's values are empty.
	SetProperties   Kind = "SET <key> = <value>"
	ResetProperties Kind = "RESET <key>"

	// The [sandbox] table's keys, the sandbox.<key> properties: SET
	// sandbox.<key> = <value> (Settings, the value as manifest.Sandbox.SetKey
	// takes it, a list comma-joined) and RESET sandbox.<key> (Key only).
	// always is one key like the others; it changes nothing else.
	SetSandboxKeys   Kind = "SET sandbox.<key>"
	UnsetSandboxKeys Kind = "RESET sandbox.<key>"

	SetHelper   Kind = "SET secret_helper"   // ALTER DEFAULTS SET secret_helper = '<command>'
	UnsetHelper Kind = "RESET secret_helper" // ALTER DEFAULTS RESET secret_helper

	// Plugins and the agent (ALTER PLAYBOOK only): they write the playbook's
	// settings.json, never the manifest.
	AddMarketplace  Kind = "ADD MARKETPLACE"  // ADD MARKETPLACE m FROM '<source>'
	DropMarketplace Kind = "DROP MARKETPLACE" // DROP MARKETPLACE m
	AddPlugin       Kind = "ADD PLUGIN"       // ADD PLUGIN p@m
	DropPlugin      Kind = "DROP PLUGIN"      // DROP PLUGIN p@m
	SetAgent        Kind = "SET agent"        // SET agent = '<agent>'
	UnsetAgent      Kind = "RESET agent"      // RESET agent

	// MCP servers (ALTER PLAYBOOK only): claude mcp add-json / remove.
	AddMCP  Kind = "ADD MCP SERVER"  // ADD MCP SERVER n COMMAND … | URL …, VAR …, HEADER …
	DropMCP Kind = "DROP MCP SERVER" // DROP MCP SERVER n

	// Tool permissions, status line and model (ALTER PLAYBOOK only): keys
	// of the playbook's settings.json, which Claude Code has no CLI for.
	AllowTool       Kind = "ALLOW TOOL"             // ALLOW TOOL '<rule>' ...
	DenyTool        Kind = "DENY TOOL"              // DENY TOOL '<rule>' ...
	UnsetTool       Kind = "UNSET TOOL"             // UNSET TOOL '<rule>' ...
	SetStatusline   Kind = "SET statusline.command" // SET statusline.command = '<command>'[, statusline.refresh = <n>]
	UnsetStatusline Kind = "RESET statusline"       // RESET statusline (or statusline.command): the whole status line
	SetModel        Kind = "SET model"              // SET model = '<model>'
	UnsetModel      Kind = "RESET model"            // RESET model

	// Skills (ALTER PLAYBOOK only): <config>/skills/<name>.
	AddSkill  Kind = "ADD SKILL"  // ADD SKILL n FROM <source> [BRANCH <ref>] [SUBDIR <dir>]
	DropSkill Kind = "DROP SKILL" // DROP SKILL n

	// The model picker (v3.22.0): settings.json modelPicker.
	// The status line's refresh (v3.23.0): statusLine.refreshInterval.
	SetStatuslineRefresh   Kind = "SET statusline.refresh" // SET statusline.refresh = <n>
	UnsetStatuslineRefresh Kind = "RESET statusline.refresh"

	AddModel             Kind = "ADD MODEL"               // ADD MODEL '<id>' [LABEL '…'] [DESCRIPTION '…'] [BEHAVES AS '<id>']
	DropModel            Kind = "DROP MODEL"              // DROP MODEL '<id>'
	SetModelPicker       Kind = "SET model_picker.mode"   // SET model_picker.mode = 'only' | 'append' (Arg ONLY or APPEND)
	UnsetModelPickerMode Kind = "RESET model_picker.mode" // RESET model_picker[.mode]: the mode only; DROP MODEL removes rows

	// SetIfUnset: SET IF UNSET k = v, …, whose pairs are the clauses in
	// Group. It applies whole, and only when none of its keys is set (each
	// at the value RESET gives it); else it changes nothing.
	SetIfUnset Kind = "SET IF UNSET"
)

// Skill is where an ADD SKILL takes a skill from: a directory (linked) or a
// git source (cloned and copied), with BRANCH and SUBDIR for git only.
// PickerRow is one ADD MODEL: a row of the model picker. A field left out
// (nil) keeps what the row already has.
type PickerRow struct {
	Model       string
	Label       *string
	Description *string
	BehavesAs   *string
}

type Skill struct {
	From   string
	Branch string
	Subdir string
}

// MCP is one ADD MCP SERVER declaration: a stdio server (Command, Args) or
// a remote one (URL, SSE), with its environment and, remote only, headers.
// A value is a literal or a secret reference, never both.
type MCP struct {
	Command string
	Args    []string
	URL     string
	SSE     bool // TRANSPORT SSE; a remote server is HTTP otherwise
	Env     []Var
	Headers []Var // Key is the header name
}

// Where places an env set added with ADD ENV.
type Where string

const (
	Last   Where = "LAST" // the default: a later set wins, so appending is the common case
	First  Where = "FIRST"
	Before Where = "BEFORE"
	After  Where = "AFTER"
)

// Stmt is one parsed statement.
type Stmt struct {
	Verb   Verb
	Object Object
	Name   string // empty for DEFAULTS, the plural SHOWs and SHOW CREATE ALL

	ShowCreate  bool // SHOW CREATE ...
	OrReplace   bool // CREATE OR REPLACE ENV
	OrAlter     bool // CREATE OR ALTER PLAYBOOK: its SET list converges on a playbook that exists
	IfNotExists bool // CREATE ... IF NOT EXISTS
	IfExists    bool // DROP ... IF EXISTS

	Clauses []Clause

	Files  []string // APPLY <file> [<file> ...]; INCLUDE: exactly one
	Target string   // APPLY … TO <playbook|dir>

	// Recipe: ALTER PLAYBOOK with no name (playbook files only); the
	// playbook is decided when the file is applied (APPLY … TO, USE
	// PLAYBOOK).
	Recipe bool
	// Dir: a recipe applied TO a plain Claude Code config directory (not
	// a playbook), set by APPLY; Name is then empty.
	Dir    string
	DryRun bool // APPLY <file> --dry-run, CREATE SECRET … --dry-run

	// For: SHOW SESSIONS … FOR PLAYBOOK <name>, SHOW ASK HISTORY … FOR
	// PLAYBOOK <name>.
	For string
	// SHOW ASK HISTORY … BEFORE <id> LIMIT <n>: the records older than
	// <id>, at most <n> of them (0: the default).
	HistoryBefore string
	HistoryLimit  int

	SkipSecrets bool // SHOW CREATE ... --skip-secrets
	Yes         bool // DROP PLAYBOOK ... --yes, APPLY ... --yes
	JSON        bool // SHOW ... --json, EXPLAIN ... --json, APPLY ... --dry-run --json

	Pos Pos
}

// Clause is one clause of a CREATE or ALTER. Which fields are set depends
// on Kind; the rest are zero.
type Clause struct {
	Kind Kind

	Vars   []Var    // SET: one per K=V; SET FROM: exactly one, with Ref
	Keys   []string // BLOCK, UNSET
	Names  []string // USE ENV, DROP ENV; ADD ENV, the MARKETPLACE and PLUGIN clauses: exactly one
	Arg    string   // RENAME TO, LAUNCHER, DESCRIPTION, FROM, BRANCH, SUBDIR, LINK, SET SECRET HELPER, SET AGENT, ADD MARKETPLACE's source
	Where  Where    // ADD ENV
	Anchor string   // ADD ENV ... BEFORE/AFTER <anchor>

	Plaintext bool // SET ... AS PLAINTEXT: credential-looking literals stored knowingly

	// Settings: the [sandbox] keys of SET sandbox.<key> = <value> (Key,
	// Value) and RESET sandbox.<key> (Key only); and the playbook
	// properties of SET <key> = <value> and RESET <key> (Key only). Apart
	// from Vars and Keys, which name variables.
	Settings []Var

	MCP   *MCP       // ADD MCP SERVER
	Skill *Skill     // ADD SKILL
	Row   *PickerRow // ADD MODEL
	// Refresh: statusline.refresh, whole seconds (0: not given).
	Refresh int
	// IfUnset marks the SET IF UNSET list as parsed, before
	// desugarProperties makes it a SetIfUnset clause; Group holds that
	// clause's pairs, as the clauses they became.
	IfUnset bool
	Group   []Clause

	Pos Pos
}

// Var is one variable of a SET clause: a literal Value, or a secret
// reference in Ref (never both). A reference is stored, never resolved, by
// anything in cpb except the launch exec through the secret helper.
type Var struct {
	Key   string
	Value string
	Ref   string
}

// Write reports whether the statement changes state.
func (s *Stmt) Write() bool {
	return s.Verb == Create || s.Verb == Alter || s.Verb == Drop
}
