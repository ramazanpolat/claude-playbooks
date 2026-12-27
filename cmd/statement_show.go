package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/ramazanpolat/claude-playbooks/internal/account"
	"github.com/ramazanpolat/claude-playbooks/internal/auth"
	"github.com/ramazanpolat/claude-playbooks/internal/config"
	"github.com/ramazanpolat/claude-playbooks/internal/envset"
	"github.com/ramazanpolat/claude-playbooks/internal/grammar"
	"github.com/ramazanpolat/claude-playbooks/internal/manifest"
	"github.com/ramazanpolat/claude-playbooks/internal/playbook"
	"github.com/ramazanpolat/claude-playbooks/internal/settings"
)

// The read statements. Their --json form is for programs (SPEC.md,
// "Output"); the release notes name every change to it. The human form may
// change; nothing should grep it.
// No value of a credential-looking key is ever printed, in either form.

// varJSON is one variable, with exactly one of value, ref, redacted or
// blocked.
type varJSON struct {
	Key       string     `json:"key"`
	Value     *string    `json:"value,omitempty"`
	Ref       *string    `json:"ref,omitempty"`
	Redacted  bool       `json:"redacted,omitempty"`
	Plaintext bool       `json:"plaintext,omitempty"`
	Blocked   bool       `json:"blocked,omitempty"`
	Layer     *layerJSON `json:"layer,omitempty"`
}

type layerJSON struct {
	Kind string `json:"kind"`
	Name string `json:"name,omitempty"`
}

type sourceJSON struct {
	URL    string  `json:"url"`
	Branch *string `json:"branch"`
	Subdir *string `json:"subdir"`
}

type playbookJSON struct {
	Name        string  `json:"name"`
	Version     *string `json:"version"`
	Description *string `json:"description"`
	Homepage    *string `json:"homepage"`
	Author      *string `json:"author"`
	Path        string  `json:"path"`
	// LastUsed is when the playbook's config directory last changed
	// (RFC3339, UTC).
	LastUsed *string     `json:"last_used"`
	Source   *sourceJSON `json:"source"`
	// Migrate is the declared migrate step ([update] migrate) that
	// cpb update runs after the new files are in place.
	Migrate  *string   `json:"migrate"`
	Linked   *string   `json:"linked"`
	Launcher *string   `json:"launcher"`
	Envs     []string  `json:"envs"`
	Vars     []varJSON `json:"vars"`
	// Sandbox is the [sandbox] table, key for key.
	Sandbox sandboxJSON `json:"sandbox"`
	// IsolatedLogin is isolated_login: no login shared with ~/.claude (a
	// sandboxed playbook is always isolated). --json says it as Login.
	IsolatedLogin bool `json:"-"`
	// Login and GlobalInstructions are the playbook's properties (SET
	// login, SET global_instructions) as they stand: each key is its field.
	Login              string `json:"login"`
	GlobalInstructions string `json:"global_instructions"`
	// ModelPickerDefaults is the model_picker_defaults property: excluded
	// keeps the DEFAULTS model rows out of the playbook's launches.
	ModelPickerDefaults string `json:"model_picker_defaults"`

	Marketplaces []marketplaceJSON `json:"marketplaces"`
	Plugins      []pluginJSON      `json:"plugins"`
	Agent        *string           `json:"agent"`
	MCPServers   []mcpServerJSON   `json:"mcp_servers"`
	Tools        toolsJSON         `json:"tools"`
	Skills       []skillJSON       `json:"skills"`
	// Statusline is the status line: statusline.command and
	// statusline.refresh are its properties, each its field.
	Statusline  statuslineJSON `json:"statusline"`
	Model       *string        `json:"model"`
	ModelPicker *pickerJSON    `json:"model_picker"`
	// Play is the [play] record of a playbook `cpb play --keep` built, null
	// for every other.
	Play *playRecordJSON `json:"play"`
	// Apply is the [apply] record of a playbook an APPLY gave name-less
	// statements, null for every other.
	Apply *applyRecordJSON `json:"apply"`
	// Account is which Claude credential a launch uses and where it comes
	// from (v4.2.0): auth_mode, token_source, token_kind, token_blocked,
	// flattened. SELECT appends them after apply.
	auth.Account
	// Accounts are the accounts the playbook may run on (USE ACCOUNT), the
	// first by default; RunsOn is the one a launch with no flags runs on,
	// "machine" for the implicit one, null when the account it names
	// cannot be resolved, or is not read (v4.2.0). Last.
	Accounts []string `json:"accounts"`
	RunsOn   *string  `json:"account"`
	// Failover is the failover property: inherited, on or off (v4.8.0).
	Failover string `json:"failover"`
	// LabelVars is the label_vars property: the names whose values a
	// launch copies into launch labels, after DEFAULTS' (v4.9.0). Last.
	LabelVars []string `json:"label_vars"`
}

// statuslineJSON is a playbook's status line (settings.json statusLine):
// the command and its refresh in whole seconds (statusLine.refreshInterval).
type statuslineJSON struct {
	Command *string `json:"command"`
	Refresh *int    `json:"refresh"`
}

// sandboxJSON is a playbook's [sandbox] table: always, then each setting,
// null or empty when unset.
type sandboxJSON struct {
	Always        bool     `json:"always"`
	Backend       *string  `json:"backend"`
	Host          *string  `json:"host"`
	Workdir       *string  `json:"workdir"`
	Mounts        []string `json:"mounts"`
	AllowNet      []string `json:"allow_net"`
	Secrets       *string  `json:"secrets"`
	ClaudeVersion *string  `json:"claude_version"`
	ShareSkills   bool     `json:"share_skills"`
}

// settings is every set key but always, as <key>=<value>, in the [sandbox]
// table's order: what SET sandbox.<key> writes.
func (v sandboxJSON) settings() []string {
	var out []string
	add := func(k string, s *string) {
		if s != nil {
			out = append(out, k+"="+*s)
		}
	}
	list := func(k string, l []string) {
		if len(l) > 0 {
			out = append(out, k+"="+strings.Join(l, ","))
		}
	}
	add("backend", v.Backend)
	add("host", v.Host)
	add("workdir", v.Workdir)
	list("mounts", v.Mounts)
	list("allow_net", v.AllowNet)
	add("secrets", v.Secrets)
	add("claude_version", v.ClaudeVersion)
	if v.ShareSkills {
		out = append(out, "share_skills=true")
	}
	return out
}

