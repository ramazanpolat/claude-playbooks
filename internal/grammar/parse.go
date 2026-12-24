package grammar

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/ramazanpolat/claude-playbooks/internal/account"
	"github.com/ramazanpolat/claude-playbooks/internal/credential"
	"github.com/ramazanpolat/claude-playbooks/internal/manifest"
	"github.com/ramazanpolat/claude-playbooks/internal/playbook"
)

// keywords are the grammar's reserved words. None may name a new playbook,
// env set or launcher (spec: "a keyword is not a valid name"). An
// EXISTING object whose name happens to be a keyword can still be addressed
// in the name slot, where there is no ambiguity, and quoted in a playbook file.
var keywords = map[string]bool{}

func init() {
	for _, w := range []string{
		"CREATE", "ALTER", "DROP", "SHOW", "EXPLAIN", "APPLY",
		"OR", "REPLACE", "IF", "NOT", "EXISTS",
		"PLAYBOOK", "PLAYBOOKS", "ENV", "ENVS", "DEFAULTS", "ALL", "ACCOUNT", "ACCOUNTS",
		"SET", "VAR", "FROM", "BLOCK", "UNSET", "DESCRIBE",
		"USE", "ADD", "FIRST", "LAST", "BEFORE", "AFTER",
		"RENAME", "TO", "WITH",
		"BRANCH", "SUBDIR", "LINK",
		"AS", "PLAINTEXT",
		"INCLUDE", "MARKETPLACE", "PLUGIN",
		"MCP", "SERVER", "COMMAND", "ARGS", "URL", "TRANSPORT", "SSE", "HEADER",
		"ALLOW", "DENY", "TOOL", "STATUSLINE", "MODEL", "SKILL",
		"LABEL", "DESCRIPTION", "BEHAVES",
		"RESET",
		// The words of removed clauses (LAUNCHER, NO LAUNCHER, SANDBOX, SET
		// AGENT, SET SECRET HELPER, MODEL PICKER ONLY|APPEND, REFRESH) are
		// not reserved: they only trigger the hint that names the new form,
		// so a name or a launcher may be one of them.
	} {
		keywords[w] = true
	}
}

// IsKeyword reports whether word is a reserved word, in any case.
func IsKeyword(word string) bool { return keywords[strings.ToUpper(word)] }

// IsStatement reports whether a command line is a grammar statement rather
// than one of the lowercase commands (run, start, update, ...): its first
// word is a statement verb, in any case, or the whole statement is one
// quoted argument.
func IsStatement(args []string) bool {
	if len(args) == 0 {
		return false
	}
	// One quoted argument holding a whole statement (docs: "On the command
	// line"): the shell has nothing to glob or split in it.
	if strings.ContainsAny(args[0], " \t\r\n") {
		return true
	}
	switch strings.ToUpper(args[0]) {
	case "CREATE", "ALTER", "DROP", "SHOW", "EXPLAIN", "APPLY", "INCLUDE", "USE", "SELECT", "DESCRIBE", "DESC": // INCLUDE and USE, to be refused with their reason
		return true
	}
	return false
}

// Error is a parse error. Expected lists what would have been accepted at
// Pos: keywords in their canonical spelling, and placeholders such as
// "<env>" or "<key>=<value>" for names and values.
type Error struct {
	Pos      Pos
	Msg      string
	Expected []string
	// AtEnd reports that the statement ran out rather than went wrong:
	// the input is a valid prefix. Completion relies on the difference.
	AtEnd bool
}

func (e *Error) Error() string {
	s := e.Pos.String() + ": " + e.Msg
	if len(e.Expected) > 0 {
		s += " (expected " + strings.Join(e.Expected, ", ") + ")"
	}
	return s
}

// ParseArgs parses one statement from command-line arguments, the words
// after "cpb".
func ParseArgs(args []string) (*Stmt, error) {
	if len(args) == 0 {
		return nil, &Error{Pos: Pos{Word: 1}, Msg: "empty statement", AtEnd: true}
	}
	p := newParser(argTokens(args), false)
	s, err := p.statement()
	if err != nil {
		return nil, err
	}
	return s, nil
}

// ParseLine parses a statement given as one quoted command-line argument:
// the playbook-file lexer reads it (quotes, doubled quotes, -- comments, an
// optional trailing ';'), and the command line's rules apply to it. It is
// exactly one statement.
func ParseLine(src string) (*Stmt, error) {
	groups, lerr := lexFile(src)
	if lerr != nil {
		return nil, lerr
	}
	if len(groups) != 1 {
		return nil, &Error{Pos: Pos{Word: 1}, Msg: "one quoted argument holds exactly one statement"}
	}
	p := newParser(groups[0], false)
	p.lexed = true
	s, err := p.statement()
	if err != nil {
		return nil, err
	}
	return s, nil
}

