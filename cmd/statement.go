package cmd

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"

	"github.com/ramazanpolat/claude-playbooks/internal/account"
	"github.com/ramazanpolat/claude-playbooks/internal/auth"
	"github.com/ramazanpolat/claude-playbooks/internal/config"
	"github.com/ramazanpolat/claude-playbooks/internal/credential"
	"github.com/ramazanpolat/claude-playbooks/internal/envset"
	"github.com/ramazanpolat/claude-playbooks/internal/grammar"
	"github.com/ramazanpolat/claude-playbooks/internal/manifest"
	"github.com/ramazanpolat/claude-playbooks/internal/playbook"
	"github.com/ramazanpolat/claude-playbooks/internal/settings"
	"github.com/ramazanpolat/claude-playbooks/internal/shell"
)

// Statements (SPEC.md) are recognised before cobra runs, so
// cobra never parses a statement's words: a value such as OPTS=-v must not
// become a flag, and --dry-run / --json belong to the statement. Only the
// global registry flags may precede the verb.

// statementArgs returns the statement in args (os.Args[1:]) and applies any
// leading global flags, or reports false and touches nothing when args are
// not a statement.
func statementArgs(args []string) ([]string, bool) {
	var playbooksDir, launcherDir string
	i := 0
scan:
	for i < len(args) {
		switch a := args[i]; {
		case a == "--playbooks-dir" || a == "--launcher-dir":
			if i+1 >= len(args) {
				return nil, false // cobra reports the missing value
			}
			if a == "--playbooks-dir" {
				playbooksDir = args[i+1]
			} else {
				launcherDir = args[i+1]
			}
			i += 2
		case strings.HasPrefix(a, "--playbooks-dir="):
			playbooksDir = strings.TrimPrefix(a, "--playbooks-dir=")
			i++
		case strings.HasPrefix(a, "--launcher-dir="):
			launcherDir = strings.TrimPrefix(a, "--launcher-dir=")
			i++
		default:
			break scan
		}
	}
	rest := args[i:]
	if !grammar.IsStatement(rest) {
		return nil, false
	}
	if playbooksDir != "" {
		config.PlaybooksDir = playbooksDir
	}
	if launcherDir != "" {
		config.LauncherDir = launcherDir
	}
	return rest, true
}

// runStatement parses and executes one statement.
func runStatement(args []string) error {
	if words, asJSON, ok := describeArgs(args); ok {
		return runDescribe(words, asJSON)
	}
	if q, explain, asJSON, ok := selectArgs(args); ok {
		return runSelect(q, explain, asJSON)
	}
	var st *grammar.Stmt
	var err error
	if len(args) >= 1 && strings.ContainsAny(args[0], " \t\r\n") {
		if len(args) > 1 {
			// The word after it is not repeated: it may be a value.
			return errors.New("a quoted statement is the whole command line: put every word of it inside the quotes")
		}
		st, err = grammar.ParseLine(args[0])
	} else {
		st, err = grammar.ParseArgs(args)
	}
	if err != nil {
		// APPLY … --json answers in JSON even when the command line itself
		// does not parse.
		if applyJSONArgs(args) {
			return printApplyReport(&applyReport{Error: &applyErrorJSON{Message: err.Error()}}, 2)
		}
		// Plain words in quotes are a question, not a statement.
		if f := strings.Fields(args[0]); len(args) == 1 && len(f) > 1 && !grammar.IsStatement(f[:1]) {
			if grammar.AboutSecret(f) {
				return err // a misspelt CREATE SECRET: a word of it may be the value
			}
			return fmt.Errorf("%w\nNot a statement? Ask in plain words: cpb ask %s", err, shell.QuoteArg(args[0]))
		}
		return err
	}
	if st.Verb == grammar.Apply {
		return runApply(st)
	}
	r := &stmtRun{}
	err = execStatement(r, st)
	for _, w := range r.warnings {
		fmt.Fprintf(os.Stderr, "Warning: %s\n", w.message)
	}
	for _, n := range r.notes {
		fmt.Fprintf(os.Stderr, "Note: %s\n", n)
	}
	return err
}

// Outcomes a write statement reports to APPLY.
const (
	outCreated   = "created"
	outChanged   = "changed"
	outUnchanged = "unchanged"
	outDropped   = "dropped"
)

// stmtRun is one statement's execution: whether it may write, and, in an
// APPLY --dry-run, what the file's earlier statements would have written,
// so a later statement is judged against the state it would really meet.
type stmtRun struct {
	dryRun  bool
	yes     bool      // APPLY --yes: confirms the file's DROP PLAYBOOKs
	dry     *dryState // in a dry run: what earlier statements would have written
	outcome string
	note    string // a dry run's detail, e.g. what a drop would delete
	// warnings are reported, never errors: e.g. a source that drifted.
	warnings []stmtWarning
	// actions: in a dry run, what a real run would do beyond the
	// playbook's own files (APPLY --json).
	actions []planAction
	helper  helperState // in a dry run: the helper earlier statements would set
	// backedUp marks the files of plain config directories a run already
	// backed up (TO '<dir>'): each is backed up once, before its first write.
	backedUp map[string]bool
	// exists: the ALTER being run is CREATE OR ALTER's SET list on a
	// playbook that exists, so "unchanged" says that it exists.
	exists bool
	// notes are told on stderr after the result, never errors: e.g. a
	// model id pinned to one release (notePinned).
	notes []string
}