func describeSandbox(s *manifest.Sandbox) sandboxJSON {
	v := sandboxJSON{Mounts: []string{}, AllowNet: []string{}}
	if s == nil {
		return v
	}
	v.Always, v.ShareSkills = s.Always, s.ShareSkills
	v.Backend, v.Host, v.Workdir = optStr(s.Backend), optStr(s.Host), optStr(s.Workdir)
	v.Secrets, v.ClaudeVersion = optStr(s.Secrets), optStr(s.ClaudeVersion)
	v.Mounts, v.AllowNet = nonNil(s.Mounts), nonNil(s.AllowNet)
	return v
}

type playRecordJSON struct {
	Ref      string `json:"ref"`
	URL      string `json:"url"`
	SHA256   string `json:"sha256"`
	PlayedAt string `json:"played_at"`
}

type applyRecordJSON struct {
	Files     []string `json:"files"`
	To        bool     `json:"to"`
	SHA256    string   `json:"sha256"`
	AppliedAt string   `json:"applied_at"`
}

type envJSON struct {
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Vars        []varJSON `json:"vars"`
	UsedBy      []string  `json:"used_by"`
	Default     bool      `json:"default"`
}

type helperJSON struct {
	Command string `json:"command"`
	From    string `json:"from"`
}

// defaultsJSON is DEFAULTS: its env sets and its property, secret_helper,
// the command in effect, with where it comes from beside it.
type defaultsJSON struct {
	Envs []string `json:"envs"`
	// Account is the DEFAULTS account (v4.2.0); null: none, the machine's.
	Account          *string `json:"account"`
	SecretHelper     *string `json:"secret_helper"`
	SecretHelperFrom *string `json:"secret_helper_from"`
	// ModelPicker is the DEFAULTS model rows (ADD MODEL) every launch on
	// Anthropic's own API offers; null when there are none.
	ModelPicker *defaultsModelsJSON `json:"model_picker"`
	// Failover, FailoverAccounts and FailoverMaxContext are DEFAULTS'
	// account failover (v4.8.0): off or on, the accounts in order, and the
	// context cap in tokens, null for none.
	Failover           string   `json:"failover"`
	FailoverAccounts   []string `json:"failover_accounts"`
	FailoverMaxContext *int64   `json:"failover_max_context"`
	// LabelVars is DEFAULTS' label_vars (v4.9.0).
	LabelVars []string `json:"label_vars"`
	// MachineModels is the models usable on the machine's own login, as
	// patterns: null is not known, an empty list is none. Last.
	MachineModels []string `json:"machine_models"`
}

// defaultsModelsJSON is the DEFAULTS model rows: a picker's options, with
// no mode (each playbook's own picker has that).
type defaultsModelsJSON struct {
	Options []pickerRowJSON `json:"options"`
}

// withDefaultsPicker adds the DEFAULTS model rows to v.
func withDefaultsPicker(v *defaultsJSON, playbooksDir string) error {
	mp, err := readDefaultsPicker(playbooksDir)
	if err != nil {
		return fmt.Errorf("the DEFAULTS model rows cannot be read: %w", err)
	}
	if p := defaultsPickerJSON(mp); p != nil {
		v.ModelPicker = &defaultsModelsJSON{Options: p.Options}
	}
	return nil
}

// defaultsModelsLine is the DEFAULTS model rows in one human line.
func defaultsModelsLine(p *defaultsModelsJSON) string {
	if p == nil {
		return "(none)"
	}
	var rows []string
	for _, o := range p.Options {
		s := markPinned(o.Model)
		if o.Label != nil {
			s += " (" + *o.Label + ")"
		}
		rows = append(rows, s)
	}
	return strings.Join(rows, ", ")
}

func defaultsOf(names []string, h *helperJSON) defaultsJSON {
	v := defaultsJSON{Envs: nonNil(names)}
	if h != nil {
		v.SecretHelper, v.SecretHelperFrom = &h.Command, &h.From
	}
	return v
}

type explainJSON struct {
	Playbook     string      `json:"playbook"`
	Vars         []varJSON   `json:"vars"`
	SecretHelper *helperJSON `json:"secret_helper"`
	Plugins      []string    `json:"plugins"` // enabled in the playbook's settings.json
	MCPServers   []string    `json:"mcp_servers"`
	Tools        toolsJSON   `json:"tools"`
	Model        *modelJSON  `json:"model"`
	Agent        *agentJSON  `json:"agent"`
	// Route is where a launch's requests go and how it authenticates, built
	// from non-secret values and states only (v4.0.0).
	Route routeJSON `json:"route"`
	// Login and GlobalInstructions are the playbook properties the launch
	// runs with.
	Login              string `json:"login"`
	GlobalInstructions string `json:"global_instructions"`
	// ModelPickerAtLaunch is what a launch does with the DEFAULTS model
	// rows: the models it adds, or why it adds none; null when DEFAULTS
	// has none.
	ModelPickerAtLaunch *launchPickerJSON `json:"model_picker_at_launch"`
	// AccountModelPickerAtLaunch is what a launch does with its account's
	// model picker: the rows it adds and whether the account's mode decides
	// the picker, or why it adds none; null when the account has no rows
	// and no mode.
	AccountModelPickerAtLaunch *accountPickerAtLaunchJSON `json:"account_model_picker_at_launch"`
	// Account is SHOW's, flattened (v4.2.0).
	auth.Account
	// Failover is what a launch with no flags does at a usage limit
	// (v4.8.0).
	Failover failoverExplainJSON `json:"failover"`
	// UsageAtLaunch is whether a launch from here records usage through
	// cpb's status line step, and why not (v4.8.0).
	UsageAtLaunch usageAtLaunchJSON `json:"usage_at_launch"`
	// LabelVars is what a launch from here would do with each name of
	// label_vars, DEFAULTS' then the playbook's (v4.9.0): its name (by
	// length when it is not a variable's name), its label, its state and,
	// for a refused value, the kind. Last.
	LabelVars []labelVarState `json:"label_vars"`
}