// ParseFile parses a playbook file. Every statement is parsed even after an
// error, and all errors are returned together, so one run reports every
// problem in the file. A playbook file holds CREATE, ALTER and DROP, and
// INCLUDE, which the caller expands (the parser reads no files).
func ParseFile(src string) ([]*Stmt, error) {
	groups, lerr := lexFile(src)
	if lerr != nil {
		return nil, lerr
	}
	var (
		out  []*Stmt
		errs []error
	)
	for _, g := range groups {
		p := newParser(g, true)
		p.lexed = true
		s, err := p.statement()
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if !s.Write() && s.Verb != Include && s.Verb != Use {
			errs = append(errs, &Error{Pos: s.Pos,
				Msg: string(s.Verb) + " only reads; a playbook file holds CREATE, ALTER and DROP statements, and INCLUDE"})
			continue
		}
		out = append(out, s)
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return out, nil
}

// Expect returns what may follow a valid prefix of a statement: keywords in
// canonical spelling and placeholders. It returns nil when args already go
// wrong, or form a statement that takes nothing more. Tab completion is
// built on it, so the words it offers are, by construction, the words the
// parser accepts.
func Expect(args []string) []string {
	p := newParser(argTokens(args), false)
	_, err := p.statement()
	if err != nil && !err.AtEnd {
		return nil
	}
	if p.triedAt != len(p.toks) {
		return nil
	}
	return slices.Clone(p.tried)
}

// Clause starters per context. A list (of keys, env sets) runs until the
// next unquoted starter, so these are also the words that end a list.
var (
	envStarters            = []string{"SET", "BLOCK", "UNSET", "DESCRIPTION"}
	alterPlaybookStarters  = []string{"USE", "ADD", "DROP", "REPLACE", "SET", "BLOCK", "UNSET", "RENAME", "ALLOW", "DENY", "RESET"}
	defaultsStarters       = []string{"USE", "ADD", "DROP", "REPLACE", "SET", "UNSET", "RESET"}
	createPlaybookStarters = []string{"FROM", "BRANCH", "SUBDIR", "LINK", "SET", "RESET", "USE"}
	accountStarters        = []string{"SET", "RESET", "ADD", "DROP"}
)

var (
	// keyPattern matches manifest's own env key rule; it is checked here
	// first so that a malformed key, which may be a pasted secret, is
	// refused without being echoed.
	keyPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	// safeWord is what an error message may quote back: letters and dashes,
	// the shape of a mistyped keyword. Values, references, and anything
	// token-like (tokens nearly always carry digits) are shown by position
	// only.
	safeWord = regexp.MustCompile(`^[A-Za-z][A-Za-z-]{0,23}$`)
)

type parser struct {
	toks []Token
	i    int
	end  Pos
	file bool
	// lexed: the tokens came through the playbook-file lexer (a file, or a
	// statement given as one quoted argument), so Token.Quoted is known. On
	// the command line the shell has removed the quotes.
	lexed bool
	// defaults: an ALTER DEFAULTS statement, whose properties are its own
	// (secret_helper).
	defaults bool
	// creating: a CREATE PLAYBOOK statement, which has no SET VAR.
	creating bool
	// account: a CREATE or ALTER ACCOUNT statement, whose keys are an
	// account's.
	account bool

	tried   []string // what was acceptable at position triedAt
	triedAt int

	starters []string // the current clause context
	quiet    bool     // the last token was a value: never echo the next one
}

func newParser(toks []Token, file bool) *parser {
	p := &parser{toks: toks, file: file, triedAt: -1}
	switch {
	case len(toks) == 0:
		p.end = Pos{Word: 1}
	case file:
		last := toks[len(toks)-1].Pos
		p.end = Pos{Line: last.Line, Col: last.Col + len([]rune(toks[len(toks)-1].Text))}
	default:
		p.end = Pos{Word: len(toks) + 1}
	}
	return p
}

func (p *parser) atEnd() bool { return p.i >= len(p.toks) }

func (p *parser) pos() Pos {
	if p.atEnd() {
		return p.end
	}
	return p.toks[p.i].Pos
}

// note records alternatives acceptable at the current position.
func (p *parser) note(alts ...string) {
	if p.triedAt != p.i {
		p.tried, p.triedAt = nil, p.i
	}
	for _, a := range alts {
		if !slices.Contains(p.tried, a) {
			p.tried = append(p.tried, a)
		}
	}
}

// kw consumes the next token when it is one of words (unquoted, any case)
// and returns the word as given. Otherwise it records words as expected here
// and returns "".
func (p *parser) kw(words ...string) string {
	if !p.atEnd() && !p.toks[p.i].Quoted {
		for _, w := range words {
			if strings.EqualFold(p.toks[p.i].Text, w) {
				p.i++
				p.quiet = false
				return w
			}
		}
	}
	p.note(words...)
	return ""
}

func (p *parser) isStarter() bool {
	if p.atEnd() || p.toks[p.i].Quoted {
		return false
	}
	for _, w := range p.starters {
		if strings.EqualFold(p.toks[p.i].Text, w) {
			return true
		}
	}
	return false
}

func (p *parser) fail(msg string) *Error {
	e := &Error{Pos: p.pos(), Msg: msg, AtEnd: p.atEnd()}
	if p.triedAt == p.i {
		e.Expected = slices.Clone(p.tried)
	}
	return e
}

func errAt(pos Pos, msg string) *Error { return &Error{Pos: pos, Msg: msg} }

// unexpected reports the next token, quoting it only when that is safe.
func (p *parser) unexpected() *Error {
	if p.atEnd() {
		return p.fail("statement ends too early")
	}
	t := p.toks[p.i]
	if p.quiet || !safeWord.MatchString(t.Text) {
		msg := "unexpected word"
		if p.quiet {
			msg += " after a value (a value with spaces must be quoted)"
		}
		return p.fail(msg)
	}
	return p.fail(fmt.Sprintf("unexpected %q", t.Text))
}

// take consumes one required argument token: a source, a ref, a directory,
// a command. Any word is accepted, keywords included: only NEW NAMES are
// reserved, and on the command line the shell has already removed any
// quotes that could have said otherwise.
// source reads a source-like value (a URL, a ref, a directory): on the
// command line a word can still carry its quotes (a script that
// word-splits a statement passes '<source>' as is), and the value is what
// is inside them, as for a property.
func (p *parser) source(what, placeholder string) (Token, *Error) {
	t, err := p.take(what, placeholder)
	if err == nil && !t.Quoted {
		t.Text = unquoteArg(t.Text)
	}
	return t, err
}

func (p *parser) take(what, placeholder string) (Token, *Error) {
	if p.atEnd() {
		p.note(placeholder)
		return Token{}, p.fail(what + " needs " + placeholder)
	}
	t := p.toks[p.i]
	p.i++
	return t, nil
}

var placeholders = map[Object]string{Playbook: "<playbook>", Env: "<env>", Account: "<account>"}

// name reads an object name. A new name (CREATE, RENAME TO) may not be a
// keyword; an existing one may, since the slot is unambiguous.
func (p *parser) name(obj Object, isNew bool) (string, *Error) {
	ph := placeholders[obj]
	if p.atEnd() {
		p.note(ph)
		return "", p.fail("missing " + ph)
	}
	t := p.toks[p.i]
	if err := checkName(obj, t, isNew); err != nil {
		return "", err
	}
	p.i++
	return t.Text, nil
}

func checkName(obj Object, t Token, isNew bool) *Error {
	label := "a " + strings.Trim(placeholders[obj], "<>")
	switch obj {
	case Env:
		label = "an env set"
	case Account:
		label = "an account"
	}
	if t.Text == "" {
		return errAt(t.Pos, "empty name for "+label)
	}
	if isNew && IsKeyword(t.Text) && !t.Quoted { // quoted, a keyword is a name: SHOW CREATE writes it so
		return errAt(t.Pos, fmt.Sprintf("%q is a keyword and cannot name %s", t.Text, label))
	}
	// The invalid name is never quoted back: whatever landed in a name slot
	// may be a value, a reference or a pasted token.
	if obj == Env && manifest.ValidateSetName(t.Text) != nil {
		return errAt(t.Pos, "invalid env set name: use letters, digits, dots, dashes and underscores")
	}
	if obj == Account {
		// A new account may not take the implicit account's name; an
		// existing one is named as the env set rule allows (machine is one).
		if isNew {
			if err := account.ValidateName(t.Text); err != nil {
				return errAt(t.Pos, err.Error())
			}
		} else if err := manifest.ValidateAccountName(t.Text); err != nil {
			return errAt(t.Pos, err.Error())
		}
	}
	if obj == Playbook && isNew && !playbook.NewNamePattern.MatchString(t.Text) {
		return errAt(t.Pos, "invalid playbook name: use letters, digits, underscores and dashes (a name is one safe word)")
	}
	return nil
}

// list reads one or more items up to the next clause starter. A trailing
// comma outside quotes is a separator and is dropped ('a', in a file too);
// a lone comma is skipped.
func (p *parser) list(what, placeholder string, check func(Token) *Error) ([]string, *Error) {
	var out []string
	for !p.atEnd() && !p.isStarter() {
		t := p.toks[p.i]
		if !t.Quoted || t.Comma {
			t.Text = strings.TrimSuffix(t.Text, ",")
			// A lone comma is skipped; a quoted empty item ('', ) is still
			// an item, and check refuses it as '' 'Read' is refused.
			if t.Text == "" && !t.Quoted {
				p.i++
				continue
			}
		}
		if err := check(t); err != nil {
			return nil, err
		}
		out = append(out, t.Text)
		p.i++
	}
	p.note(placeholder)
	p.note(p.starters...)
	if len(out) == 0 {
		return nil, p.fail(what + " needs at least one " + placeholder)
	}
	return out, nil
}

func (p *parser) envNames(what string) ([]string, *Error) {
	return p.list(what, "<env>", func(t Token) *Error { return checkName(Env, t, false) })
}

// keys parses a list of variable names. A removal (UNSET, UNSET VAR) may
// name a reserved key an earlier release could write, so a file that holds
// one can be repaired; anything else declares the key, and a reserved one
// is refused.
func (p *parser) keys(what string, removal bool) ([]string, *Error) {
	return p.list(what, "<key>", func(t Token) *Error {
		if !keyPattern.MatchString(t.Text) {
			return errAt(t.Pos, what+" takes variable names")
		}
		check := manifest.ValidateEnvKey
		if removal {
			check = manifest.ValidateStoredEnvKey
		}
		if err := check(t.Text); err != nil {
			return errAt(t.Pos, err.Error())
		}
		return nil
	})
}

func (p *parser) statement() (*Stmt, *Error) {
	s := &Stmt{Pos: p.pos()}
	var err *Error
	verbs := []string{"CREATE", "ALTER", "DROP", "SHOW", "EXPLAIN", "APPLY"}
	if p.file {
		verbs = append(verbs, "INCLUDE", "USE")
	} else if p.at("INCLUDE") {
		return nil, errAt(s.Pos, "INCLUDE appears only in a playbook file; on the command line, APPLY <file> [<file> ...] runs several")
	} else if p.at("USE") {
		return nil, errAt(s.Pos, "USE PLAYBOOK appears only in a playbook file; on the command line, APPLY <file> TO <playbook> picks the target")
	}
	switch p.kw(verbs...) {
	case "":
		return nil, p.fail("not a statement")
	case "CREATE":
		s.Verb = Create
		p.creating = true
		err = p.create(s)
	case "ALTER":
		s.Verb = Alter
		err = p.alter(s)
	case "DROP":
		s.Verb = Drop
		err = p.drop(s)
	case "SHOW":
		s.Verb = Show
		err = p.show(s)
	case "EXPLAIN":
		s.Verb = Explain
		err = p.explain(s)
	case "APPLY":
		s.Verb = Apply
		err = p.apply(s)
	case "INCLUDE":
		s.Verb = Include
		err = p.include(s)
	case "USE":
		s.Verb = Use
		if p.kw("PLAYBOOK") == "" {
			err = p.fail("USE takes PLAYBOOK: USE PLAYBOOK <name>")
			break
		}
		s.Object = Playbook
		s.Name, err = p.name(Playbook, false)
	}
	if err == nil && !p.atEnd() {
		err = p.unexpected()
	}
	if err == nil {
		s.Clauses, err = desugarProperties(s.Clauses)
	}
	if err == nil {
		err = validate(s)
	}
	if err != nil {
		return nil, err
	}
	return s, nil
}

func (p *parser) create(s *Stmt) *Error {
	if p.kw("OR") != "" {
		switch p.kw("REPLACE", "ALTER") {
		case "":
			return p.fail("expected REPLACE or ALTER after OR")
		case "REPLACE":
			s.OrReplace = true
		case "ALTER":
			s.OrAlter = true
		}
	}
	switch p.kw("PLAYBOOK", "ENV", "ACCOUNT") {
	case "":
		return p.fail("CREATE needs an object")
	case "PLAYBOOK":
		s.Object = Playbook
	case "ENV":
		s.Object = Env
	case "ACCOUNT":
		s.Object = Account
	}
	if s.OrAlter && s.Object == Account {
		return errAt(s.Pos, "OR ALTER applies to PLAYBOOK only: CREATE OR REPLACE ACCOUNT states an account whole")
	}
	if s.OrReplace && s.Object == Playbook {
		return errAt(s.Pos, "OR REPLACE applies to ENV only: a playbook is never re-created in place; CREATE OR ALTER PLAYBOOK applies the SET list to one that exists")
	}
	if s.OrAlter && s.Object == Env {
		return errAt(s.Pos, "OR ALTER applies to PLAYBOOK only: CREATE OR REPLACE ENV states a set whole")
	}
	if err := p.ifNotExists(s); err != nil {
		return err
	}
	if s.OrReplace && s.IfNotExists {
		return errAt(s.Pos, "OR REPLACE and IF NOT EXISTS cannot be combined")
	}
	if s.OrAlter && s.IfNotExists {
		return errAt(s.Pos, "OR ALTER and IF NOT EXISTS cannot be combined: OR ALTER keeps a playbook that exists, and applies its SET list")
	}
	name, err := p.name(s.Object, true)
	if err != nil {
		return err
	}
	s.Name = name
	if s.Object == Env {
		p.starters = envStarters
		return p.clauses(s, p.envClause, 0)
	}
	if s.Object == Account {
		p.starters, p.account = accountStarters, true
		return p.clauses(s, p.accountClause, 1)
	}
	p.starters = createPlaybookStarters
	if err := p.clauses(s, p.createPlaybookClause, 0); err != nil {
		return err
	}
	if !s.OrAlter {
		for _, c := range s.Clauses {
			switch {
			case c.Kind == ResetProperties:
				return errAt(c.Pos, "CREATE starts every property at its default; RESET is for ALTER PLAYBOOK and CREATE OR ALTER PLAYBOOK")
			case c.IfUnset:
				return errAt(c.Pos, "a new playbook has every key unset, so SET is what CREATE takes; SET IF UNSET is for ALTER PLAYBOOK and CREATE OR ALTER PLAYBOOK")
			}
		}
	}
	return nil
}

func (p *parser) ifNotExists(s *Stmt) *Error {
	if p.kw("IF") == "" {
		return nil
	}
	if p.kw("NOT") == "" {
		return p.fail("expected NOT EXISTS after IF")
	}
	if p.kw("EXISTS") == "" {
		return p.fail("expected EXISTS after IF NOT")
	}
	s.IfNotExists = true
	return nil
}

func (p *parser) alter(s *Stmt) *Error {
	switch p.kw("PLAYBOOK", "ENV", "DEFAULTS", "ACCOUNT") {
	case "":
		return p.fail("ALTER needs an object")
	case "PLAYBOOK":
		s.Object = Playbook
		p.starters = alterPlaybookStarters
	case "ENV":
		s.Object = Env
		p.starters = envStarters
	case "ACCOUNT":
		s.Object = Account
		p.starters, p.account = accountStarters, true
		name, err := p.name(Account, false)
		if err != nil {
			return err
		}
		s.Name = name
		return p.clauses(s, p.accountClause, 1)
	case "DEFAULTS":
		s.Object = Defaults
		p.starters = defaultsStarters
		return p.clauses(s, p.defaultsClause, 1)
	}
	// ALTER PLAYBOOK <clause> …: no name, a recipe. A name is never an
	// unquoted keyword, so a clause word here is unambiguous.
	if s.Object == Playbook && !p.atEnd() && p.isStarter() {
		if !p.file {
			return errAt(p.pos(), "on the command line a statement names its playbook: ALTER PLAYBOOK <name> …")
		}
		s.Recipe = true
		return p.clauses(s, p.playbookClause, 1)
	}
	name, err := p.name(s.Object, false)
	if err != nil {
		return err
	}
	s.Name = name
	if s.Object == Env {
		return p.clauses(s, p.envClause, 1)
	}
	return p.clauses(s, p.playbookClause, 1)
}

func (p *parser) drop(s *Stmt) *Error {
	switch p.kw("PLAYBOOK", "ENV", "ACCOUNT") {
	case "":
		return p.fail("DROP needs an object")
	case "PLAYBOOK":
		s.Object = Playbook
	case "ENV":
		s.Object = Env
	case "ACCOUNT":
		s.Object = Account
	}
	if p.kw("IF") != "" {
		if p.kw("EXISTS") == "" {
			return p.fail("expected EXISTS after IF")
		}
		s.IfExists = true
	}
	name, err := p.name(s.Object, false)
	if err != nil {
		return err
	}
	s.Name = name
	// DROP PLAYBOOK confirms on a terminal; --yes skips the question.
	if s.Object == Playbook && p.kw("--yes") != "" {
		s.Yes = true
	}
	return nil
}

func (p *parser) show(s *Stmt) *Error {
	if p.kw("CREATE") != "" {
		s.ShowCreate = true
		switch p.kw("PLAYBOOK", "ENV", "ACCOUNT", "ALL") {
		case "":
			return p.fail("SHOW CREATE needs an object")
		case "PLAYBOOK":
			s.Object = Playbook
		case "ENV":
			s.Object = Env
		case "ACCOUNT":
			s.Object = Account
		case "ALL":
			s.Object = All
		}
		if s.Object != All {
			name, err := p.name(s.Object, false)
			if err != nil {
				return err
			}
			s.Name = name
		}
		// Without it, SHOW CREATE refuses a playbook or env set that holds a
		// credential-looking literal rather than print it.
		if p.kw("--skip-secrets") != "" {
			s.SkipSecrets = true
		}
		return nil
	}
	// A bare SHOW (or SHOW --json) is SHOW PLAYBOOKS. Anything else that is
	// not an object is still an error, never a silent fallback, and
	// completion still offers every object here.
	if p.atEnd() || p.at("--json") {
		p.kw("PLAYBOOKS", "ENVS", "ACCOUNTS", "DEFAULTS", "PLAYBOOK", "ENV", "ACCOUNT", "SESSIONS", "USAGE", "ASK")
		s.Object = Playbooks
		p.jsonFlag(s)
		return nil
	}
	switch w := p.kw("PLAYBOOKS", "ENVS", "ACCOUNTS", "DEFAULTS", "PLAYBOOK", "ENV", "ACCOUNT", "SESSIONS", "USAGE", "ASK"); w {
	case "":
		return p.fail("SHOW needs an object")
	case "SESSIONS":
		s.Object = Sessions
		if err := p.forPlaybook(s); err != nil {
			return err
		}
	case "USAGE":
		s.Object = Usage
		if p.kw("FOR") != "" {
			if p.kw("ACCOUNT") == "" {
				return p.fail("FOR takes ACCOUNT: FOR ACCOUNT <name>")
			}
			name, err := p.name(Account, false)
			if err != nil {
				return err
			}
			s.Name = name
		}
	case "ASK":
		if err := p.askStore(s); err != nil {
			return err
		}
	case "PLAYBOOK", "ENV", "ACCOUNT":
		s.Object = Object(w)
		name, err := p.name(s.Object, false)
		if err != nil {
			return err
		}
		s.Name = name
	default:
		s.Object = Object(w)
	}
	p.jsonFlag(s)
	return nil
}

// AskHistoryMax is the most records one SHOW ASK HISTORY lists, and
// AskHistoryDefault how many it lists without LIMIT.
const (
	AskHistoryDefault = 20
	AskHistoryMax     = 200
)

// askStore reads what follows SHOW ASK:
//
//	SHOW ASK HISTORY [FOR PLAYBOOK <name>] [BEFORE <id>] [LIMIT <n>]
//	SHOW ASK RECORD <id>
//
// Like SHOW SESSIONS it reserves no word: ASK, HISTORY, RECORD and LIMIT
// stay free to name a playbook.
func (p *parser) askStore(s *Stmt) *Error {
	switch p.kw("HISTORY", "RECORD") {
	case "":
		return p.fail("SHOW ASK takes HISTORY or RECORD <id>")
	case "RECORD":
		s.Object = AskRecord
		id, err := p.askRecordID()
		if err != nil {
			return err
		}
		s.Name = id
		return nil
	}
	s.Object = AskHistory
	for {
		at := p.i
		if err := p.forPlaybook(s); err != nil {
			return err
		}
		if p.i != at {
			continue
		}
		switch p.kw("BEFORE", "LIMIT") {
		case "BEFORE":
			if s.HistoryBefore != "" {
				return errAt(p.toks[p.i-1].Pos, "BEFORE appears twice")
			}
			id, err := p.askRecordID()
			if err != nil {
				return err
			}
			s.HistoryBefore = id
		case "LIMIT":
			if s.HistoryLimit != 0 {
				return errAt(p.toks[p.i-1].Pos, "LIMIT appears twice")
			}
			if p.atEnd() {
				p.note("<n>")
				return p.fail("missing <n>: LIMIT <n>")
			}
			t := p.toks[p.i]
			n, err := strconv.Atoi(t.Text)
			if err != nil || n < 1 || n > AskHistoryMax {
				return errAt(t.Pos, fmt.Sprintf("LIMIT takes a whole number from 1 to %d", AskHistoryMax))
			}
			p.i++
			s.HistoryLimit = n
		default:
			return nil
		}
	}
}

// askRecordID reads the id of an ask record (r-<stamp>-<4 hex>). It is
// never quoted back when it is not one: a mistyped slot may hold anything.
func (p *parser) askRecordID() (string, *Error) {
	if p.atEnd() {
		p.note("<id>")
		return "", p.fail("missing <id>, the id of a record (r-20260102-150405-ab12)")
	}
	t := p.toks[p.i]
	if !AskRecordID.MatchString(t.Text) {
		return "", errAt(t.Pos, "not the id of a record: an id reads r-20260102-150405-ab12")
	}
	p.i++
	return t.Text, nil
}

// AskRecordID is the shape of an ask record's id: r-<date>-<time>-<4 hex>.
var AskRecordID = regexp.MustCompile(`^r-[0-9]{8}-[0-9]{6}-[0-9a-f]{4}$`)

// forPlaybook reads an optional FOR PLAYBOOK <name> (SHOW SESSIONS, SHOW ASK
// HISTORY).
func (p *parser) forPlaybook(s *Stmt) *Error {
	if p.kw("FOR") == "" {
		return nil
	}
	if s.For != "" {
		return errAt(p.toks[p.i-1].Pos, "FOR PLAYBOOK appears twice")
	}
	if p.kw("PLAYBOOK") == "" {
		return p.fail("FOR takes PLAYBOOK: FOR PLAYBOOK <name>")
	}
	name, err := p.name(Playbook, false)
	if err != nil {
		return err
	}
	s.For = name
	return nil
}

// sessionID is a Claude Code session id as cpb uses one: one safe word (a
// UUID, in practice), since it names a file under projects/.
var sessionID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,127}$`)

// ValidSessionID reports whether id is a session id cpb uses in a path or a
// printed command; one read from Claude Code's files that is not is ignored.
func ValidSessionID(id string) bool { return sessionID.MatchString(id) }

// jsonFlag reads the optional --json of SHOW and EXPLAIN: the stable,
// scriptable form of their output.
func (p *parser) jsonFlag(s *Stmt) {
	if p.kw("--json") != "" {
		s.JSON = true
	}
}

func (p *parser) explain(s *Stmt) *Error {
	if p.kw("PLAYBOOK") == "" {
		return p.fail("EXPLAIN needs PLAYBOOK")
	}
	s.Object = Playbook
	name, err := p.name(Playbook, false)
	if err != nil {
		return err
	}
	s.Name = name
	p.jsonFlag(s)
	return nil
}

func (p *parser) apply(s *Stmt) *Error {
	if p.file {
		return errAt(s.Pos, "APPLY cannot appear inside a playbook file")
	}
	// One or more files, run in the order given; --yes is the second
	// confirmation a file with DROP PLAYBOOK needs.
	for !p.atEnd() {
		switch p.kw("--dry-run", "--yes", "--json", "TO") {
		case "--dry-run":
			s.DryRun = true
		case "--yes":
			s.Yes = true
		case "--json":
			s.JSON = true
		case "TO":
			if s.Target != "" {
				return errAt(p.toks[p.i-1].Pos, "TO appears twice")
			}
			t, err := p.take("TO", "<playbook|dir>")
			if err != nil {
				return err
			}
			if t.Text == "" {
				return errAt(t.Pos, "TO needs <playbook|dir>")
			}
			s.Target = t.Text
		default:
			t := p.toks[p.i]
			if !t.Quoted && strings.HasPrefix(t.Text, "--") {
				return nil // an unknown flag: the caller reports it
			}
			s.Files = append(s.Files, t.Text)
			p.i++
		}
	}
	p.note("<file>")
	p.kw("--dry-run", "--yes", "--json")
	if len(s.Files) == 0 {
		return p.fail("APPLY needs <file>")
	}
	return nil
}

// include reads INCLUDE '<path>'. Which files may be included, and how a
// relative path resolves, is the caller's question: this package reads no
// files.
func (p *parser) include(s *Stmt) *Error {
	t, err := p.take("INCLUDE", "'<path>'")
	if err != nil {
		return err
	}
	if t.Text == "" {
		return errAt(t.Pos, "INCLUDE needs a path")
	}
	s.Files = []string{t.Text}
	return nil
}

// clauses reads clauses with one until the statement ends.
func (p *parser) clauses(s *Stmt, one func() (*Clause, *Error), min int) *Error {
	for !p.atEnd() {
		c, err := one()
		if err != nil {
			return err
		}
		s.Clauses = append(s.Clauses, *c)
	}
	p.note(p.starters...)
	if len(s.Clauses) < min {
		return p.fail(fmt.Sprintf("%s %s needs at least one clause", s.Verb, s.Object))
	}
	return nil
}

func (p *parser) envClause() (*Clause, *Error) {
	c := &Clause{Pos: p.pos()}
	switch p.kw(envStarters...) {
	case "":
		return nil, p.unexpected()
	case "SET":
		p.kw("VAR")
		return c, p.set(c)
	case "BLOCK":
		p.kw("VAR")
		c.Kind = BlockVar
		keys, err := p.keys("BLOCK", false)
		c.Keys = keys
		return c, err
	case "UNSET":
		p.kw("VAR")
		c.Kind = UnsetVar
		keys, err := p.keys("UNSET", true)
		c.Keys = keys
		return c, err
	case "DESCRIPTION":
		c.Kind = Description
		if p.atEnd() {
			p.note("'<text>'")
			return nil, p.fail("DESCRIPTION needs '<text>'")
		}
		c.Arg = p.toks[p.i].Text
		p.i++
		p.quiet = true
		return c, nil
	}
	return nil, nil
}

func (p *parser) playbookClause() (*Clause, *Error) {
	c := &Clause{Pos: p.pos()}
	if hint := removedClauseHint(p); hint != "" {
		return nil, p.fail(hint)
	}
	switch w := p.kw(alterPlaybookStarters...); w {
	case "":
		return nil, p.unexpected()
	case "USE":
		return c, p.useList(c)
	case "ADD", "DROP":
		switch p.kw("ENV", "MARKETPLACE", "PLUGIN", "MCP", "SKILL", "MODEL") {
		case "ENV":
			if w == "ADD" {
				return c, p.addEnvRest(c)
			}
			return c, p.envListRest(c, w)
		case "MARKETPLACE":
			return c, p.marketplace(c, w)
		case "PLUGIN":
			return c, p.plugin(c, w)
		case "MCP":
			return c, p.mcpServer(c, w)
		case "SKILL":
			return c, p.skill(c, w)
		case "MODEL":
			return c, p.pickerModel(c, w)
		}
		return nil, p.fail(w + " takes ENV, MARKETPLACE, PLUGIN, MCP SERVER, SKILL or MODEL")
	case "REPLACE":
		return c, p.replaceEnv(c)
	case "RESET":
		c.Kind = ResetProperties
		return c, p.playbookProperties(c, "RESET", false)
	case "SET":
		switch {
		case p.atProperty():
			// k = 'v', …: a property whose key may share a word with a
			// clause keyword (model, ADD MODEL).
			c.Kind = SetProperties
			return c, p.playbookProperties(c, "SET", true)
		case p.atVarPair():
			// SET MODEL=glm-5.3: a variable that lost its VAR, never the
			// model property (keys are lowercase).
			k, _, _ := strings.Cut(p.toks[p.i].Text, "=")
			return nil, p.fail(k + " is not a playbook property; a variable is SET VAR " + k + "=<value>")
		case p.at("IF"):
			p.i++
			if p.kw("UNSET") == "" {
				return nil, p.fail("expected UNSET after IF: SET IF UNSET <key> = '<value>', …")
			}
			c.Kind, c.IfUnset = SetProperties, true
			return c, p.ifUnsetProperties(c)
		case p.at("ISOLATED"):
			return nil, p.fail(removedLogin)
		case p.at("AGENT"):
			return nil, p.fail(removedSetAgent)
		case p.at("SANDBOX"):
			if p.i++; p.atEnd() || p.isStarter() {
				return nil, errAt(c.Pos, removedSetSandbox)
			}
			return nil, errAt(c.Pos, removedSandboxKey)
		case p.at("STATUSLINE"):
			p.i++
			switch {
			case p.at("PREVIOUS"):
				return nil, errAt(c.Pos, removedPrevious)
			case p.at("REFRESH"):
				return nil, errAt(c.Pos, removedRefresh)
			}
			return nil, errAt(c.Pos, removedStatusline)
		case p.at("MODEL"):
			if p.i++; p.at("PICKER") {
				return nil, errAt(c.Pos, removedPicker)
			}
			return nil, errAt(c.Pos, removedSetModel)
		}
		switch p.kw("VAR") {
		case "":
			// Not a clause keyword: the playbook's properties, k = 'v', ….
			// Another keyword here (SET SECRET HELPER) is a clause of
			// another object, never a property.
			if p.atEnd() || p.isStarter() || (!p.toks[p.i].Quoted && IsKeyword(p.toks[p.i].Text)) {
				p.note(PlaybookPropertyKeys()...)
				return nil, p.fail("SET inside ALTER PLAYBOOK takes VAR or properties: <key> = '<value>' (" + propertyKeysShown(playbookPropertyTable) + ")")
			}
			c.Kind = SetProperties
			return c, p.playbookProperties(c, "SET", true)
		}
		return c, p.set(c)
	case "ALLOW", "DENY":
		if p.kw("TOOL") == "" {
			return nil, p.fail(w + " takes TOOL: " + w + " TOOL '<rule>'")
		}
		c.Kind = AllowTool
		if w == "DENY" {
			c.Kind = DenyTool
		}
		rules, err := p.toolRules(w + " TOOL")
		c.Names = rules
		return c, err
	case "BLOCK":
		if p.kw("VAR") == "" {
			return nil, p.fail("BLOCK inside ALTER PLAYBOOK takes VAR: BLOCK VAR <key>")
		}
		c.Kind = BlockVar
		keys, err := p.keys("BLOCK VAR", false)
		c.Keys = keys
		return c, err
	case "UNSET":
		switch {
		case p.at("ISOLATED"):
			return nil, p.fail(removedUnsetLogin)
		case p.at("AGENT"):
			return nil, p.fail(removedUnsetAgent)
		case p.at("SANDBOX"):
			if p.i++; p.atEnd() || p.isStarter() {
				return nil, errAt(c.Pos, removedUnsetBox)
			}
			return nil, errAt(c.Pos, removedUnsetKey)
		case p.at("STATUSLINE"):
			if p.i++; p.at("REFRESH") {
				return nil, errAt(c.Pos, removedUnsetRefresh)
			}
			return nil, errAt(c.Pos, removedUnsetStatusline)
		case p.at("MODEL"):
			if p.i++; p.at("PICKER") {
				return nil, errAt(c.Pos, removedUnsetPicker)
			}
			return nil, errAt(c.Pos, removedUnsetModel)
		}
		switch p.kw("VAR", "TOOL") {
		case "TOOL":
			c.Kind = UnsetTool
			rules, err := p.toolRules("UNSET TOOL")
			c.Names = rules
			return c, err
		case "":
			return nil, p.fail("UNSET inside ALTER PLAYBOOK takes VAR or TOOL; a property is RESET <key>")
		}
		c.Kind = UnsetVar
		keys, err := p.keys("UNSET VAR", true)
		c.Keys = keys
		return c, err
	case "RENAME":
		if p.kw("TO") == "" {
			return nil, p.fail("expected TO after RENAME")
		}
		c.Kind = RenameTo
		name, err := p.name(Playbook, true)
		c.Arg = name
		return c, err
	}
	return nil, nil
}

func (p *parser) defaultsClause() (*Clause, *Error) {
	c := &Clause{Pos: p.pos()}
	switch w := p.kw(defaultsStarters...); w {
	case "":
		return nil, p.unexpected()
	case "USE":
		return c, p.useList(c)
	case "ADD", "DROP":
		// ADD MODEL / DROP MODEL: the model picker rows every playbook's
		// launch offers (SPEC.md, "Model picker").
		if p.kw("MODEL") != "" {
			return c, p.pickerModel(c, w)
		}
		if w == "DROP" {
			if !p.at("ENV") {
				return nil, p.fail("DROP takes ENV or MODEL: DROP ENV <env> ..., DROP MODEL '<id>'")
			}
			return c, p.envList(c, w)
		}
		return c, p.addEnv(c)
	case "REPLACE":
		return c, p.replaceEnv(c)
	case "SET":
		if p.at("SECRET") {
			return nil, errAt(c.Pos, removedSetHelper)
		}
		p.defaults = true
		c.Kind = SetProperties
		return c, p.playbookProperties(c, "SET inside ALTER DEFAULTS", true)
	case "UNSET":
		if p.at("SECRET") {
			return nil, errAt(c.Pos, removedUnsetHelper)
		}
		return nil, p.fail("UNSET inside ALTER DEFAULTS is gone: RESET secret_helper")
	case "RESET":
		p.defaults = true
		c.Kind = ResetProperties
		return c, p.playbookProperties(c, "RESET", false)
	}
	return nil, nil
}

// envList reads the rest of USE ENV <env> ... or DROP ENV <env> ...
func (p *parser) envList(c *Clause, verb string) *Error {
	if p.kw("ENV") == "" {
		return p.fail(verb + " takes ENV: " + verb + " ENV <env> ...")
	}
	return p.envListRest(c, verb)
}

func (p *parser) envListRest(c *Clause, verb string) *Error {
	c.Kind = UseEnv
	if verb == "DROP" {
		c.Kind = DropEnv
	}
	// USE ENV '': the explicit empty list, as launcher = '' is no launcher.
	// On the command line '' reaches cpb as an empty word, or as the two
	// quotes themselves when they were quoted again; no set name has quotes.
	if verb == "USE" && !p.atEnd() && (p.toks[p.i].Text == "" || (!p.toks[p.i].Quoted && p.toks[p.i].Text == "''")) {
		p.i++
		p.quiet = true
		if !p.atEnd() && !p.isStarter() {
			return p.fail("USE ENV '' is the empty list and takes no other set")
		}
		c.Names = nil
		return nil
	}
	names, err := p.envNames(verb + " ENV")
	c.Names = names
	return err
}

func (p *parser) addEnv(c *Clause) *Error {
	if p.kw("ENV") == "" {
		return p.fail("ADD takes ENV or MODEL: ADD ENV <env>, ADD MODEL '<id>'")
	}
	return p.addEnvRest(c)
}

func (p *parser) addEnvRest(c *Clause) *Error {
	c.Kind = AddEnv
	name, err := p.name(Env, false)
	if err != nil {
		return err
	}
	c.Names = []string{name}
	c.Where = Last
	switch w := p.kw("FIRST", "LAST", "BEFORE", "AFTER"); w {
	case "FIRST", "LAST":
		c.Where = Where(w)
	case "BEFORE", "AFTER":
		c.Where = Where(w)
		anchor, err := p.name(Env, false)
		if err != nil {
			return err
		}
		c.Anchor = anchor
	}
	return nil
}

// replaceEnv reads the rest of REPLACE ENV <old> WITH <new>: one env set
// swapped for another at the same position in the list.
func (p *parser) replaceEnv(c *Clause) *Error {
	if p.kw("ENV") == "" {
		return p.fail("REPLACE takes ENV: REPLACE ENV <old> WITH <new>")
	}
	c.Kind = ReplaceEnv
	old, err := p.name(Env, false)
	if err != nil {
		return err
	}
	if p.kw("WITH") == "" {
		return p.fail("expected WITH after REPLACE ENV " + old + ": REPLACE ENV <old> WITH <new>")
	}
	repl, err := p.name(Env, false)
	if err != nil {
		return err
	}
	c.Names = []string{old, repl}
	return nil
}

func (p *parser) createPlaybookClause() (*Clause, *Error) {
	c := &Clause{Pos: p.pos()}
	if hint := removedClauseHint(p); hint != "" {
		return nil, p.fail(hint)
	}
	if (p.at("ADD") || p.at("DROP") || p.at("REPLACE")) && p.i+1 < len(p.toks) && strings.EqualFold(p.toks[p.i+1].Text, "ENV") {
		return nil, p.fail(strings.ToUpper(p.toks[p.i].Text) + " ENV is for ALTER PLAYBOOK; CREATE takes the whole list: USE ENV <env> ...")
	}
	w := p.kw(createPlaybookStarters...)
	switch w {
	case "":
		return nil, p.unexpected()
	case "FROM", "BRANCH", "SUBDIR", "LINK":
		c.Kind = Kind(w)
		ph := map[string]string{"FROM": "<source>", "BRANCH": "<ref>", "SUBDIR": "<dir>", "LINK": "<dir>"}[w]
		t, err := p.source(w, ph)
		c.Arg = t.Text
		return c, err
	case "SET":
		if p.at("IF") {
			// SET IF UNSET: CREATE OR ALTER only (create checks).
			p.i++
			if p.kw("UNSET") == "" {
				return nil, p.fail("expected UNSET after IF: SET IF UNSET <key> = '<value>', …")
			}
			c.Kind, c.IfUnset = SetProperties, true
			return c, p.ifUnsetProperties(c)
		}
		c.Kind = SetProperties
		return c, p.playbookProperties(c, "SET", true)
	case "RESET":
		// Only CREATE OR ALTER takes RESET (create checks): on a playbook
		// that exists it puts keys back to the default, on a new one it is
		// a no-op, so SHOW CREATE can state every key.
		c.Kind = ResetProperties
		return c, p.playbookProperties(c, "RESET", false)
	case "USE":
		// The whole list, as USE ENV states it in ALTER. ADD, DROP and
		// REPLACE ENV edit a list that exists: they end it here, so they
		// are refused by name rather than read as env set names.
		saved := p.starters
		p.starters = append(slices.Clone(saved), "ADD", "DROP", "REPLACE")
		err := p.useList(c)
		p.starters = saved
		if err == nil && (p.at("ADD") || p.at("DROP") || p.at("REPLACE")) {
			err = p.fail(strings.ToUpper(p.toks[p.i].Text) + " ENV is for ALTER PLAYBOOK; CREATE takes the whole list: USE ENV <env> ...")
		}
		return c, err
	}
	return nil, nil
}

// credentialSubject is what a refusal says looks like a credential: the
// key by its name, or the value a plain name holds. Never the value itself.
func credentialSubject(key, value string) string {
	if credential.Key(key) && !credential.Plain(value) {
		return key
	}
	return "the value of " + key
}

// set reads the body of SET [VAR]: a list of K=V, or one K FROM '<ref>'.
// Nothing here echoes a value or a reference, nor a token that may be one.
func (p *parser) set(c *Clause) *Error {
	if p.atEnd() || p.isStarter() {
		p.note("<key>=<value>", "<key>")
		return p.fail("SET needs <key>=<value> or <key> FROM '<ref>'")
	}
	t := p.toks[p.i]
	if _, _, ok := strings.Cut(t.Text, "="); !ok {
		return p.setRef(c, t)
	}
	c.Kind = SetVar
	// The first credential-looking literal, judged once AS PLAINTEXT is known.
	var secretKey, secretSubject string
	var secretPos Pos
	for !p.atEnd() && !p.isStarter() && !p.at("AS") {
		t := p.toks[p.i]
		k, v, ok := strings.Cut(t.Text, "=")
		if !ok {
			return errAt(t.Pos, "expected <key>=<value> (a value with spaces must be quoted)")
		}
		if !keyPattern.MatchString(k) {
			return errAt(t.Pos, "invalid variable name before '='")
		}
		if err := manifest.ValidateEnvKey(k); err != nil {
			return errAt(t.Pos, err.Error())
		}
		// An unquoted trailing comma separates list items: A=1, B=2. It is
		// dropped only when another K=V follows, so a last value that
		// really ends in a comma survives. A comma after a quoted value
		// (A='x', B=2 in a file) is always the separator.
		if (t.Quoted && t.Comma || !t.Quoted && p.kvAt(p.i+1)) && strings.HasSuffix(v, ",") {
			v = strings.TrimSuffix(v, ",")
		}
		if err := manifest.ValidateEnvValue(k, v); err != nil {
			return errAt(t.Pos, err.Error())
		}
		if secretKey == "" && credential.Literal(k, v) {
			secretKey, secretSubject, secretPos = k, credentialSubject(k, v), t.Pos
		}
		c.Vars = append(c.Vars, Var{Key: k, Value: v})
		p.i++
		p.quiet = true
	}
	p.note("<key>=<value>")
	if p.kw("AS") != "" {
		if p.kw("PLAINTEXT") == "" {
			return p.fail("expected PLAINTEXT after AS")
		}
		c.Plaintext = true
	}
	// A credential is never stored as plain text by accident: it takes a
	// reference, or AS PLAINTEXT saying so. The error names the key only.
	if secretKey != "" && !c.Plaintext {
		set := "SET" // the fix must parse where it is suggested: a playbook takes SET VAR
		if slices.Equal(p.starters, alterPlaybookStarters) {
			set = "SET VAR"
		}
		return errAt(secretPos, fmt.Sprintf("%s looks like a credential: use %s %s FROM '<ref>' (needs a secret helper), "+
			"or add AS PLAINTEXT to store the literal knowingly", secretSubject, set, secretKey))
	}
	p.note(p.starters...)
	return nil
}

// at reports whether the next token is the unquoted keyword w.
// atVarPair reports a variable's K=V (or K = V) where a property pair
// belongs: a key in capitals, then =.
func (p *parser) atVarPair() bool {
	if p.atEnd() || p.toks[p.i].Quoted {
		return false
	}
	k, _, cut := strings.Cut(p.toks[p.i].Text, "=")
	if !isVarName(k) {
		return false
	}
	return cut || (p.i+1 < len(p.toks) && strings.HasPrefix(p.toks[p.i+1].Text, "="))
}

func (p *parser) at(w string) bool {
	return !p.atEnd() && !p.toks[p.i].Quoted && strings.EqualFold(p.toks[p.i].Text, w)
}

func (p *parser) kvAt(i int) bool {
	if i >= len(p.toks) {
		return false
	}
	t := p.toks[i]
	if !t.Quoted {
		for _, w := range p.starters {
			if strings.EqualFold(t.Text, w) {
				return false
			}
		}
	}
	return strings.Contains(t.Text, "=")
}

func (p *parser) setRef(c *Clause, t Token) *Error {
	if !keyPattern.MatchString(t.Text) {
		return errAt(t.Pos, "SET needs <key>=<value> or <key> FROM '<ref>'")
	}
	if err := manifest.ValidateEnvKey(t.Text); err != nil {
		return errAt(t.Pos, err.Error())
	}
	p.i++
	p.quiet = true // what follows the key may be a value typed where FROM belongs
	// The key is not named: a key-shaped word (ghp_..., a bare token) is
	// just as likely a secret pasted where K=V belongs.
	if p.kw("FROM") == "" {
		return p.fail("expected FROM after the key: SET <key>=<value>, or SET <key> FROM '<ref>'")
	}
	if p.atEnd() {
		p.note("'<ref>'")
		return p.fail("FROM needs '<ref>'")
	}
	r := p.toks[p.i]
	if !manifest.LooksLikeRef(r.Text) {
		return errAt(r.Pos, "not a secret reference: use a scheme form such as 'keychain:<service>' or 'op://<vault>/<item>/<field>' (the value itself is never stored)")
	}
	if err := manifest.ValidateCPBRef(r.Text); err != nil {
		return errAt(r.Pos, err.Error())
	}
	// Keys whose value cpb itself reads never take a reference, at any
	// layer (manifest.RefRefusedKeys).
	if err := manifest.ValidateRefKey(t.Text); err != nil {
		return errAt(t.Pos, err.Error())
	}
	p.i++
	p.quiet = true
	c.Kind = SetRef
	c.Vars = []Var{{Key: t.Text, Ref: r.Text}}
	if p.at("AS") {
		return p.fail("AS PLAINTEXT applies to literal values, not to a reference")
	}
	return nil
}

// validate checks what the parser cannot see one clause at a time:
// repetition, contradictions and missing companions.
func validate(s *Stmt) *Error {
	seen := map[Kind]Pos{}
	keys := map[string]bool{}
	envs := map[string]bool{}
	once := map[Kind]bool{
		Description: true, UseEnv: true, UseAccount: true, RenameTo: true,
		Launcher: true, NoLauncher: true, DefaultLauncher: true, From: true, Branch: true, Subdir: true, Link: true,
		SetHelper: true, UnsetHelper: true, SetAgent: true, UnsetAgent: true,
		SetStatusline: true, UnsetStatusline: true, SetModel: true, UnsetModel: true,
		SetModelPicker: true, UnsetModelPickerMode: true,
		SetStatuslineRefresh: true, UnsetStatuslineRefresh: true,
	}
	settings := map[string]bool{}
	for _, c := range Flatten(s.Clauses) {
		if _, dup := seen[c.Kind]; dup && once[c.Kind] {
			return errAt(c.Pos, string(c.Kind)+" appears twice")
		}
		for _, v := range c.Settings {
			// A property may be set or deleted in several SET and RESET
			// clauses, but each key once.
			if c.Kind == SetProperties || c.Kind == ResetProperties || c.Kind == SetAccount || c.Kind == ResetAccount {
				if settings["property "+v.Key] {
					return errAt(c.Pos, v.Key+" is named twice in one statement")
				}
				settings["property "+v.Key] = true
				continue
			}
			name := "sandbox." + v.Key
			if settings[name] {
				return errAt(c.Pos, name+" appears twice; one statement changes a setting once")
			}
			settings[name] = true
		}
		seen[c.Kind] = c.Pos
		var ks []string
		for _, v := range c.Vars {
			ks = append(ks, v.Key)
		}
		for _, k := range append(ks, c.Keys...) {
			if keys[k] {
				return errAt(c.Pos, k+" appears twice; one statement changes a variable once")
			}
			keys[k] = true
		}
		names := c.Names
		if c.Kind == ReplaceEnv && names[0] == names[1] {
			names = names[:1] // REPLACE ENV a WITH a: no change, not a repetition
		}
		for _, n := range names {
			what := map[Kind]string{AddMarketplace: "marketplace", DropMarketplace: "marketplace",
				AddPlugin: "plugin", DropPlugin: "plugin", AddMCP: "MCP server", DropMCP: "MCP server",
				AllowTool: "tool rule", DenyTool: "tool rule", UnsetTool: "tool rule",
				AddSkill: "skill", DropSkill: "skill", AddModel: "model", DropModel: "model", UseAccount: "account"}[c.Kind]
			if what == "" {
				what = "env set"
			}
			if envs[what+" "+n] {
				return errAt(c.Pos, what+" "+n+" appears twice")
			}
			envs[what+" "+n] = true
		}
		if c.Kind == AddEnv && c.Anchor == c.Names[0] {
			return errAt(c.Pos, "ADD ENV "+c.Anchor+" cannot be placed relative to itself")
		}
	}
	pairs := [][2]Kind{{Launcher, NoLauncher}, {From, Link}, {SetHelper, UnsetHelper}, {SetAgent, UnsetAgent},
		{SetStatusline, UnsetStatusline}, {SetModel, UnsetModel}, {SetModelPicker, UnsetModelPickerMode},
		{SetStatuslineRefresh, UnsetStatuslineRefresh}, {SetStatuslineRefresh, UnsetStatusline},
		{SetStatusline, SetStatuslineRefresh}, {UnsetStatusline, UnsetStatuslineRefresh}}
	// Pairs are judged clause by clause: a SET IF UNSET is one clause, and
	// its pairs never conflict with each other (mergeStatusline).
	top := map[Kind]bool{}
	for _, c := range s.Clauses {
		top[c.Kind] = true
	}
	for _, pr := range pairs {
		a, b := top[pr[0]], top[pr[1]]
		if a && b {
			return errAt(s.Pos, string(pr[0])+" and "+string(pr[1])+" cannot be combined")
		}
	}
	// A sandbox shares no login with the machine: sandbox.always = true
	// needs login = 'isolated', which it never sets on its own. A CREATE
	// says so in the same statement; an ALTER is checked against the
	// playbook too, when it runs.
	if pos, on := sandboxAlwaysOn(Flatten(s.Clauses)); on {
		login, ok := PropertyValue(Flatten(s.Clauses), "login")
		switch {
		case ok && login == "shared":
			return errAt(pos, "sandbox.always = true cannot be combined with login = 'shared': a sandbox shares no login with the machine")
		case s.Verb == Create && login != "isolated":
			return errAt(pos, "a sandboxed playbook's login is isolated: SET sandbox.always = true, login = 'isolated'")
		}
	}
	if s.Verb == Create && s.Object == Playbook {
		_, from := seen[From]
		_, link := seen[Link]
		// A linked playbook's manifest and settings.json are the target's:
		// of the properties, only its launcher is this registry's.
		if link {
			// Flatten: a property inside SET IF UNSET is refused like one
			// outside it, before anything is linked.
			for _, c := range Flatten(s.Clauses) {
				if c.Kind == UseEnv || c.Kind == UseAccount {
					return errAt(c.Pos, string(c.Kind)+" does not apply to LINK: a linked playbook's manifest belongs to the target")
				}
				if keys := c.deleteKeys(); keys != nil && c.Kind != DefaultLauncher {
					return errAt(c.Pos, keys[0]+" does not apply to LINK: a linked playbook's manifest and settings.json belong to the target")
				}
				key := map[Kind]string{SetModel: "model", SetAgent: "agent", SetStatusline: "statusline.command",
					SetStatuslineRefresh: "statusline.refresh", SetModelPicker: "model_picker.mode"}[c.Kind]
				switch c.Kind {
				case SetProperties:
					key = c.Settings[0].Key
				case SetSandboxKeys:
					key = "sandbox." + c.Settings[0].Key
				}
				if key != "" {
					return errAt(c.Pos, key+" does not apply to LINK: a linked playbook's manifest and settings.json belong to the target")
				}
			}
		}
		for _, k := range []Kind{Branch, Subdir} {
			if pos, ok := seen[k]; ok && !from {
				e := errAt(pos, string(k)+" needs FROM <source>")
				// Unfinished rather than wrong: FROM may still follow, so
				// completion keeps offering it. LINK rules it out.
				e.AtEnd = !link
				return e
			}
		}
	}
	if s.Verb == Create && s.Object == Env {
		if pos, ok := seen[UnsetVar]; ok {
			return errAt(pos, "UNSET has nothing to forget in a new env set")
		}
	}
	if s.Object == Account && (s.Verb == Create || s.Verb == Alter) {
		return validateAccount(s)
	}
	return nil
}

// marketplace reads the rest of ADD MARKETPLACE m FROM '<source>' or
// DROP MARKETPLACE m.
func (p *parser) marketplace(c *Clause, verb string) *Error {
	c.Kind = AddMarketplace
	if verb == "DROP" {
		c.Kind = DropMarketplace
	}
	if p.atEnd() {
		p.note("<marketplace>")
		return p.fail(verb + " MARKETPLACE needs <marketplace>")
	}
	t := p.toks[p.i]
	if manifest.ValidateSetName(t.Text) != nil {
		return errAt(t.Pos, "invalid marketplace name: use letters, digits, dots, dashes and underscores")
	}
	p.i++
	c.Names = []string{t.Text}
	if verb == "DROP" {
		return nil
	}
	if p.kw("FROM") == "" {
		return p.fail("ADD MARKETPLACE needs FROM '<source>'")
	}
	src, err := p.source("FROM", "'<source>'")
	if err != nil {
		return err
	}
	if _, serr := MarketplaceSource(src.Text); serr != nil {
		return errAt(src.Pos, serr.Error())
	}
	if RelativeSource(src.Text) && !p.file {
		return errAt(src.Pos, "a relative directory source resolves against its playbook file; on the command line, use '/abs/path' or '~/path'")
	}
	c.Arg = src.Text
	return nil
}

// plugin reads the rest of ADD PLUGIN p@m or DROP PLUGIN p@m.
func (p *parser) plugin(c *Clause, verb string) *Error {
	c.Kind = AddPlugin
	if verb == "DROP" {
		c.Kind = DropPlugin
	}
	if p.atEnd() {
		p.note("<plugin>@<marketplace>")
		return p.fail(verb + " PLUGIN needs <plugin>@<marketplace>")
	}
	t := p.toks[p.i]
	if _, _, ok := PluginID(t.Text); !ok {
		return errAt(t.Pos, "a plugin id is <plugin>@<marketplace>, each part letters, digits, dots, dashes and underscores")
	}
	p.i++
	c.Names = []string{t.Text}
	return nil
}

var agentPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+(:[A-Za-z0-9_.-]+)?$`)