// stmtWarning is one warning a statement raises, with its code for APPLY
// --json. A statement may raise several.
type stmtWarning struct{ code, message string }

func (r *stmtRun) warn(code, message string) {
	r.warnings = append(r.warnings, stmtWarning{code, message})
}

// checkRefs checks a statement's references against the helper in effect
// at this point of the run.
func (r *stmtRun) checkRefs(clauses []grammar.Clause) error {
	return checkRefsWith(r.helper, clauses)
}

// say prints a statement's report; a dry run prints only APPLY's summary.
// lockRegistry takes the registry lock for a statement that writes. A
// dry run only reads, and creates nothing, not even the lock file.
func (r *stmtRun) lockRegistry() (func(), error) {
	if r.dryRun {
		return func() {}, nil
	}
	return lockRegistry()
}

func (r *stmtRun) say(head string, lines []string) {
	if !r.dryRun {
		report(head, lines)
	}
}

func execStatement(r *stmtRun, st *grammar.Stmt) error {
	err := execStatementOnce(r, st)
	if err == nil {
		r.notePinned(st)
	}
	return err
}

func execStatementOnce(r *stmtRun, st *grammar.Stmt) error {
	switch {
	case st.Dir != "":
		return dirStatement(r, st)
	case st.Object == grammar.Env && st.Write():
		return envStatement(r, st)
	case st.Object == grammar.Secret:
		return createSecretStatement(st)
	case st.Object == grammar.Account && st.Write():
		return accountStatement(r, st)
	case st.Verb == grammar.Alter && st.Object == grammar.Defaults:
		return defaultsStatement(r, st)
	case st.Verb == grammar.Create && st.Object == grammar.Playbook:
		return createPlaybookStatement(r, st)
	case st.Verb == grammar.Drop && st.Object == grammar.Playbook:
		return dropPlaybookStatement(r, st)
	case st.Verb == grammar.Alter && st.Object == grammar.Playbook:
		// SET IF UNSET first: what applies of it may be the launcher.
		st, err := r.resolveIfUnset(st)
		if err != nil {
			return err
		}
		if lifecycle(st) {
			if launcherWithOthers(st) {
				return alterPlaybookWithLauncher(r, st)
			}
			return alterPlaybookLifecycle(r, st)
		}
		return playbookStatement(r, st)
	}
	return readStatement(st)
}

func envStatement(r *stmtRun, st *grammar.Stmt) error {
	playbooksDir := config.ResolvePlaybooksDir()
	dir := envset.Dir(playbooksDir)

	unlock, err := r.lockRegistry()
	if err != nil {
		return err
	}
	defer unlock()

	p, err := r.profile(dir, st.Name)
	if err != nil {
		return err
	}
	// CREATE ... IF NOT EXISTS on an existing set writes nothing, so its
	// references are not checked: the helper is not even asked.
	if !(st.Verb == grammar.Create && p != nil && st.IfNotExists) {
		if err := r.checkRefs(st.Clauses); err != nil {
			return err
		}
	}
	switch st.Verb {
	case grammar.Create:
		if p != nil && st.IfNotExists {
			r.outcome = outUnchanged
			r.say("ENV "+st.Name+" already exists; unchanged", nil)
			return nil
		}
		if p != nil && !st.OrReplace {
			return fmt.Errorf("env set %q already exists: change it with ALTER ENV %s, or use CREATE OR REPLACE ENV / CREATE ENV IF NOT EXISTS", st.Name, st.Name)
		}
		old := p
		p = &envset.Set{Name: st.Name, Set: map[string]string{}}
		lines := applyVarClauses(&p.Set, &p.Refs, &p.Block, &p.Description, st.Clauses)
		return r.writeProfile(dir, old, p, "Replaced", "ENV "+st.Name, lines)

	case grammar.Alter:
		if p == nil {
			return fmt.Errorf("no env set %q: create it with CREATE ENV %s", st.Name, st.Name)
		}
		old := cloneProfile(p)
		if p.Set == nil {
			p.Set = map[string]string{}
		}
		lines := applyVarClauses(&p.Set, &p.Refs, &p.Block, &p.Description, st.Clauses)
		return r.writeProfile(dir, old, p, "Altered", "ENV "+st.Name, lines)
	}

	// DROP ENV
	if p == nil {
		if st.IfExists {
			r.outcome = outUnchanged
			r.say("No env set "+st.Name+"; nothing to drop", nil)
			return nil
		}
		return fmt.Errorf("no env set %q", st.Name)
	}
	users, bad, err := r.envUsers(playbooksDir)
	if err != nil {
		return err
	}
	// A playbook that cannot be read may use the set: dropping it could
	// leave that playbook naming a set that is gone.
	if len(bad) > 0 {
		return fmt.Errorf("cannot drop env set %q: a playbook that cannot be read may use it: %w", st.Name, &playbook.UnreadableError{List: bad})
	}
	if u := users[st.Name]; len(u) > 0 {
		return fmt.Errorf("env set %q is used by %s: detach it first with ALTER PLAYBOOK <playbook> DROP ENV %s", st.Name, strings.Join(u, ", "), st.Name)
	}
	// An unreadable marker refuses the drop: the set may be one every
	// launch depends on.
	defaults, err := r.defaultsList(dir)
	if err != nil {
		return fmt.Errorf("cannot read DEFAULTS: %w", err)
	}
	if isRegistryDefault(dir, defaults, st.Name) {
		return fmt.Errorf("env set %q is in DEFAULTS: remove it first with ALTER DEFAULTS DROP ENV %s", st.Name, st.Name)
	}
	r.outcome = outDropped
	if r.dryRun {
		r.recordProfile(st.Name, nil)
		return nil
	}
	if err := envset.Delete(dir, st.Name); err != nil {
		return err
	}
	fmt.Printf("Dropped ENV %s\n", st.Name)
	return nil
}