// usageAtLaunchJSON is EXPLAIN's word on the status line step.
type usageAtLaunchJSON struct {
	Recorded bool    `json:"recorded"`
	Reason   *string `json:"reason"`
}

// explainUsage is what a launch of pb from the current folder does with
// its status line.
func explainUsage(pb *playbook.Playbook) statuslineStep {
	wd, _ := os.Getwd()
	return statuslineStepFor(config.ResolvePlaybooksDir(), pb.Path, wd, "0000000000000000", nil)
}

func usageAtLaunchOf(s statuslineStep) usageAtLaunchJSON {
	if s.wrapped != nil {
		return usageAtLaunchJSON{Recorded: true}
	}
	r := s.reason
	return usageAtLaunchJSON{Reason: &r}
}

// agentJSON is the agent a launch starts as, when the playbook names one.
type agentJSON struct {
	Name string `json:"name"`
	From string `json:"from"` // "playbook settings"
}

// launchPlugins is what EXPLAIN says of plugins and the agent: the enabled
// plugins, and the agent the playbook's settings.json pins. An agent that
// only a plugin names is not resolved here (that needs the plugin's own
// files); the human form says it may exist.
func launchPlugins(pb *playbook.Playbook) ([]string, *agentJSON) {
	v := describePlaybook(pb)
	enabled := []string{}
	for _, p := range v.Plugins {
		if p.Enabled {
			enabled = append(enabled, p.ID)
		}
	}
	if v.Agent == nil {
		return enabled, nil
	}
	return enabled, &agentJSON{Name: *v.Agent, From: "playbook settings"}
}

func printLaunchPlugins(plugins []string, agent *agentJSON) {
	fmt.Printf("Plugins: %s\n", listOrNone(plugins))
	switch {
	case agent != nil:
		fmt.Printf("Agent: %s (%s)\n", agent.Name, agent.From)
	case len(plugins) > 0:
		fmt.Println("Agent: not set by the playbook (an enabled plugin may name one)")
	default:
		fmt.Println("Agent: (none)")
	}
}

// effectiveLauncher is the command that runs pb, the one a pilot types: the
// launcher its manifest records (LAUNCHER), else the launcher named after
// the playbook when it is in place (CREATE PLAYBOOK writes it unless told
// the empty launcher; its only record is the link itself), "" for none. A recorded
// launcher is reported as recorded, as SHOW CREATE writes it back.
func effectiveLauncher(pb *playbook.Playbook) string {
	if pb.Manifest != nil && pb.Manifest.Launcher != "" {
		return pb.Manifest.Launcher
	}
	if hasNameLauncher(pb.Name) {
		return pb.Name
	}
	return ""
}

func readStatement(st *grammar.Stmt) error {
	if st.Verb == grammar.Show && st.ShowCreate {
		return showCreate(st)
	}
	playbooksDir := config.ResolvePlaybooksDir()
	dir := envset.Dir(playbooksDir)
	switch {
	case st.Verb == grammar.Explain:
		return explainPlaybook(playbooksDir, dir, st)
	case st.Object == grammar.Playbook:
		pb, err := playbook.Require(playbooksDir, st.Name)
		if err != nil {
			return err
		}
		v := describePlaybook(pb)
		if st.JSON {
			return printJSON(v)
		}
		var values map[string]string
		if pb.Manifest != nil && pb.Manifest.Env != nil {
			values = pb.Manifest.Env.Set
		}
		printPlaybook(v, values)
		return nil
	case st.Object == grammar.Playbooks:
		pbs, bad, err := playbook.Scan(playbooksDir)
		if err != nil {
			return err
		}
		all := make([]playbookJSON, 0, len(pbs))
		for _, pb := range pbs {
			all = append(all, describePlaybook(pb))
		}
		if st.JSON {
			if err := printJSON(all); err != nil {
				return err
			}
		} else {
			printPlaybooks(all)
		}
		return leftOut(bad)
	case st.Object == grammar.Sessions:
		return showSessions(st)
	case st.Object == grammar.Usage:
		return showUsage(st)
	case st.Object == grammar.AskHistory, st.Object == grammar.AskRecord:
		return showAskStore(playbooksDir, st)
	case st.Object == grammar.Env, st.Object == grammar.Envs:
		return showEnvs(playbooksDir, dir, st)
	case st.Object == grammar.Account, st.Object == grammar.Accounts:
		return showAccounts(playbooksDir, st)
	case st.Object == grammar.Defaults:
		names, err := envset.Defaults(dir)
		if err != nil {
			return fmt.Errorf("DEFAULTS cannot be read: %w", err)
		}
		helper, err := helperInEffect(dir)
		if err != nil {
			return err
		}
		v := defaultsOf(names, helper)
		def, err := account.Default(account.Dir(playbooksDir))
		if err != nil {
			return fmt.Errorf("the DEFAULTS account cannot be read: %w", err)
		}
		v.Account = optStr(def)
		if err := withDefaultsPicker(&v, playbooksDir); err != nil {
			return err
		}
		if err := withFailoverDefaults(&v, playbooksDir); err != nil {
			return err
		}
		if err := withLabelVarsDefaults(&v, playbooksDir); err != nil {
			return err
		}
		if st.JSON {
			return printJSON(v)
		}
		printLabels([][2]string{{"Env sets", listOrNone(v.Envs)}, {"Account", deref(v.Account, account.Machine+" (none set)")}, {"Secret helper", humanHelper(helper)},
			{"Model picker", defaultsModelsLine(v.ModelPicker)}, {"Failover", failoverDefaultsLine(v)}, {"Label vars", labelVarsShown(v.LabelVars)}, {"Machine models", modelsWord(v.MachineModels)}})
		return nil
	}
	return fmt.Errorf("cannot run %s", st.String())
}