// agent reads the rest of SET AGENT '<agent>': a bare agent name or a
// plugin-namespaced one, stored as typed.
// ValidAgent reports whether SET AGENT accepts a: <name> or <plugin>:<name>.
func ValidAgent(a string) bool { return agentPattern.MatchString(a) }

// PluginID splits a plugin id, <plugin>@<marketplace>.
func PluginID(id string) (plugin, marketplace string, ok bool) {
	plugin, marketplace, ok = strings.Cut(id, "@")
	if !ok || manifest.ValidateSetName(plugin) != nil || manifest.ValidateSetName(marketplace) != nil {
		return "", "", false
	}
	return plugin, marketplace, true
}

// Source kinds of ADD MARKETPLACE, named as Claude Code's settings.json
// names them.
const (
	SourceGitHub    = "github"
	SourceGit       = "git"
	SourceDirectory = "directory"
)

var (
	githubRepo = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
	// A branch or tag name, as a marketplace ref: no leading '-' (it would
	// read as a flag), no '..', no trailing '/'.
	githubRef = regexp.MustCompile(`^[A-Za-z0-9_.][A-Za-z0-9_./+-]*$`)
	// What a commit looks like: Claude Code clones a marketplace by branch
	// or tag only, so a SHA would be written and then fail at session start.
	commitSHA = regexp.MustCompile(`^[0-9a-fA-F]{7,40}$`)
)