// writeProfile writes an env set unless nothing changed or this is a dry
// run, and records the outcome. old is nil for a new set; changed is the
// report's verb when it existed ("Replaced", "Altered").
func (r *stmtRun) writeProfile(dir string, old, p *envset.Set, changed, what string, lines []string) error {
	switch {
	case old == nil:
		r.outcome = outCreated
	case profileEqual(old, p):
		r.outcome = outUnchanged
		r.say(what+" unchanged", nil)
		return nil
	default:
		r.outcome = outChanged
	}
	if r.dryRun {
		r.recordProfile(p.Name, p)
		return nil
	}
	if err := envset.Write(dir, p); err != nil {
		return fmt.Errorf("cannot write env set: %w", err)
	}
	head := changed + " " + what
	if r.outcome == outCreated {
		head = "Created " + what
	}
	r.say(head, lines)
	return nil
}

func defaultsStatement(r *stmtRun, st *grammar.Stmt) error {
	dir := envset.Dir(config.ResolvePlaybooksDir())

	var listClauses, helperClauses, accountClauses, pickerClauses, failoverClauses []grammar.Clause
	for _, c := range st.Clauses {
		switch c.Kind {
		case grammar.SetProperties, grammar.ResetProperties:
			failoverClauses = append(failoverClauses, c)
		case grammar.SetHelper, grammar.UnsetHelper:
			helperClauses = append(helperClauses, c)
		case grammar.UseAccount:
			accountClauses = append(accountClauses, c)
		case grammar.AddModel, grammar.DropModel:
			pickerClauses = append(pickerClauses, c)
		default:
			listClauses = append(listClauses, c)
		}
	}

	// A helper that is cpb itself is refused before anything is written:
	// cpb is not a secret helper, and leaving the setting unset is what
	// uses cpb's default helper.
	for _, c := range helperClauses {
		if c.Kind != grammar.SetHelper {
			continue
		}
		path := c.Arg
		if !filepath.IsAbs(path) {
			if p, err := lookHelper(path); err == nil {
				path = p
			}
		}
		if helperIsCPB(path) {
			return fmt.Errorf("secret helper %q is cpb itself, and cpb is not a secret helper; DEFAULTS were not changed. Leave secret_helper unset (ALTER DEFAULTS RESET secret_helper) so cpb's default helper is used", c.Arg)
		}
	}

	unlock, err := r.lockRegistry()
	if err != nil {
		return err
	}
	defer unlock()

	// Everything is decided before anything is written.
	var names, lines, current []string
	write := envset.WriteDefaultsUnchecked
	if len(listClauses) > 0 {
		current, err = r.defaultsList(dir)
		if err != nil {
			// A broken marker can still be replaced outright: USE ENV
			// states the whole list and needs nothing from the old one.
			if listClauses[0].Kind != grammar.UseEnv {
				return fmt.Errorf("DEFAULTS cannot be read (%v); replace the list with ALTER DEFAULTS USE ENV …", err)
			}
			current = nil
		}
		if names, lines, err = r.applyEnvList(dir, current, listClauses); err != nil {
			return err
		}
		// Removing needs no profile to be readable, which matters exactly
		// when one is broken; adding checks every name.
		for _, c := range listClauses {
			if c.Kind == grammar.UseEnv || c.Kind == grammar.AddEnv || c.Kind == grammar.ReplaceEnv {
				write = envset.WriteDefaults
			}
		}
	}

	// The DEFAULTS account: one, or none.
	accountDir := account.Dir(config.ResolvePlaybooksDir())
	var defAccount, curAccount string
	if len(accountClauses) > 0 {
		var line string
		if defAccount, line, err = r.defaultsAccountClause(accountDir, accountClauses[0]); err != nil {
			return err
		}
		if curAccount, err = r.defaultAccount(accountDir); err != nil {
			curAccount = "\x00unreadable" // replaced outright
		}
		if defAccount != curAccount {
			lines = append(lines, line)
		}
	}
	accountSame := len(accountClauses) == 0 || defAccount == curAccount

	// The DEFAULTS model rows (SPEC.md, "Model picker").
	root := config.ResolvePlaybooksDir()
	var picker *settings.Object
	pickerSame := true
	if len(pickerClauses) > 0 {
		cur, err := r.defaultsPicker(root)
		if err != nil {
			return fmt.Errorf("the DEFAULTS model rows cannot be read: %w", err)
		}
		var pickerLines []string
		var changed bool
		if picker, pickerLines, changed, err = applyDefaultsPicker(cur, pickerClauses); err != nil {
			return err
		}
		pickerSame = !changed
		lines = append(lines, pickerLines...)
	}

	// DEFAULTS' account failover (failover_settings.go).
	var failoverNew failoverDefaults
	failoverSame := true
	if len(failoverClauses) > 0 {
		cur, err := readFailoverDefaults(root)
		if r.dry != nil && r.dry.defaultsFailover != nil {
			cur = *r.dry.defaultsFailover
		}
		if err != nil {
			return fmt.Errorf("DEFAULTS' failover settings cannot be read: %w", err)
		}
		var failoverLines []string
		if failoverNew, failoverLines, err = applyFailoverDefaults(root, cur, failoverClauses, r.requireAccount); err != nil {
			return err
		}
		failoverSame = len(failoverLines) == 0
		lines = append(lines, failoverLines...)
	}

	// DEFAULTS' label_vars (label_vars.go).
	var labelVarsNew []string
	labelVarsSame := true
	if len(failoverClauses) > 0 {
		cur, err := readLabelVarsDefaults(root)
		if err != nil {
			return fmt.Errorf("DEFAULTS' label_vars cannot be read: %w", err)
		}
		next, named, err := labelVarsAfter(cur, failoverClauses)
		if err != nil {
			return fmt.Errorf("DEFAULTS: %w", err)
		}
		if named && !slices.Equal(next, cur) {
			labelVarsNew, labelVarsSame = next, false
			lines = append(lines, labelVarsLine(next))
		}
	}

	// Unchanged when the list and the helper setting would stay as they are.
	listSame := len(listClauses) == 0 || slices.Equal(current, names)
	helperSame := true
	for _, c := range helperClauses {
		h, _ := os.ReadFile(filepath.Join(dir, envset.SecretHelperFile))
		stored := strings.TrimSpace(string(h))
		helperSame = (c.Kind == grammar.SetHelper && stored == c.Arg) || (c.Kind == grammar.UnsetHelper && stored == "")
	}
	switch {
	case listSame && helperSame && accountSame && pickerSame && failoverSame && labelVarsSame:
		r.outcome = outUnchanged
		r.say("DEFAULTS unchanged", nil)
		return nil
	case r.dryRun:
		r.outcome = outChanged
		for _, c := range helperClauses {
			r.helper = r.helper.after(c)
		}
		if len(listClauses) > 0 {
			r.recordDefaults(names)
		}
		if len(accountClauses) > 0 && r.dry != nil {
			r.dry.defaultAccount, r.dry.hasDefaultAccount = defAccount, true
		}
		if !pickerSame {
			r.recordDefaultsPicker(picker)
		}
		if !failoverSame && r.dry != nil {
			r.dry.defaultsFailover = &failoverNew
		}
		return nil
	}
	r.outcome = outChanged

	// The helper setting is written first and restored if the list write
	// then fails, so the statement applies whole or not at all.
	restore := func() {}
	for _, c := range helperClauses {
		path := filepath.Join(dir, envset.SecretHelperFile)
		old, rerr := os.ReadFile(path)
		existed := rerr == nil
		restore = func() {
			if existed {
				_ = manifest.WritePrivate(path, old, 0o600)
			} else {
				_ = os.Remove(path)
			}
		}
		if c.Kind == grammar.SetHelper {
			if err := envset.SetSecretHelper(dir, c.Arg); err != nil {
				return fmt.Errorf("cannot store the secret helper: %w", err)
			}
			lines = append(lines, "secret helper  "+c.Arg)
		} else {
			if err := envset.ClearSecretHelper(dir); err != nil {
				return fmt.Errorf("cannot remove the secret helper: %w", err)
			}
			lines = append(lines, "secret helper  (none)")
		}
		if v, ok := os.LookupEnv(envset.SecretHelperEnv); ok && v != "" {
			lines = append(lines, "(note: "+envset.SecretHelperEnv+" is set in this environment and overrides the setting here)")
		}
	}
	if len(listClauses) > 0 {
		if err := write(dir, names); err != nil {
			restore()
			return fmt.Errorf("cannot write DEFAULTS: %w", err)
		}
	}
	if len(accountClauses) > 0 && !accountSame {
		if err := account.WriteDefault(accountDir, defAccount); err != nil {
			restore()
			return fmt.Errorf("cannot write the DEFAULTS account: %w", err)
		}
	}
	if !pickerSame {
		if err := writeDefaultsPicker(root, picker); err != nil {
			restore()
			return fmt.Errorf("cannot write the DEFAULTS model rows: %w", err)
		}
	}
	if !failoverSame {
		if err := writeFailoverDefaults(root, failoverNew); err != nil {
			restore()
			return fmt.Errorf("cannot write DEFAULTS' failover settings: %w", err)
		}
	}
	if !labelVarsSame {
		if err := writeLabelVarsDefaults(root, labelVarsNew); err != nil {
			restore()
			return fmt.Errorf("cannot write DEFAULTS' label_vars: %w", err)
		}
	}
	r.say("Altered DEFAULTS", lines)
	return nil
}