func describePlaybook(pb *playbook.Playbook) playbookJSON {
	v := playbookJSON{Name: pb.Name, Path: pb.Path, Envs: []string{}, Accounts: []string{}, Vars: []varJSON{}, Sandbox: describeSandbox(nil),
		Marketplaces: []marketplaceJSON{}, Plugins: []pluginJSON{}, MCPServers: describeMCP(pb.Path, pb.Manifest),
		Skills: describeSkills(pb.Manifest)}
	if pb.Manifest != nil && pb.Manifest.Play != nil {
		p := pb.Manifest.Play
		v.Play = &playRecordJSON{Ref: p.Ref, URL: p.URL, SHA256: p.SHA256, PlayedAt: p.PlayedAt}
	}
	if pb.Manifest != nil && pb.Manifest.Apply != nil {
		a := pb.Manifest.Apply
		v.Apply = &applyRecordJSON{Files: nonNil(a.Files), To: a.To, SHA256: a.SHA256, AppliedAt: a.AppliedAt}
	}
	// What the playbook's settings.json declares; an unreadable file shows
	// none rather than failing the whole SHOW.
	if sf, err := settings.Load(pb.Path); err == nil {
		if mps, plugins, agent, err := pluginState(sf.Root); err == nil {
			// Shown masked: a settings.json written by hand may carry a
			// credential in a source URL.
			for i := range mps {
				mps[i].Source = json.RawMessage(redactSourceURL(string(mps[i].Source)))
			}
			v.Marketplaces, v.Plugins, v.Agent = mps, plugins, agent
		}
		v.Tools, v.Statusline.Command, v.Model = settingsExtras(sf.Root)
		v.ModelPicker = readPicker(sf.Root)
		v.Statusline.Refresh = statuslineRefresh(sf.Root)
	}
	if !pb.LastUsed.IsZero() {
		v.LastUsed = strPtr(rfc3339(pb.LastUsed))
	}
	root := pb.RootPath
	if root == "" {
		root = pb.Path
	}
	if info, err := os.Lstat(root); err == nil && info.Mode()&os.ModeSymlink != 0 {
		if target, err := os.Readlink(root); err == nil {
			v.Linked = &target
		}
	}
	v.Launcher = optStr(effectiveLauncher(pb))
	v.Login = "shared"
	v.GlobalInstructions, _ = globalInstructionsStateOf(pb.Path)
	v.ModelPickerDefaults = grammar.PlaybookPropertyDefault("model_picker_defaults")
	v.Failover = failoverInherited
	if pb.Manifest != nil && pb.Manifest.Failover != "" {
		v.Failover = pb.Manifest.Failover
	}
	v.LabelVars = []string{}
	if pb.Manifest != nil {
		v.LabelVars = append(v.LabelVars, labelVarsShownList(pb.Manifest.LabelVars)...)
	}
	if pb.Manifest.ExcludesModelPickerDefaults() {
		v.ModelPickerDefaults = manifest.ModelPickerDefaultsExcluded
	}
	m := pb.Manifest
	if m == nil {
		// it still runs on an account: machine, or the DEFAULTS one
		describeAccountOf(&v, pb)
		return v
	}
	v.Version, v.Description, v.Homepage, v.Author = optStr(m.Version), optStr(m.Description), optStr(m.Homepage), optStr(m.Author)
	if m.Source != nil && m.Source.Repository != "" {
		v.Source = &sourceJSON{URL: redactSourceURL(m.Source.Repository), Branch: optStr(m.Source.Branch), Subdir: optStr(m.Source.Subdir)}
	}
	if m.Update != nil {
		v.Migrate = optStr(m.Update.Migrate)
	}
	v.Sandbox = describeSandbox(m.Sandbox)
	// A sandbox never shares the machine's login, whatever the manifest says.
	v.IsolatedLogin = m.IsolatedLogin || v.Sandbox.Always
	if v.IsolatedLogin {
		v.Login = "isolated"
	}
	if m.Env != nil {
		v.Envs = nonNil(m.Env.Sets)
		v.Accounts = nonNil(m.Env.Accounts)
		v.Vars = layerVars(m.Env.Set, m.Env.Refs, m.Env.Block)
	}
	describeAccountOf(&v, pb)
	return v
}

// describeAccountOf fills the account fields: which Claude credential a
// launch uses, and the account a launch with no flags runs on.
func describeAccountOf(v *playbookJSON, pb *playbook.Playbook) {
	if !showAccount {
		return
	}
	v.Account = auth.AccountOf(pb.Path)
	var list []string
	if pb.Manifest != nil && pb.Manifest.Env != nil {
		list = pb.Manifest.Env.Accounts
	}
	if sel, err := account.Select(account.Dir(config.ResolvePlaybooksDir()), pb.Name, list, ""); err == nil {
		// An inherited account gives way to a route the layers state.
		if sel.Account == nil && sel.Why == account.WhyInherited {
			if eff, err := auth.EffectiveBlock(pb.Path, nil); err == nil {
				r, err := auth.LayerRouteFor(pb.Path, nil, eff)
				if err != nil {
					return // the launch would be refused: no account
				}
				if r != nil {
					sel.Name = r.Name
				}
			}
		}
		v.RunsOn = &sel.Name
	}
}

// showAccount is false while cpb ask's tool runs a SHOW: the account columns
// read the token file and the login store, and the tool touches no
// credential (it reports no auth class, so it needs none of them).
var showAccount = true

// layerVars lists one layer's own entries, sorted: literals and
// references by key, then blocked.
func layerVars(set, refs map[string]string, unset []string) []varJSON {
	vars := []varJSON{}
	keys := make([]string, 0, len(set)+len(refs))
	for k := range set {
		keys = append(keys, k)
	}
	for k := range refs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if ref, ok := refs[k]; ok {
			vars = append(vars, varJSON{Key: k, Ref: strPtr(ref)})
			continue
		}
		vars = append(vars, literalVar(k, set[k]))
	}
	blocked := append([]string(nil), unset...)
	sort.Strings(blocked)
	for _, k := range blocked {
		vars = append(vars, varJSON{Key: k, Blocked: true})
	}
	return vars
}

// literalVar is a literal value, or redacted when it may be a credential
// (withheldLiteral). MAX_THINKING_TOKENS=8000 is shown, as the grammar
// accepts it without AS PLAINTEXT.
func literalVar(key, value string) varJSON {
	if withheldLiteral(key, value) {
		return varJSON{Key: key, Redacted: true, Plaintext: true}
	}
	return varJSON{Key: key, Value: strPtr(value)}
}