// LooksLikeCommit reports a ref of 7 to 40 hex characters: a commit SHA,
// which Claude Code cannot clone a marketplace at.
func LooksLikeCommit(ref string) bool { return commitSHA.MatchString(ref) }

// GitHubSource splits 'github:<owner>/<repo>' with an optional
// '#<ref>' or '@<ref>' (a branch or tag; v3.27.0) into the repository and
// the ref, "" when there is none. A ref that looks like a commit SHA is
// refused: Claude Code cannot pin a marketplace to one.
func GitHubSource(src string) (repo, ref string, err error) {
	rest, ok := strings.CutPrefix(src, "github:")
	if !ok {
		return "", "", errors.New("not a github source")
	}
	repo = rest
	if i := strings.IndexAny(rest, "#@"); i >= 0 {
		repo, ref = rest[:i], rest[i+1:]
		if ref == "" || !githubRef.MatchString(ref) || strings.Contains(ref, "..") || strings.HasSuffix(ref, "/") {
			return "", "", errors.New("a github source is 'github:<owner>/<repo>', optionally with '#<branch or tag>'")
		}
		if LooksLikeCommit(ref) {
			return "", "", errors.New("Claude Code clones marketplaces by branch or tag; a commit cannot be pinned: use a tag at that commit")
		}
	}
	if !githubRepo.MatchString(repo) {
		return "", "", errors.New("a github source is 'github:<owner>/<repo>', optionally with '#<branch or tag>'")
	}
	return repo, ref, nil
}