func playbookStatement(r *stmtRun, st *grammar.Stmt) error {
	if err := r.checkRefs(st.Clauses); err != nil {
		return err
	}
	playbooksDir := config.ResolvePlaybooksDir()
	dir := envset.Dir(playbooksDir)

	unlock, err := r.lockRegistry()
	if err != nil {
		return err
	}
	defer unlock()

	// A playbook an earlier statement of a dry run created (or renamed to)
	// is not on disk yet: it starts as a new one would, with no manifest.
	known, exists := r.playbookState(st.Name)
	var pb *playbook.Playbook
	if !known || exists {
		found, err := playbook.Find(playbooksDir, st.Name)
		if err != nil {
			return err
		}
		pb = found
	}
	switch {
	case known && !exists:
		return fmt.Errorf("unknown playbook %q (dropped earlier in the file)", st.Name)
	case pb == nil && !(known && exists):
		return fmt.Errorf("unknown playbook %q. `cpb SHOW PLAYBOOKS` lists them", st.Name)
	}
	var m *manifest.Manifest
	if pb != nil {
		// A linked playbook's manifest is shared with every registration of
		// the target directory, so its environment is not changed here.
		if info, lerr := os.Lstat(pb.RootPath); lerr == nil && info.Mode()&os.ModeSymlink != 0 {
			if pluginClauses(st.Clauses) || mcpClauses(st.Clauses) || skillClauses(st.Clauses) {
				return fmt.Errorf("cannot change the plugins, MCP servers or settings of %q: it is linked, and its %s belongs to the target", st.Name, settings.FileName)
			}
			return fmt.Errorf("cannot change the environment of %q: it is linked, and its %s is shared with the target. Edit the target's manifest directly if you really mean it", st.Name, manifest.FileName)
		}
		m = pb.Manifest
	}
	// Plugins and the agent: planned against the current state before
	// anything is written, so a statement that cannot run writes nothing.
	// A playbook an earlier statement of a dry run created has none yet.
	var (
		steps       []pluginStep
		pluginLines []string
		sf          *settings.File
		agentLines  []string
		agentChange bool
	)
	if pluginClauses(st.Clauses) {
		cfg := r.configDir(st.Name, pb)
		if plansPluginCommands(st.Clauses) {
			var w *pluginWorld
			if r.dry != nil {
				w = r.dry.worlds[st.Name]
			}
			if w == nil {
				if cfg == "" { // created earlier in this dry run: nothing installed yet
					w = &pluginWorld{markets: map[string]cliMarketplace{}, plugins: map[string]bool{}}
				} else if w, err = readPluginWorld(cfg); err != nil {
					return err
				}
				if r.dry != nil { // later statements see what this one would do
					r.dry.worlds[st.Name] = w
				}
			}
			if steps, pluginLines, err = planPlugins(w, st.Clauses); err != nil {
				return err
			}
			if err := checkClaudeForPlugins(steps); err != nil {
				return err
			}
		}
		if cfg == "" {
			sf = &settings.File{Root: settings.NewObject()}
		} else if sf, err = settings.Load(cfg); err != nil {
			return err
		}
		if r.dry != nil { // settings.json as earlier statements of the dry run left it
			if raw, ok := r.dry.settings[st.Name]; ok {
				if sf.Root, err = settings.ParseObject(raw); err != nil {
					return err
				}
			}
		}
		r.warnMarketplaceRef(st.Clauses)
		if agentLines, agentChange, err = applySettings(sf, st.Clauses); err != nil {
			return err
		}
	}
	if m == nil {
		m = &manifest.Manifest{Name: st.Name}
	}
	var disk *manifest.Env
	if pb != nil && pb.Manifest != nil {
		disk = pb.Manifest.Env
	}
	m.Env = r.playbookEnv(st.Name, disk)
	before := cloneEnv(m.Env)
	if m.Env == nil {
		m.Env = &manifest.Env{}
	}
	if m.Env.Set == nil {
		m.Env.Set = map[string]string{}
	}
	profiles, lines, err := r.applyEnvList(dir, m.Env.Sets, st.Clauses)
	if err != nil {
		return err
	}
	m.Env.Sets = profiles
	accounts, accountLines, err := r.applyAccountList(account.Dir(playbooksDir), m.Env.Accounts, st.Clauses)
	if err != nil {
		return err
	}
	m.Env.Accounts = accounts
	lines = append(lines, accountLines...)
	lines = append(lines, applyVarClauses(&m.Env.Set, &m.Env.Refs, &m.Env.Block, nil, st.Clauses)...)
	// MCP servers: planned against the playbook's .claude.json; their
	// secret references land in this same layer, under derived variables.
	var mcp *mcpPlan
	beforeMCP := cloneMCP(r.mcpRecords(st.Name, m))
	if mcpClauses(st.Clauses) {
		state, err := r.mcpState(st.Name, r.configDir(st.Name, pb))
		if err != nil {
			return err
		}
		if mcp, err = planMCP(state, beforeMCP, st.Clauses); err != nil {
			return err
		}
		if err := r.checkRefs(mcp.checkRefs); err != nil {
			return err
		}
		m.MCP = cloneMCP(beforeMCP)
		mcp.applyToManifest(m, false)
		lines = append(lines, mcp.lines...)
	}
	if m.Env.Empty() {
		m.Env = nil
	}
	// The [sandbox] block, in the same manifest write.
	wasIsolated := r.isolated(st.Name, m)
	wasSandboxed := r.sandboxed(st.Name, m)
	if r.dry != nil {
		// What earlier statements of the dry run left, not the disk.
		if sb, ok := r.dry.sandboxes[st.Name]; ok {
			m.Sandbox = cloneSandbox(sb)
		}
	}
	beforeSandbox := cloneSandbox(m.Sandbox)
	sandbox, alwaysOn, sandboxLines, err := planSandbox(m.Sandbox, st.Clauses)
	if err != nil {
		return err
	}
	sandboxChange := !reflect.DeepEqual(beforeSandbox, sandbox)
	m.Sandbox = sandbox
	lines = append(lines, sandboxLines...)
	// The login setting: isolated_login, in the same manifest write.
	nowIsolated, loginLines, err := r.planIsolatedLogin(st.Name, m, r.configDir(st.Name, pb), st.Clauses)
	if err != nil {
		return err
	}
	// A sandbox shares nothing with ~/.claude: sandbox.always = true needs
	// the login isolated, already or by this statement. It never isolates
	// it on its own.
	if alwaysOn && !nowIsolated {
		return fmt.Errorf("PLAYBOOK %s: a sandboxed playbook's login is isolated: SET sandbox.always = true, login = 'isolated'", st.Name)
	}
	loginChange := nowIsolated != wasIsolated
	m.IsolatedLogin = nowIsolated
	lines = append(lines, loginLines...)
	// model_picker_defaults, in the same manifest write.
	wasExcluded := r.pickerDefaultsExcluded(st.Name, m)
	nowExcluded := wasExcluded
	if v, ok := grammar.PropertyValue(st.Clauses, "model_picker_defaults"); ok {
		nowExcluded = v == manifest.ModelPickerDefaultsExcluded
	}
	pickerDefaultsChange := nowExcluded != wasExcluded
	m.ModelPickerDefaults = ""
	if nowExcluded {
		m.ModelPickerDefaults = manifest.ModelPickerDefaultsExcluded
	}
	if pickerDefaultsChange {
		if nowExcluded {
			lines = append(lines, "model_picker_defaults  excluded: a launch offers no DEFAULTS model row")
		} else {
			lines = append(lines, "model_picker_defaults  inherited: a launch offers the DEFAULTS model rows")
		}
	}
	// failover (SPEC.md, "Account failover"), in the same manifest write.
	wasFailover := r.failover(st.Name, m)
	nowFailover := wasFailover
	if v, ok := grammar.PropertyValue(st.Clauses, "failover"); ok {
		nowFailover = v
	}
	failoverChange := nowFailover != wasFailover
	m.Failover = ""
	if nowFailover != failoverInherited {
		m.Failover = nowFailover
	}
	if failoverChange {
		lines = append(lines, "failover  "+nowFailover+failoverMeaning(nowFailover))
	}
	// label_vars (SPEC.md, "Session labels"), in the same manifest write.
	beforeLabelVars := r.labelVars(st.Name, m)
	nowLabelVars, named, err := labelVarsAfter(beforeLabelVars, st.Clauses)
	if err != nil {
		return fmt.Errorf("PLAYBOOK %s: %w", st.Name, err)
	}
	labelVarsChange := named && !slices.Equal(nowLabelVars, beforeLabelVars)
	m.LabelVars = nowLabelVars
	if labelVarsChange {
		lines = append(lines, labelVarsLine(nowLabelVars))
	}
	envChange := !envEqual(before, m.Env)
	mcpRecordChange := mcp != nil && !reflect.DeepEqual(beforeMCP, m.MCP)
	mcpRemovals := mcp != nil && mcp.hasRemovals(beforeMCP)
	// Plugin and MCP commands and skill operations run as one list, in the
	// order their clauses are written.
	steps = append([]pluginStep(nil), steps...)
	if mcp != nil {
		steps = append(steps, mcp.steps...)
	}
	// Skills: file operations under skills/, each recorded in the manifest
	// as soon as it is done.
	var skills *skillPlan
	beforeSkills := cloneSkills(r.skillRecords(st.Name, m))
	afterSkills := beforeSkills
	if skillClauses(st.Clauses) {
		if skills, err = planSkills(r.configDir(st.Name, pb), beforeSkills, r.skillKnown(st.Name), st.Clauses); err != nil {
			return err
		}
		lines = append(lines, skills.lines...)
		afterSkills = cloneSkills(beforeSkills)
		for n, rec := range skills.records {
			if rec == nil {
				delete(afterSkills, n)
				continue
			}
			if afterSkills == nil {
				afterSkills = map[string]*manifest.SkillRecord{}
			}
			c := *rec
			afterSkills[n] = &c
		}
		if len(afterSkills) == 0 {
			afterSkills = nil
		}
	}
	skillChange := skills != nil && (len(skills.ops) > 0 || !reflect.DeepEqual(beforeSkills, afterSkills))
	if skills != nil {
		steps = append(steps, skills.steps()...)
	}
	sort.SliceStable(steps, func(i, j int) bool { return steps[i].clause < steps[j].clause })
	finishMCP := func() {
		mcp.applyToManifest(m, true)
		if m.Env.Empty() {
			m.Env = nil
		}
	}
	if !envChange && !mcpRecordChange && !mcpRemovals && !agentChange && !skillChange && !loginChange && !sandboxChange && !pickerDefaultsChange && !failoverChange && !labelVarsChange && len(steps) == 0 {
		r.outcome = outUnchanged
		head := "PLAYBOOK " + st.Name + " unchanged"
		if r.exists {
			head = "PLAYBOOK " + st.Name + " already exists; unchanged"
		}
		r.say(head, pluginLines)
		return nil
	}
	r.outcome = outChanged
	if r.dryRun {
		r.recordPlaybookEnv(st.Name, m.Env)
		if loginChange && r.dry != nil {
			r.dry.isolated[st.Name] = nowIsolated
		}
		if pickerDefaultsChange && r.dry != nil {
			r.dry.pickerExcluded[st.Name] = nowExcluded
		}
		if failoverChange && r.dry != nil {
			r.dry.failover[st.Name] = nowFailover
		}
		if labelVarsChange && r.dry != nil {
			r.dry.labelVars[st.Name] = slices.Clone(nowLabelVars)
		}
		if nowSandboxed := sandbox != nil && sandbox.Always; nowSandboxed != wasSandboxed && r.dry != nil {
			r.dry.sandboxed[st.Name] = nowSandboxed
		}
		if sandboxChange && r.dry != nil {
			r.dry.sandboxes[st.Name] = cloneSandbox(sandbox)
		}
		if mcp != nil {
			finishMCP()
			r.recordPlaybookEnv(st.Name, m.Env)
			if r.dry != nil {
				r.dry.mcpRecords[st.Name] = cloneMCP(m.MCP)
			}
		}
		if agentChange && r.dry != nil {
			r.dry.settings[st.Name], _ = sf.Root.MarshalJSON()
		}
		var cmds []string
		dir := r.configDir(st.Name, pb)
		refOf := func(v string) string {
			if m.Env != nil {
				return m.Env.Refs[v]
			}
			return ""
		}
		for _, s := range steps {
			cmds = append(cmds, s.command())
			r.actions = append(r.actions, stepActions(dir, s, refOf)...)
		}
		if skills != nil {
			r.recordSkills(st.Name, afterSkills, skills)
		}
		if len(cmds) > 0 {
			r.note = "would run: " + strings.Join(cmds, "; ")
		}
		return nil
	}
	if envChange || mcpRecordChange || loginChange || sandboxChange || pickerDefaultsChange || failoverChange || labelVarsChange {
		if err := manifest.Write(pb.RootPath, m); err != nil {
			return fmt.Errorf("cannot record the environment: %w", err)
		}
	}
	// Isolated now, not at the next launch: the link to the shared store
	// goes at once, so auth status agrees with the manifest. Sharing again
	// is left to the next launch, which links the store as it always does.
	if loginChange && nowIsolated {
		if err := auth.SyncCredentials(pb.Path); err != nil {
			r.warn(warnSharedLoginLinkKept, fmt.Sprintf("PLAYBOOK %s: isolated_login is recorded, but the link to the shared login could not be removed now (%v); the next launch removes it", st.Name, err))
		}
	}
	if skills != nil {
		// Each operation is recorded as soon as it is done, so a failure
		// leaves every finished skill recorded (a later DROP SKILL still
		// owns it) and running the statement again finishes the rest.
		cur := cloneSkills(beforeSkills)
		if cur == nil {
			cur = map[string]*manifest.SkillRecord{}
		}
		write := func(recs map[string]*manifest.SkillRecord) error {
			prev := m.Skills
			m.Skills = recs
			if err := manifest.Write(pb.RootPath, m); err != nil {
				m.Skills = prev
				return err
			}
			return nil
		}
		for i := range skills.ops {
			op := &skills.ops[i]
			op.record = func() error { return recordSkillOp(op, cur, write) }
		}
	}
	ran, err := runPluginSteps(pb.Path, steps)
	lines = append(append(lines, pluginLines...), ran...)
	if err == nil && mcpRemovals {
		// Only now that the commands succeeded: forget what is no longer used.
		finishMCP()
		if werr := manifest.Write(pb.RootPath, m); werr != nil {
			err = fmt.Errorf("cannot record the environment: %w", werr)
		}
	}
	if err == nil && skills != nil {
		if !reflect.DeepEqual(cloneSkills(m.Skills), afterSkills) {
			// Records that change without a file operation (a DROP of a
			// skill already gone).
			m.Skills = afterSkills
			if werr := manifest.Write(pb.RootPath, m); werr != nil {
				err = fmt.Errorf("cannot record the skills: %w", werr)
			}
		}
	}
	if err != nil {
		if len(lines) > 0 {
			r.say("Partly altered PLAYBOOK "+st.Name, lines)
		}
		return err
	}
	if agentChange {
		// Loaded again: the commands above rewrite settings.json.
		if sf, err = settings.Load(pb.Path); err != nil {
			return err
		}
		if _, _, err := applySettings(sf, st.Clauses); err != nil {
			return err
		}
		if err := sf.Write(); err != nil {
			return fmt.Errorf("cannot set the agent: %w", err)
		}
		lines = append(lines, agentLines...)
	}
	r.say("Altered PLAYBOOK "+st.Name, lines)
	for _, c := range st.Clauses {
		if c.Kind == grammar.BlockVar && slices.Contains(c.Keys, auth.OAuthTokenEnv) {
			fmt.Printf("Playbook %q now authenticates from stored credentials: the long-lived token is not injected and its login is left alone. Run it and /login once if it asks.\n", st.Name)
		}
	}
	return nil
}