// humanVar renders a variable for the human form; its layer is not part
// of it.
func humanVar(v varJSON, value string) string {
	switch {
	case v.Blocked:
		return v.Key + " (blocked)"
	case v.Ref != nil:
		return v.Key + " <from " + *v.Ref + ">"
	case v.Redacted:
		shown := displayEnvValue(v.Key, value)
		// A whole value withheld says what it is: a plaintext credential of
		// that length, and nothing of it.
		if rest, ok := strings.CutPrefix(shown, "<redacted, "); ok && strings.HasSuffix(shown, ">") && !strings.Contains(rest, "<") {
			return v.Key + "=<plaintext, " + rest
		}
		return v.Key + "=" + shown + " (plaintext)"
	}
	return v.Key + "=" + *v.Value
}

// printPlaybook needs the raw values only to show a credential masked.
func printPlaybook(v playbookJSON, values map[string]string) {
	source := "(none)"
	switch {
	case v.Linked != nil:
		source = "(linked) " + *v.Linked
	case v.Source != nil:
		source = v.Source.URL
		var extra []string
		if v.Source.Branch != nil {
			extra = append(extra, "branch "+*v.Source.Branch)
		}
		if v.Source.Subdir != nil {
			extra = append(extra, "subdir "+*v.Source.Subdir)
		}
		if len(extra) > 0 {
			source += " (" + strings.Join(extra, ", ") + ")"
		}
	}
	sandbox := "no"
	if v.Sandbox.Always {
		sandbox = "yes"
	}
	if s := v.Sandbox.settings(); len(s) > 0 {
		sandbox += " (" + strings.Join(s, ", ") + ")"
	}
	rows := [][2]string{
		{"Name", v.Name},
		{"Version", deref(v.Version, "(none)")},
	}
	// The manifest's own words, when it has them.
	for _, r := range []struct {
		label string
		value *string
	}{{"Description", v.Description}, {"Homepage", v.Homepage}, {"Author", v.Author}} {
		if r.value != nil {
			rows = append(rows, [2]string{r.label, *r.value})
		}
	}
	rows = append(rows, [][2]string{
		{"Path", v.Path},
		{"Source", source},
	}...)
	if v.Migrate != nil {
		rows = append(rows, [2]string{"Migrate", *v.Migrate + " (run by cpb update)"})
	}
	rows = append(rows, [][2]string{
		{"Launcher", deref(v.Launcher, "(none)")},
		{"Env sets", listOrNone(v.Envs)},
		{"Variables", strings.Join(humanVars(v.Vars, values), "\n")},
		{"Sandbox", sandbox},
	}...)
	// The default is marked, on the login and the global instructions.
	login := "shared with ~/.claude (default)"
	if v.IsolatedLogin {
		login = "isolated (shares nothing with ~/.claude)"
	}
	_, other := globalInstructionsStateOf(v.Path)
	rows = append(rows, [2]string{"Login", login}, [2]string{"Global instructions", strings.TrimPrefix(globalInstructionsLine(v.GlobalInstructions, other), "Global instructions: ")})
	if v.Play != nil {
		rows = append(rows, [2]string{"Played from", fmt.Sprintf("%s (sha256 %s, %s; cpb update %s)", v.Play.Ref, shortSHA(v.Play.SHA256), v.Play.PlayedAt, v.Name)})
	}
	if v.Apply != nil {
		rows = append(rows, [2]string{"Applied from", fmt.Sprintf("%s (sha256 %s, %s; cpb update %s)", strings.Join(v.Apply.Files, ", "), shortSHA(v.Apply.SHA256), v.Apply.AppliedAt, v.Name)})
	}
	// Shown when the playbook has any, so the rest of the layout stays as
	// it was for the playbooks that have none.
	if len(v.Tools.Allow)+len(v.Tools.Deny) > 0 {
		rows = append(rows, [2]string{"Tools", toolsLine(v.Tools)})
	}
	if v.Statusline.Command != nil {
		rows = append(rows, [2]string{"Status line", statuslineLine(v)})
	}
	if v.Model != nil {
		rows = append(rows, [2]string{"Model", markPinned(*v.Model)})
	}
	if v.ModelPicker != nil {
		rows = append(rows, [2]string{"Model picker", pickerLine(v.ModelPicker)})
	}
	if v.ModelPickerDefaults == manifest.ModelPickerDefaultsExcluded {
		rows = append(rows, [2]string{"Model picker defaults", "excluded (a launch offers no DEFAULTS model row)"})
	}
	if v.Failover != failoverInherited {
		rows = append(rows, [2]string{"Failover", v.Failover + failoverMeaning(v.Failover)})
	}
	if len(v.LabelVars) > 0 {
		rows = append(rows, [2]string{"Label vars", labelVarsShown(v.LabelVars)})
	}
	if len(v.Skills) > 0 {
		names := make([]string, len(v.Skills))
		for i, s := range v.Skills {
			names[i] = s.Name + " (" + s.Mode + ")"
		}
		rows = append(rows, [2]string{"Skills", strings.Join(names, ", ")})
	}
	if len(v.MCPServers) > 0 {
		names := make([]string, len(v.MCPServers))
		for i, m := range v.MCPServers {
			names[i] = m.Name + " (" + m.Transport + ")"
		}
		rows = append(rows, [2]string{"MCP servers", strings.Join(names, ", ")})
	}
	if len(v.Marketplaces) > 0 || len(v.Plugins) > 0 || v.Agent != nil {
		rows = append(rows,
			[2]string{"Marketplaces", listOrNone(marketplaceNames(v.Marketplaces))},
			[2]string{"Plugins", listOrNone(pluginNames(v.Plugins))},
			[2]string{"Agent", deref(v.Agent, "(none)")})
	}
	printLabels(rows)
}

func marketplaceNames(mps []marketplaceJSON) []string {
	out := make([]string, 0, len(mps))
	for _, m := range mps {
		out = append(out, m.Name)
	}
	return out
}

// pluginNames lists plugin ids, marking one settings.json holds disabled.
func pluginNames(ps []pluginJSON) []string {
	out := make([]string, 0, len(ps))
	for _, p := range ps {
		if p.Enabled {
			out = append(out, p.ID)
		} else {
			out = append(out, p.ID+" (disabled)")
		}
	}
	return out
}