// MarketplaceSource classifies an ADD MARKETPLACE source by its shape only:
// 'github:<owner>/<repo>' (with an optional #<ref> or @<ref>), a git URL (https://… or git@…), or a directory
// ('/abs/path' or '~/path'). Anything else is refused. The error never
// quotes the source: a URL may carry a token.
func MarketplaceSource(src string) (string, error) {
	switch {
	case strings.HasPrefix(src, "github:"):
		if _, _, err := GitHubSource(src); err != nil {
			return "", err
		}
		return SourceGitHub, nil
	case strings.HasPrefix(src, "https://"):
		u, err := url.Parse(src)
		if err != nil || u.Host == "" {
			return "", errors.New("not a valid git URL")
		}
		if u.User != nil {
			return "", errors.New("a source URL carrying credentials is refused: a playbook's settings.json is not a secret store")
		}
		return SourceGit, nil
	case strings.HasPrefix(src, "git@"):
		return SourceGit, nil
	case strings.HasPrefix(src, "/"), strings.HasPrefix(src, "~/"), RelativeSource(src):
		return SourceDirectory, nil
	}
	return "", errors.New("unsupported marketplace source: use 'github:<owner>/<repo>[#<ref>]', a git URL (https://… or git@…), or a directory ('/abs/path', '~/path', or in a playbook file './path')")
}