// applyEnvList applies USE / ADD / DROP ENV to an ordered list of env sets
// and returns the new list with one report line per change. Every set a
// clause attaches must exist.
func (r *stmtRun) applyEnvList(dir string, list []string, clauses []grammar.Clause) ([]string, []string, error) {
	out := slices.Clone(list)
	var lines []string
	changed := false
	for _, c := range clauses {
		switch c.Kind {
		case grammar.UseEnv:
			for _, n := range c.Names {
				if err := r.requireEnv(dir, n); err != nil {
					return nil, nil, err
				}
			}
			out = slices.Clone(c.Names)
			changed = true
		case grammar.AddEnv:
			n := c.Names[0]
			if err := r.requireEnv(dir, n); err != nil {
				return nil, nil, err
			}
			out = dropString(out, n)
			switch c.Where {
			case grammar.First:
				out = slices.Insert(out, 0, n)
			case grammar.Before, grammar.After:
				at := slices.Index(out, c.Anchor)
				if at < 0 {
					return nil, nil, fmt.Errorf("ADD ENV %s %s %s: %s is not attached", n, c.Where, c.Anchor, c.Anchor)
				}
				if c.Where == grammar.After {
					at++
				}
				out = slices.Insert(out, at, n)
			default:
				out = append(out, n)
			}
			changed = true
		case grammar.ReplaceEnv:
			// REPLACE ENV old WITH new keeps old's position. Run twice, it
			// changes nothing the second time (old gone, new attached).
			old, repl := c.Names[0], c.Names[1]
			if err := r.requireEnv(dir, repl); err != nil {
				return nil, nil, err
			}
			oldAt, newAt := slices.Index(out, old), slices.Index(out, repl)
			switch {
			case old == repl && oldAt >= 0:
				lines = append(lines, fmt.Sprintf("%s is attached; unchanged", old))
			case oldAt >= 0 && newAt < 0:
				out[oldAt] = repl
				changed = true
			case oldAt >= 0:
				return nil, nil, fmt.Errorf("REPLACE ENV %s WITH %s: %s is already attached; DROP ENV %s, or state the list with USE ENV", old, repl, repl, old)
			case newAt >= 0:
				lines = append(lines, fmt.Sprintf("%s is not attached and %s already is; unchanged", old, repl))
			default:
				return nil, nil, fmt.Errorf("REPLACE ENV %s WITH %s: %s is not attached; ADD ENV %s attaches it", old, repl, old, repl)
			}
		case grammar.DropEnv:
			for _, n := range c.Names {
				if !slices.Contains(out, n) {
					lines = append(lines, fmt.Sprintf("%s was not attached", n))
					continue
				}
				out = dropString(out, n)
				changed = true
			}
		}
	}
	if changed {
		shown := strings.Join(out, ", ")
		if shown == "" {
			shown = "(none)"
		}
		lines = append(lines, "env sets  "+shown)
	}
	return out, lines, nil
}