func printPlaybooks(all []playbookJSON) {
	t := newTable("NAME", "VERSION", "LAUNCHER", "ENV SETS", "SOURCE").flexible(4)
	for _, v := range all {
		source := "-"
		switch {
		case v.Linked != nil:
			source = "(linked) " + *v.Linked
		case v.Source != nil:
			source = v.Source.URL
		}
		envs := strings.Join(v.Envs, ", ")
		if envs == "" {
			envs = "-"
		}
		t.add(v.Name, deref(v.Version, "-"), deref(v.Launcher, "-"), envs, source)
	}
	t.render(os.Stdout)
}

func showEnvs(playbooksDir, dir string, st *grammar.Stmt) error {
	var profiles []*envset.Set
	if st.Object == grammar.Env {
		p, err := envset.Read(dir, st.Name)
		if err != nil {
			return err
		}
		if p == nil {
			return fmt.Errorf("no env set %q", st.Name)
		}
		profiles = []*envset.Set{p}
	} else {
		var err error
		if profiles, err = envset.List(dir); err != nil {
			return err
		}
	}
	users, bad, err := profileUsers(playbooksDir)
	if err != nil {
		return err
	}
	defaults, derr := envset.Defaults(dir)
	all := make([]envJSON, 0, len(profiles))
	for _, p := range profiles {
		all = append(all, envJSON{
			Name: p.Name, Description: p.Description,
			Vars: layerVars(p.Set, p.Refs, p.Block), UsedBy: nonNil(users[p.Name]),
			Default: isRegistryDefault(dir, defaults, p.Name),
		})
	}
	if st.JSON {
		v := any(all)
		if st.Object == grammar.Env {
			v = all[0]
		}
		if err := printJSON(v); err != nil {
			return err
		}
		return leftOut(bad)
	}
	if derr != nil {
		fmt.Fprintf(os.Stderr, "Warning: DEFAULTS cannot be read (%v); every launch is refused until ALTER DEFAULTS USE ENV … replaces it.\n", derr)
	}
	if st.Object == grammar.Env {
		v, p := all[0], profiles[0]
		yes := "no"
		if v.Default {
			yes = "yes"
		}
		printLabels([][2]string{
			{"Name", v.Name},
			{"Description", deref(optStr(v.Description), "(none)")},
			{"Used by", listOrNone(v.UsedBy)},
			{"Default", yes},
			{"Variables", strings.Join(humanVars(v.Vars, p.Set), "\n")},
		})
		return leftOut(bad)
	}
	t := newTable("NAME", "SET", "BLOCKED", "USED BY", "DESCRIPTION").flexible(4).rightAlign(1, 2)
	for i, v := range all {
		name := v.Name
		if v.Default {
			name += " *"
		}
		used := strings.Join(v.UsedBy, ", ")
		if used == "" {
			used = "-"
		}
		t.add(name, fmt.Sprint(len(profiles[i].Set)), fmt.Sprint(len(profiles[i].Block)), used, v.Description)
	}
	t.render(os.Stdout)
	return leftOut(bad)
}

func explainPlaybook(playbooksDir, dir string, st *grammar.Stmt) error {
	pb, err := playbook.Require(playbooksDir, st.Name)
	if err != nil {
		return err
	}
	// The launch reads the governing manifest, which is the nearest one to
	// the config directory; EXPLAIN must describe that same launch.
	governing, _ := governingManifest(pb)
	var block *manifest.Env
	if governing != nil {
		block = governing.Env
	}
	origins, err := envset.Explain(dir, block)
	if err != nil {
		return fmt.Errorf("the launch of %q would be refused: %w", st.Name, err)
	}
	helper, err := helperInEffect(dir)
	if err != nil {
		return err
	}
	vars := make([]varJSON, 0, len(origins))
	values := map[string]string{}
	refs := 0
	for _, o := range origins {
		v := varJSON{Key: o.Key, Blocked: o.Blocked}
		switch {
		case o.Ref != "":
			v = varJSON{Key: o.Key, Ref: strPtr(o.Ref)}
			refs++
		case !o.Blocked:
			v = literalVar(o.Key, o.Value)
			values[o.Key] = o.Value
		}
		v.Layer = &layerJSON{Kind: o.Kind, Name: o.Set}
		vars = append(vars, v)
	}
	plugins, agent := launchPlugins(pb)
	if st.JSON {
		model := launchModel(pb, vars)
		pv := describePlaybook(pb)
		picker := explainPicker(pb)
		return printJSON(explainJSON{Playbook: pb.Name, Vars: vars, SecretHelper: helper, Plugins: plugins, Agent: agent, MCPServers: mcpNames(pb),
			Tools: pv.Tools, Model: model, Route: launchRoute(pb, origins, model), Login: pv.Login, GlobalInstructions: pv.GlobalInstructions,
			ModelPickerAtLaunch: launchPickerJSONOf(picker), AccountModelPickerAtLaunch: accountPickerJSONOf(picker),
			Account: pv.Account, Failover: explainFailover(pb),
			UsageAtLaunch: usageAtLaunchOf(explainUsage(pb)), LabelVars: explainLabelVars(pb)})
	}
	if len(vars) == 0 {
		fmt.Printf("A launch of %s changes no environment variables.\n", pb.Name)
		fmt.Printf("\nSecret helper: %s\n", humanHelper(helper))
		printLaunchSandbox(pb)
		printLaunchPlugins(plugins, agent)
		printMCPNames(mcpNames(pb))
		printToolsAndModel(pb, vars)
		printLaunchPicker(pb)
		return nil
	}
	t := newTable("VARIABLE", "VALUE", "FROM").flexible(1)
	for _, v := range vars {
		shown := strings.TrimPrefix(humanVar(v, values[v.Key]), v.Key)
		shown = strings.TrimPrefix(strings.TrimPrefix(shown, "="), " ")
		// The table names a layer as the statements do.
		var from string
		switch v.Layer.Kind {
		case envset.LayerEnv:
			from = "ENV " + v.Layer.Name
		case envset.LayerDefaults:
			from = "DEFAULTS (ENV " + v.Layer.Name + ")"
		case envset.LayerPlaybook:
			from = "PLAYBOOK " + pb.Name
		}
		t.add(v.Key, shown, from)
	}
	t.render(os.Stdout)
	fmt.Printf("\nSecret helper: %s\n", humanHelper(helper))
	if refs > 0 && helper == nil {
		fmt.Println("This launch uses secret references and no helper is configured: it would be refused.")
	}
	printLaunchSandbox(pb)
	printLaunchPlugins(plugins, agent)
	printMCPNames(mcpNames(pb))
	printToolsAndModel(pb, vars)
	printLaunchPicker(pb)
	return nil
}