// RelativeSource reports a directory source written relative to its
// playbook file ('./…' or '../…'). APPLY resolves it against the file's
// directory before the statement runs; the command line refuses it.
func RelativeSource(src string) bool {
	return strings.HasPrefix(src, "./") || strings.HasPrefix(src, "../")
}

// credentialHeaders are header names that always carry a credential.
var credentialHeaders = map[string]bool{"authorization": true, "proxy-authorization": true, "cookie": true}

// CredentialHeader reports whether an MCP header must take a reference.
func CredentialHeader(name string) bool {
	return credentialHeaders[strings.ToLower(name)] || manifest.LooksLikeSecretKey(strings.ReplaceAll(name, "-", "_"))
}

// mcpServer reads the rest of ADD MCP SERVER n <target> [<part> ...] or
// DROP MCP SERVER n. A credential in VAR or HEADER takes a reference:
// AS PLAINTEXT is not accepted here, because the literal would be written
// into Claude Code's config.
func (p *parser) mcpServer(c *Clause, verb string) *Error {
	if p.kw("SERVER") == "" {
		return p.fail(verb + " MCP takes SERVER: " + verb + " MCP SERVER <name>")
	}
	c.Kind = AddMCP
	if verb == "DROP" {
		c.Kind = DropMCP
	}
	if p.atEnd() {
		p.note("<server>")
		return p.fail(verb + " MCP SERVER needs <server>")
	}
	t := p.toks[p.i]
	if manifest.ValidateSetName(t.Text) != nil {
		return errAt(t.Pos, "invalid MCP server name: use letters, digits, dots, dashes and underscores")
	}
	p.i++
	c.Names = []string{t.Text}
	if verb == "DROP" {
		return nil
	}
	m := &MCP{}
	c.MCP = m
	switch p.kw("COMMAND", "URL") {
	case "":
		return p.fail("ADD MCP SERVER needs COMMAND '<command>' or URL '<url>'")
	case "COMMAND":
		cmd, err := p.take("COMMAND", "'<command>'")
		if err != nil {
			return err
		}
		if cmd.Text == "" {
			return errAt(cmd.Pos, "COMMAND needs a command")
		}
		m.Command = cmd.Text
		if p.kw("ARGS") != "" {
			for !p.atEnd() && !p.mcpPartOrStarter() {
				arg := p.toks[p.i]
				if !arg.Quoted && arg.Comma && arg.Text == "," {
					// A lone comma in a file ('a' , 'b') only separates, as
					// in list(); argv words carry no Comma and pass as given.
					p.i++
					continue
				}
				if arg.Quoted && arg.Comma {
					// 'a', in a file: the comma after the quotes separates.
					arg.Text = strings.TrimSuffix(arg.Text, ",")
				}
				m.Args = append(m.Args, arg.Text)
				p.i++
			}
			if len(m.Args) == 0 {
				p.note("'<arg>'")
				return p.fail("ARGS needs at least one '<arg>'")
			}
		}
	case "URL":
		u, err := p.take("URL", "'<url>'")
		if err != nil {
			return err
		}
		if !strings.HasPrefix(u.Text, "https://") && !strings.HasPrefix(u.Text, "http://") {
			return errAt(u.Pos, "URL needs an http:// or https:// address")
		}
		if pu, perr := url.Parse(u.Text); perr != nil || pu.User != nil {
			return errAt(u.Pos, "a URL carrying credentials is refused: put them in a HEADER … FROM '<ref>'")
		}
		m.URL = u.Text
		if p.kw("TRANSPORT") != "" {
			if p.kw("SSE") == "" {
				return p.fail("TRANSPORT takes SSE (a remote server is HTTP otherwise)")
			}
			m.SSE = true
		}
	}
	for {
		switch p.kw("VAR", "HEADER") {
		case "VAR":
			if m.URL != "" {
				return errAt(p.toks[p.i-1].Pos, "VAR applies to a COMMAND server; a remote server (URL) takes HEADER")
			}
			if err := p.mcpEnv(m); err != nil {
				return err
			}
		case "HEADER":
			if m.URL == "" {
				return errAt(p.toks[p.i-1].Pos, "HEADER applies to a remote server (URL), not a COMMAND")
			}
			if err := p.mcpHeader(m); err != nil {
				return err
			}
		default:
			p.note(p.starters...)
			return nil
		}
	}
}