func (r *stmtRun) requireEnv(dir, name string) error {
	p, err := r.profile(dir, name)
	if err != nil {
		return err
	}
	if p == nil {
		return fmt.Errorf("no env set %q: create it with CREATE ENV %s", name, name)
	}
	return nil
}

// applyVarClauses applies SET, SET … FROM, BLOCK and UNSET (and DESCRIPTION,
// when desc is not nil) to one layer and returns a report line per change.
// A key lives in exactly one of set, refs and block. Values are never
// reported; references are not secrets and are.
func applyVarClauses(set, refs *map[string]string, block *[]string, desc *string, clauses []grammar.Clause) []string {
	var lines []string
	for _, c := range clauses {
		switch c.Kind {
		case grammar.SetRef:
			for _, v := range c.Vars {
				*block = dropString(*block, v.Key)
				delete(*set, v.Key)
				if *refs == nil {
					*refs = map[string]string{}
				}
				(*refs)[v.Key] = v.Ref
				lines = append(lines, "ref       "+v.Key+" <from "+v.Ref+">")
			}
		case grammar.SetVar:
			for _, v := range c.Vars {
				*block = dropString(*block, v.Key)
				delete(*refs, v.Key)
				(*set)[v.Key] = v.Value
				line := "set       " + v.Key
				if c.Plaintext && (credential.Key(v.Key) || credential.Shape(v.Value) != "") {
					line += " (plaintext)"
				}
				lines = append(lines, line)
			}
		case grammar.BlockVar:
			for _, k := range c.Keys {
				delete(*set, k)
				delete(*refs, k)
				if !slices.Contains(*block, k) {
					*block = append(*block, k)
				}
				lines = append(lines, "blocked   "+k)
			}
		case grammar.UnsetVar:
			for _, k := range c.Keys {
				delete(*set, k)
				delete(*refs, k)
				*block = dropString(*block, k)
				lines = append(lines, "unset     "+k)
			}
		case grammar.Description:
			if desc != nil {
				*desc = c.Arg
				lines = append(lines, "described")
			}
		}
	}
	return lines
}