// explainPicker is what a launch of pb, with no flags, does with the model
// rows of its account and of DEFAULTS: the launch's own decision
// (launchPicker).
func explainPicker(pb *playbook.Playbook) pickerAtLaunch {
	root := config.ResolvePlaybooksDir()
	rows, rerr := defaultsPickerRows(root)
	noDefaults := rerr == nil && len(rows) == 0
	// A launch the manifest sends to another host is that host's cpb's,
	// which applies its own DEFAULTS and accounts (runRun forwards it before
	// anything here would run).
	if m := pb.Manifest; m != nil && m.Sandbox != nil && m.Sandbox.Always {
		if host := sandboxHost(m.Sandbox, &sandboxOpts{}); host != "" {
			return pickerAtLaunch{none: noDefaults, skip: skipUnless(noDefaults, pickerSkipRemote), acct: accountPickerAtLaunch{none: true}}
		}
	}
	wd, _ := os.Getwd()
	acct, err := planAccount(pb.Path, pb.Name, nil, wd, nil)
	if err != nil {
		return pickerAtLaunch{none: noDefaults, skip: skipUnless(noDefaults, "the launch would be refused"), acct: accountPickerAtLaunch{none: true}}
	}
	return launchPicker(root, pb.Path, acct.sel, acct.rendered, nil)
}

// skipUnless is why, unless there is nothing to skip.
func skipUnless(nothing bool, why string) string {
	if nothing {
		return ""
	}
	return why
}

// printLaunchPicker prints EXPLAIN's lines for the model rows of the
// launch's account and of DEFAULTS, for each that has any.
func printLaunchPicker(pb *playbook.Playbook) {
	p := explainPicker(pb)
	if line := accountPickerLine(p); line != "" {
		fmt.Println(line)
	}
	if line := launchPickerLine(p); line != "" {
		fmt.Println(line)
	}
	fmt.Println(explainFailoverLine(explainFailover(pb)))
	fmt.Println(explainUsage(pb).explainLine())
	fmt.Println("Labels from the environment: " + labelVarStatesShown(explainLabelVars(pb)))
}

// printLaunchSandbox says where a launch runs and what its login is, when
// that is not the default (on this machine, the login shared with
// ~/.claude).
func printLaunchSandbox(pb *playbook.Playbook) {
	v := describePlaybook(pb)
	switch {
	case v.Sandbox.Always:
		fmt.Println("Sandbox: every launch runs in a sandbox, with an isolated login (sandbox.always = true); SET sandbox.always = false keeps the login isolated, SET login = 'shared' shares it again")
	case v.IsolatedLogin:
		fmt.Println("Login: isolated, shares nothing with ~/.claude: no link to its login and no machine token; /login once in it (SET login = 'shared' shares it again)")
	}
	fmt.Println(globalInstructionsLine(globalInstructionsStateOf(pb.Path)))
	// The account a launch with no flags runs on, or why it would be
	// refused (the same checks a launch makes).
	wd, _ := os.Getwd()
	if acct, err := planAccount(pb.Path, pb.Name, nil, wd, nil); err != nil {
		fmt.Printf("Account: a launch would be refused: %s\n", err)
	} else {
		fmt.Printf("Account: %s\n", acct.sel.Describe())
		if acct.sel.Account == nil {
			if line := accountLine(v.Account); line != "" {
				fmt.Println(line)
			}
		}
	}
}

// accountLine is EXPLAIN's line for the Claude token a launch uses, "" when
// it uses none and blocks none.
func accountLine(a auth.Account) string {
	how := ""
	if a.TokenKind != nil && *a.TokenKind == "reference" {
		how = ", by reference"
	}
	switch {
	case a.TokenSource == auth.TokenSourceAccount:
		return "Claude token: the account's" + how
	case a.TokenSource == auth.TokenSourceFile:
		return "Claude token: the machine's token file"
	case a.TokenBlocked:
		return "Claude token: blocked; a launch uses the stored login"
	}
	return ""
}

// helperInEffect is the configured secret helper for --json, nil if none.
func helperInEffect(dir string) (*helperJSON, error) {
	h, err := envset.SecretHelper(dir)
	if err != nil || h == nil {
		return nil, err
	}
	return &helperJSON{Command: h.Command, From: h.From}, nil
}

func humanHelper(h *helperJSON) string {
	if h == nil {
		return "(none)"
	}
	return h.Command + " (from " + h.From + ")"
}

func humanVars(vars []varJSON, values map[string]string) []string {
	if len(vars) == 0 {
		return []string{"(none)"}
	}
	out := make([]string, 0, len(vars))
	for _, v := range vars {
		out = append(out, humanVar(v, values[v.Key]))
	}
	return out
}

// printLabels prints "Label:  value" lines with the values aligned; a
// multi-line value continues under its first line.
func printLabels(rows [][2]string) {
	width := 0
	for _, r := range rows {
		if len(r[0]) > width {
			width = len(r[0])
		}
	}
	for _, r := range rows {
		lines := strings.Split(r[1], "\n")
		fmt.Printf("%-*s  %s\n", width+1, r[0]+":", lines[0])
		for _, l := range lines[1:] {
			fmt.Printf("%-*s  %s\n", width+1, "", l)
		}
	}
}

func printJSON(v any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(v)
}

func strPtr(s string) *string { return &s }