// mcpPartOrStarter reports whether the next word ends an ARGS list.
func (p *parser) mcpPartOrStarter() bool {
	return p.at("VAR") || p.at("HEADER") || p.isStarter()
}

func (p *parser) mcpEnv(m *MCP) *Error {
	if p.atEnd() || p.mcpPartOrStarter() {
		p.note("<key>=<value>", "<key>")
		return p.fail("VAR needs <key>=<value> or <key> FROM '<ref>'")
	}
	t := p.toks[p.i]
	k, v, isKV := strings.Cut(t.Text, "=")
	if !isKV {
		if !keyPattern.MatchString(t.Text) {
			return errAt(t.Pos, "VAR needs <key>=<value> or <key> FROM '<ref>'")
		}
		p.i++
		p.quiet = true
		if p.kw("FROM") == "" {
			return p.fail("expected FROM after the key: VAR <key>=<value>, or VAR <key> FROM '<ref>'")
		}
		r, err := p.take("FROM", "'<ref>'")
		if err != nil {
			return err
		}
		if !manifest.LooksLikeRef(r.Text) {
			return errAt(r.Pos, "not a secret reference: use a scheme form such as 'keychain:<service>'")
		}
		if err := manifest.ValidateCPBRef(r.Text); err != nil {
			return errAt(r.Pos, err.Error())
		}
		m.Env = append(m.Env, Var{Key: t.Text, Ref: r.Text})
		return nil
	}
	for !p.atEnd() && !p.mcpPartOrStarter() {
		t := p.toks[p.i]
		k, v, isKV = strings.Cut(t.Text, "=")
		if !isKV {
			return errAt(t.Pos, "expected <key>=<value> (a value with spaces must be quoted)")
		}
		if !keyPattern.MatchString(k) {
			return errAt(t.Pos, "invalid variable name before '='")
		}
		// In a file only, as in SET: a comma after a quoted value always
		// separates, an unquoted one only before another K=V. Words from
		// argv carry no Comma, so the command line keeps 'A=ends,' as is.
		if t.Comma && (t.Quoted || p.kvAt(p.i+1)) {
			v = strings.TrimSuffix(v, ",")
		}
		if credential.Literal(k, v) {
			return errAt(t.Pos, fmt.Sprintf("%s looks like a credential: on an MCP server it takes a reference, VAR %s FROM '<ref>' (a literal would be written into Claude Code's config)", credentialSubject(k, v), k))
		}
		m.Env = append(m.Env, Var{Key: k, Value: v})
		p.i++
		p.quiet = true
	}
	return nil
}