func report(head string, lines []string) {
	fmt.Println(head)
	for _, l := range lines {
		fmt.Println("  " + l)
	}
}

func cloneProfile(p *envset.Set) *envset.Set {
	c := *p
	c.Set, c.Refs, c.Block = maps.Clone(p.Set), maps.Clone(p.Refs), slices.Clone(p.Block)
	return &c
}

func profileEqual(a, b *envset.Set) bool {
	return a.Description == b.Description && envEqual(a.Env(), b.Env())
}

func cloneEnv(e *manifest.Env) *manifest.Env {
	if e == nil {
		return nil
	}
	return &manifest.Env{Sets: slices.Clone(e.Sets), Accounts: slices.Clone(e.Accounts), Set: maps.Clone(e.Set), Refs: maps.Clone(e.Refs), Block: slices.Clone(e.Block)}
}

// envEqual compares two blocks as a launch sees them: attached sets in
// order, and set, refs and unset as sets of entries.
func envEqual(a, b *manifest.Env) bool {
	if a.Empty() || b.Empty() {
		return a.Empty() && b.Empty()
	}
	ua, ub := slices.Clone(a.Block), slices.Clone(b.Block)
	slices.Sort(ua)
	slices.Sort(ub)
	return slices.Equal(a.Sets, b.Sets) && slices.Equal(a.Accounts, b.Accounts) && maps.Equal(a.Set, b.Set) && maps.Equal(a.Refs, b.Refs) && slices.Equal(ua, ub)
}

// dropString is list without s.
func dropString(list []string, s string) []string {
	out := list[:0:0]
	for _, v := range list {
		if v != s {
			out = append(out, v)
		}
	}
	return out
}