func optStr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func deref(s *string, none string) string {
	if s == nil {
		return none
	}
	return *s
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func listOrNone(s []string) string {
	if len(s) == 0 {
		return "(none)"
	}
	return strings.Join(s, ", ")
}

func mcpNames(pb *playbook.Playbook) []string {
	names := []string{}
	for _, s := range describeMCP(pb.Path, pb.Manifest) {
		names = append(names, s.Name)
	}
	return names
}

func printMCPNames(names []string) {
	if len(names) > 0 {
		fmt.Printf("MCP servers: %s\n", strings.Join(names, ", "))
	}
}

func toolsLine(t toolsJSON) string {
	var parts []string
	if len(t.Allow) > 0 {
		parts = append(parts, "allow "+strings.Join(t.Allow, ", "))
	}
	if len(t.Deny) > 0 {
		parts = append(parts, "deny "+strings.Join(t.Deny, ", "))
	}
	return strings.Join(parts, "; ")
}

// modelJSON is the model a launch starts with and what decides it: an
// ANTHROPIC_MODEL a layer sets wins over the settings model.
type modelJSON struct {
	Name string `json:"name"`
	From string `json:"from"` // "ANTHROPIC_MODEL" or "playbook settings"
}

func launchModel(pb *playbook.Playbook, vars []varJSON) *modelJSON {
	for _, v := range vars {
		if v.Key != "ANTHROPIC_MODEL" || v.Blocked {
			continue
		}
		switch {
		case v.Value != nil:
			return &modelJSON{Name: *v.Value, From: "ANTHROPIC_MODEL"}
		case v.Ref != nil:
			// Set by reference: it still decides; its value is not shown.
			return &modelJSON{Name: "(by reference)", From: "ANTHROPIC_MODEL"}
		case v.Redacted:
			// A literal withheld from output (never with its Value set).
			return &modelJSON{Name: "(withheld)", From: "ANTHROPIC_MODEL"}
		}
	}
	if m := describePlaybook(pb).Model; m != nil {
		return &modelJSON{Name: *m, From: "playbook settings"}
	}
	// Below the settings: the account's default (ANTHROPIC_DEFAULT_MODEL).
	var list []string
	if pb.Manifest != nil && pb.Manifest.Env != nil {
		list = pb.Manifest.Env.Accounts
	}
	if sel, err := account.Select(account.Dir(config.ResolvePlaybooksDir()), pb.Name, list, ""); err == nil && sel.Account != nil {
		if m := sel.Account.ModelOf("model"); m != "" {
			return &modelJSON{Name: m, From: "account " + sel.Name}
		}
	}
	return nil
}

func printToolsAndModel(pb *playbook.Playbook, vars []varJSON) {
	v := describePlaybook(pb)
	if len(v.Skills) > 0 {
		names := make([]string, len(v.Skills))
		for i, s := range v.Skills {
			names[i] = s.Name
		}
		fmt.Printf("Skills: %s\n", strings.Join(names, ", "))
	}
	if len(v.Tools.Allow)+len(v.Tools.Deny) > 0 {
		fmt.Printf("Tools: %s\n", toolsLine(v.Tools))
	}
	if m := launchModel(pb, vars); m != nil {
		line := fmt.Sprintf("Model: %s (%s)", m.Name, m.From)
		if m.From == "ANTHROPIC_MODEL" && v.Model != nil {
			line += "; the settings model " + *v.Model + " is overridden"
		}
		line += "; a launch's --model and /model still win"
		// A pinned id is said last, so the line reads as before up to it.
		if mark := pinnedMark(m.Name); mark != "" {
			line += "; " + mark
		}
		fmt.Println(line)
	}
	if v.ModelPicker != nil {
		fmt.Printf("Model picker: %s\n", pickerLine(v.ModelPicker))
	}
	if v.Statusline.Command != nil {
		fmt.Printf("Status line: %s\n", statuslineLine(v))
	}
}

// statuslineLine is the status line command, and its refresh when set.
func statuslineLine(v playbookJSON) string {
	if v.Statusline.Command == nil {
		return ""
	}
	if v.Statusline.Refresh != nil {
		return fmt.Sprintf("%s (refreshes every %d s)", *v.Statusline.Command, *v.Statusline.Refresh)
	}
	return *v.Statusline.Command
}

// shortSHA is the first 12 hex digits of a sha256, as the preview names it.
func shortSHA(h string) string {
	if len(h) > 12 {
		return h[:12]
	}
	return h
}

// governingManifest returns the manifest a launch of pb consults, resolved
// exactly as the launch resolves it: the nearest valid manifest walking up
// from the config directory (manifest.NearestPath, the lookup behind
// PrepareLaunchEnv and auth status). Usually that is the playbook's own root
// manifest, and the returned directory is "". It is the directory of the
// governing manifest when that is some other file: a legacy `subdir` layout
// whose subdirectory carries a manifest of its own, or a manifest-free
// playbook under an ancestor directory that has one.
func governingManifest(pb *playbook.Playbook) (*manifest.Manifest, string) {
	m, dir, _ := manifest.NearestPath(pb.Path)
	if m == nil || dir == pb.RootPath {
		return m, ""
	}
	return m, dir
}

// profileUsers maps each env set to the sorted playbooks that use it, and
// returns apart the playbooks it could not read: any of them may use a set
// too.
func profileUsers(playbooksDir string) (map[string][]string, []playbook.Unreadable, error) {
	pbs, bad, err := playbook.Scan(playbooksDir)
	if err != nil {
		return nil, nil, err
	}
	users := map[string][]string{}
	for _, pb := range pbs {
		// A launch reads the governing manifest, which in a subdir layout
		// can be a nested one; the root manifest is what ALTER PLAYBOOK edits. Both
		// count, so a set either one names is never deleted from under it.
		named := map[string]bool{}
		governing, _ := governingManifest(pb)
		for _, m := range []*manifest.Manifest{pb.Manifest, governing} {
			if m == nil || m.Env == nil {
				continue
			}
			for _, name := range m.Env.Sets {
				if !named[name] {
					named[name] = true
					users[name] = append(users[name], pb.Name)
				}
			}
		}
	}
	for name := range users {
		sort.Strings(users[name])
	}
	return users, bad, nil
}

// isRegistryDefault reports whether name is one of the registry defaults,
// by spelling or by file identity (one file, two spellings, on a
// case-insensitive filesystem). No defaults match nothing.
func isRegistryDefault(dir string, defaults []string, name string) bool {
	for _, d := range defaults {
		if d == name || envset.SameProfile(dir, d, name) {
			return true
		}
	}
	return false
}