func (p *parser) mcpHeader(m *MCP) *Error {
	n, err := p.take("HEADER", "'<name>'")
	if err != nil {
		return err
	}
	if n.Text == "" || strings.ContainsAny(n.Text, ": \t\r\n") {
		return errAt(n.Pos, "a header name is one word, without ':'")
	}
	if p.kw("FROM") != "" {
		r, err := p.take("FROM", "'<ref>'")
		if err != nil {
			return err
		}
		if !manifest.LooksLikeRef(r.Text) {
			return errAt(r.Pos, "not a secret reference: use a scheme form such as 'keychain:<service>'")
		}
		if err := manifest.ValidateCPBRef(r.Text); err != nil {
			return errAt(r.Pos, err.Error())
		}
		m.Headers = append(m.Headers, Var{Key: n.Text, Ref: r.Text})
		return nil
	}
	carries := errAt(n.Pos, fmt.Sprintf("header %s carries a credential: it takes a reference, HEADER '%s' FROM '<ref>' (the whole value, e.g. 'Bearer …')", n.Text, n.Text))
	if CredentialHeader(n.Text) {
		return carries
	}
	v, err := p.take("HEADER", "'<value>'")
	if err != nil {
		return err
	}
	if credential.Begun(v.Text) || credential.Shape(v.Text) != "" {
		return carries
	}
	p.quiet = true
	m.Headers = append(m.Headers, Var{Key: n.Text, Value: v.Text})
	return nil
}

// toolRules reads the rules of ALLOW / DENY / UNSET TOOL: Claude Code's own
// permission syntax, stored as typed (quote a rule with spaces).
func (p *parser) toolRules(what string) ([]string, *Error) {
	return p.list(what, "'<rule>'", func(t Token) *Error {
		if t.Text == "" || strings.ContainsAny(t.Text, "\r\n") {
			return errAt(t.Pos, what+" takes a rule such as 'Bash(git status)' or 'mcp__server'")
		}
		return nil
	})
}

// pickerModel reads the rest of ADD MODEL '<id>' [LABEL '…'] [DESCRIPTION
// '…'] [BEHAVES AS '<id>'] or DROP MODEL '<id>'.
func (p *parser) pickerModel(c *Clause, w string) *Error {
	c.Kind = AddModel
	if w == "DROP" {
		c.Kind = DropModel
	}
	if err := p.oneWord(c, w+" MODEL", "'<id>'", true); err != nil {
		return err
	}
	c.Names = []string{c.Arg}
	if w == "DROP" {
		return nil
	}
	row := &PickerRow{Model: c.Arg}
	c.Row = row
	for {
		at := p.pos()
		var dst **string
		what := ""
		switch p.kw("LABEL", "DESCRIPTION", "BEHAVES") {
		case "LABEL":
			dst, what = &row.Label, "LABEL"
		case "DESCRIPTION":
			dst, what = &row.Description, "DESCRIPTION"
		case "BEHAVES":
			if p.kw("AS") == "" {
				return p.fail("BEHAVES takes AS: BEHAVES AS '<model>'")
			}
			dst, what = &row.BehavesAs, "BEHAVES AS"
		default:
			return nil
		}
		if *dst != nil {
			return errAt(at, what+" appears twice")
		}
		t, err := p.take(what, "'<text>'")
		if err != nil {
			return err
		}
		if strings.ContainsAny(t.Text, "\r\n") || (what == "BEHAVES AS" && (t.Text == "" || strings.ContainsAny(t.Text, " \t"))) {
			return errAt(t.Pos, what+" needs a one-line value")
		}
		v := t.Text
		*dst = &v
	}
}

// oneWord reads the one argument of SET STATUSLINE / SET MODEL; a model id
// has no whitespace.
func (p *parser) oneWord(c *Clause, what, placeholder string, noSpace bool) *Error {
	t, err := p.take(what, placeholder)
	if err != nil {
		return err
	}
	if t.Text == "" || strings.ContainsAny(t.Text, "\r\n") || (noSpace && strings.ContainsAny(t.Text, " \t")) {
		return errAt(t.Pos, what+" needs "+placeholder)
	}
	c.Arg = t.Text
	return nil
}

// Skill source kinds.
const (
	SkillDirectory = "directory"
	SkillGit       = "git"
)

// SkillSource classifies an ADD SKILL source by its shape: a directory
// ('/abs', '~/path', or in a playbook file './path' or '../path'), or a git
// source (https://, http://, git@, file://, or github:<owner>/<repo>).
func SkillSource(src string) (string, error) {
	switch {
	case strings.HasPrefix(src, "/"), strings.HasPrefix(src, "~/"), RelativeSource(src):
		return SkillDirectory, nil
	case strings.HasPrefix(src, "https://"), strings.HasPrefix(src, "http://"), strings.HasPrefix(src, "file://"):
		if u, err := url.Parse(src); err != nil || u.User != nil {
			return "", errors.New("a git URL carrying credentials is refused")
		}
		return SkillGit, nil
	case strings.HasPrefix(src, "git@"):
		return SkillGit, nil
	case strings.HasPrefix(src, "github:"):
		if !githubRepo.MatchString(strings.TrimPrefix(src, "github:")) {
			return "", errors.New("a github source is 'github:<owner>/<repo>'")
		}
		return SkillGit, nil
	}
	return "", errors.New("unsupported skill source: use a directory ('/abs/dir', '~/dir', or in a playbook file './dir') or a git source (https://…, git@…, github:<owner>/<repo>)")
}

// skill reads the rest of ADD SKILL n FROM <source> [BRANCH b] [SUBDIR d]
// or DROP SKILL n.
func (p *parser) skill(c *Clause, verb string) *Error {
	c.Kind = AddSkill
	if verb == "DROP" {
		c.Kind = DropSkill
	}
	if p.atEnd() {
		p.note("<skill>")
		return p.fail(verb + " SKILL needs <skill>")
	}
	t := p.toks[p.i]
	if manifest.ValidateSetName(t.Text) != nil {
		return errAt(t.Pos, "invalid skill name: use letters, digits, dots, dashes and underscores")
	}
	p.i++
	c.Names = []string{t.Text}
	if verb == "DROP" {
		return nil
	}
	if p.kw("FROM") == "" {
		return p.fail("ADD SKILL needs FROM <source>")
	}
	src, err := p.source("FROM", "<source>")
	if err != nil {
		return err
	}
	kind, serr := SkillSource(src.Text)
	if serr != nil {
		return errAt(src.Pos, serr.Error())
	}
	if RelativeSource(src.Text) && !p.file {
		return errAt(src.Pos, "a relative directory resolves against its playbook file; on the command line, use '/abs/dir' or '~/dir'")
	}
	sk := &Skill{From: src.Text}
	c.Skill = sk
	for {
		switch w := p.kw("BRANCH", "SUBDIR"); w {
		case "":
			return nil
		default:
			if kind != SkillGit {
				return errAt(p.toks[p.i-1].Pos, w+" applies to a git source; a directory is linked as it is")
			}
			t, err := p.source(w, "<"+strings.ToLower(w)+">")
			if err != nil {
				return err
			}
			if w == "BRANCH" {
				sk.Branch = t.Text
			} else {
				sk.Subdir = t.Text
			}
		}
	}
}
