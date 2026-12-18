package cmd

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ramazanpolat/claude-playbooks/internal/account"
	"github.com/ramazanpolat/claude-playbooks/internal/envset"
	"github.com/ramazanpolat/claude-playbooks/internal/grammar"
	"github.com/ramazanpolat/claude-playbooks/internal/manifest"
	"github.com/ramazanpolat/claude-playbooks/internal/settings"
)

// The DEFAULTS model rows (SPEC.md, "Model picker"): ALTER DEFAULTS ADD
// MODEL keeps them in <playbooks root>/.model-picker, as the object a
// settings.json modelPicker is ({"options": [...]}), and every launch on
// Anthropic's own API offers them after the playbook's own rows. Nothing is
// written into a playbook: the launch passes the whole picker as its
// --settings, since a --settings picker replaces the one in settings.json
// rather than adding to it.
const defaultsPickerFile = ".model-picker"

func defaultsPickerPath(root string) string { return filepath.Join(root, defaultsPickerFile) }

// readDefaultsPicker reads the DEFAULTS picker object; nil when there is none.
func readDefaultsPicker(root string) (*settings.Object, error) {
	path := defaultsPickerPath(root)
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, nil
	}
	o, err := settings.ParseObject(data)
	if err != nil {
		return nil, fmt.Errorf("%s is not a JSON object: %w", path, err)
	}
	return o, nil
}

// defaultsPickerRows is the DEFAULTS model rows, in order.
func defaultsPickerRows(root string) ([]*settings.Object, error) {
	mp, err := readDefaultsPicker(root)
	if err != nil || mp == nil {
		return nil, err
	}
	return pickerRows(mp)
}

// writeDefaultsPicker stores the DEFAULTS picker (mode 0600, through a
// temporary file and a rename); a picker with no rows removes the file.
func writeDefaultsPicker(root string, mp *settings.Object) error {
	path := defaultsPickerPath(root)
	if mp == nil || !mp.Has("options") {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	compact, err := mp.MarshalJSON()
	if err != nil {
		return err
	}
	var out bytes.Buffer
	if err := json.Indent(&out, compact, "", "  "); err != nil {
		return err
	}
	out.WriteByte('\n')
	if err := os.MkdirAll(root, 0o755); err != nil {
		return err
	}
	return manifest.WritePrivate(path, out.Bytes(), 0o600)
}

// applyDefaultsPicker applies ADD MODEL and DROP MODEL clauses to the
// DEFAULTS picker, as a playbook's picker takes them: a row is keyed by its
// model id, ADD changes a row in place, and DROP of a row that is not there
// is refused. It returns the picker after them (nil: no rows), the report
// lines, and whether anything changed.
func applyDefaultsPicker(mp *settings.Object, clauses []grammar.Clause) (*settings.Object, []string, bool, error) {
	root := settings.NewObject()
	if mp != nil {
		root.SetObject(keyModelPicker, mp)
	}
	var lines []string
	changed := false
	for _, c := range clauses {
		l, ch, err := applyPicker(root, c)
		if err != nil {
			if c.Kind == grammar.DropModel && len(c.Names) > 0 {
				return nil, nil, false, fmt.Errorf("DROP MODEL %s: DEFAULTS has no model row for it", c.Names[0])
			}
			return nil, nil, false, fmt.Errorf("DEFAULTS model rows: %w", err)
		}
		lines = append(lines, l...)
		changed = changed || ch
	}
	if !root.Has(keyModelPicker) {
		return nil, lines, changed, nil
	}
	out, err := root.Object(keyModelPicker)
	return out, lines, changed, err
}

// defaultsPickerJSON is the DEFAULTS model rows as SHOW DEFAULTS prints them.
func defaultsPickerJSON(mp *settings.Object) *pickerJSON {
	if mp == nil {
		return nil
	}
	root := settings.NewObject()
	root.SetObject(keyModelPicker, mp)
	p := readPicker(root)
	if p == nil || len(p.Options) == 0 {
		return nil
	}
	return p
}

// pickerAtLaunch is what a launch does with the model rows cpb adds to the
// playbook's own picker: the whole picker it passes as --settings (nil for
// none) and, for each source, what it adds or why it adds nothing. The
// DEFAULTS rows are added, skip and none (true when DEFAULTS has no model
// rows at all); the account's rows are acct.
type pickerAtLaunch struct {
	picker *settings.Object
	added  []string
	skip   string
	none   bool
	acct   accountPickerAtLaunch
}

// accountPickerAtLaunch is what a launch does with its account's model
// picker: the rows it adds, whether the account's mode 'only' decides the
// picker (only) or gives way to the playbook's own mode (modeYields), or why
// it adds nothing. none is true when the launch's account has no rows and
// no mode, or the launch runs on no stored account.
type accountPickerAtLaunch struct {
	name       string
	added      []string
	only       bool
	modeYields bool
	skip       string
	none       bool
}

// Reasons a launch adds no DEFAULTS model row, or none of its account's, as
// EXPLAIN names them.
const (
	pickerSkipExcluded    = "the playbook has model_picker_defaults = 'excluded'"
	pickerSkipRoute       = "the launch does not go to Anthropic's own API"
	pickerSkipOnly        = "the playbook's model picker is mode 'only'"
	pickerSkipAccountOnly = "the account's model picker is mode 'only'"
	pickerSkipSettingArg  = "the launch passes its own --settings"
	pickerSkipAllThere    = "the playbook's own picker has every DEFAULTS row already"
	pickerSkipAcctThere   = "the playbook's own picker has every row of the account already"
	pickerSkipRemote      = "the launch runs on its sandbox host, whose cpb applies its own DEFAULTS"
)

// launchPicker decides, for a launch of configDir on the selected account,
// what the account's model rows and the DEFAULTS model rows add to the
// playbook's own picker. The launch and EXPLAIN both call it, so the two
// cannot disagree. The picker it builds holds the playbook's rows, then the
// account's, then the DEFAULTS rows, a model id once (the first row naming
// it wins). The account's rows are the route's models and come on every
// launch on it; the DEFAULTS rows come only on Anthropic's own API and not
// into a picker that is mode 'only'. The mode is the playbook's own when it
// states one, else the account's. Anything it cannot read leaves the launch
// as it would be without those rows: a skip, never a refusal.
func launchPicker(root, configDir string, sel account.Selection, rendered account.Rendered, claudeArgs []string) pickerAtLaunch {
	var out pickerAtLaunch
	var acctRows []account.ModelRow
	acctOnly := false
	if a := sel.Account; a != nil {
		out.acct.name = sel.Name
		acctRows, acctOnly = a.Picker.Options, a.Picker.Mode == account.PickerOnly
	}
	out.acct.none = len(acctRows) == 0 && !acctOnly
	rows, err := defaultsPickerRows(root)
	switch {
	case err != nil:
		out.skip = "the DEFAULTS model rows cannot be read (" + err.Error() + ")"
	case len(rows) == 0:
		out.none = true
	case func() bool { m, _ := manifest.Nearest(configDir); return m.ExcludesModelPickerDefaults() }():
		out.skip = pickerSkipExcluded
	case !firstPartyRoute(sel, rendered):
		out.skip = pickerSkipRoute
	}
	defaultsLeft := !out.none && out.skip == ""
	if !defaultsLeft && out.acct.none {
		return out
	}
	// skipAll gives every source still in play one reason to add nothing.
	skipAll := func(why string) pickerAtLaunch {
		if defaultsLeft {
			out.skip = why
		}
		if !out.acct.none {
			out.acct.skip = why
		}
		return out
	}
	if hasSettingsArg(claudeArgs) {
		return skipAll(pickerSkipSettingArg)
	}
	sf, err := settings.Load(configDir)
	if err != nil {
		return skipAll("the playbook's " + settings.FileName + " cannot be read")
	}
	own, err := sf.Root.Object(keyModelPicker)
	if err != nil {
		return skipAll("the playbook's " + keyModelPicker + " is not an object")
	}
	ownRows, err := pickerRows(own)
	if err != nil {
		return skipAll("the playbook's " + keyModelPicker + ".options cannot be read")
	}
	var only bool
	stated, _ := own.Get("replaceBuiltInOptions", &only)
	changed := false
	if acctOnly {
		if stated {
			out.acct.modeYields = true
		} else {
			_ = own.Set("replaceBuiltInOptions", true)
			only, out.acct.only, changed = true, true, true
		}
	}
	have := map[string]bool{}
	merged := make([]json.RawMessage, 0, len(ownRows)+len(acctRows)+len(rows))
	for _, o := range ownRows {
		have[strings.TrimSpace(rowModel(o))] = true
		b, _ := o.MarshalJSON()
		merged = append(merged, b)
	}
	for _, r := range acctRows {
		m := strings.TrimSpace(r.Model)
		if m == "" || have[m] {
			continue
		}
		have[m] = true
		merged = append(merged, accountRowJSON(r))
		out.acct.added = append(out.acct.added, m)
	}
	if len(acctRows) > 0 && len(out.acct.added) == 0 && !out.acct.only {
		out.acct.skip = pickerSkipAcctThere
	}
	changed = changed || len(out.acct.added) > 0
	if defaultsLeft {
		switch {
		case only && out.acct.only:
			out.skip = pickerSkipAccountOnly
		case only:
			out.skip = pickerSkipOnly
		default:
			for _, o := range rows {
				m := strings.TrimSpace(rowModel(o))
				if m == "" || have[m] {
					continue
				}
				have[m] = true
				b, _ := o.MarshalJSON()
				merged = append(merged, b)
				out.added = append(out.added, m)
			}
			if len(out.added) == 0 {
				out.skip = pickerSkipAllThere
			}
		}
	}
	if !changed && len(out.added) == 0 {
		return out
	}
	_ = own.Set("options", merged)
	out.picker = own
	return out
}

// accountRowJSON is an account's picker row as a settings.json modelPicker
// row: model, then label, description and behavesAs where the row has them.
func accountRowJSON(r account.ModelRow) json.RawMessage {
	o := settings.NewObject()
	_ = o.Set("model", r.Model)
	for _, f := range []struct {
		key string
		v   *string
	}{{"label", r.Label}, {"description", r.Description}, {"behavesAs", r.BehavesAs}} {
		if f.v != nil {
			_ = o.Set(f.key, *f.v)
		}
	}
	b, _ := o.MarshalJSON()
	return b
}

// firstPartyRoute reports whether a launch goes to Anthropic's own API:
// an Anthropic account (the machine's, or one whose provider is anthropic)
// whose rendered layer sends it nowhere else. The account's layer decides
// the route (it blocks every other routing variable), as EXPLAIN's route
// does.
func firstPartyRoute(sel account.Selection, rendered account.Rendered) bool {
	if sel.Account != nil && sel.Account.Provider != account.Anthropic {
		return false
	}
	return routeEgress(layerOrigins(rendered.Layer)) == "anthropic"
}

// layerOrigins lists a layer's variables as origins, for routeEgress.
func layerOrigins(l *manifest.Env) []envset.Origin {
	if l == nil {
		return nil
	}
	var out []envset.Origin
	for k, v := range l.Set {
		out = append(out, envset.Origin{Key: k, Value: v})
	}
	for k, ref := range l.Refs {
		out = append(out, envset.Origin{Key: k, Ref: ref})
	}
	return out
}

// hasSettingsArg reports a --settings among claude's own arguments: Claude
// Code takes one, so a launch that passes its own gets nothing from cpb.
func hasSettingsArg(claudeArgs []string) bool {
	for _, a := range claudeArgs {
		if a == "--" {
			return false
		}
		if a == "--settings" || strings.HasPrefix(a, "--settings=") {
			return true
		}
	}
	return false
}

// launchSettings is the --settings a launch passes, holding the account's
// apiKeyHelper and the model picker with the rows cpb adds: one object,
// since Claude Code takes one --settings. nil when there is nothing to pass.
func launchSettings(keyHelper string, p pickerAtLaunch, statusLine *settings.Object) []byte {
	if keyHelper == "" && p.picker == nil && statusLine == nil {
		return nil
	}
	if p.picker == nil && statusLine == nil {
		// The account's setting alone, exactly as before.
		s, _ := json.Marshal(map[string]string{"apiKeyHelper": keyHelper})
		return s
	}
	o := settings.NewObject()
	if keyHelper != "" {
		_ = o.Set("apiKeyHelper", keyHelper)
	}
	if p.picker != nil {
		o.SetObject(keyModelPicker, p.picker)
	}
	if statusLine != nil {
		// The status line step (statusline_launch.go): the playbook's own
		// status line, with cpb's step in front of its command.
		o.SetObject("statusLine", statusLine)
	}
	raw, _ := o.MarshalJSON()
	return compactJSON(raw)
}

// launchPickerLine is EXPLAIN's line for the DEFAULTS model rows; "" when
// DEFAULTS has none.
func launchPickerLine(p pickerAtLaunch) string {
	switch {
	case p.none:
		return ""
	case len(p.added) > 0:
		return "Model picker at launch: adds " + strings.Join(p.added, ", ") + " from DEFAULTS"
	default:
		return "Model picker at launch: adds nothing (" + p.skip + ")"
	}
}

// accountPickerLine is EXPLAIN's line for the account's model rows; "" when
// the launch's account has none.
func accountPickerLine(p pickerAtLaunch) string {
	a := p.acct
	if a.none {
		return ""
	}
	from := " from account " + a.name
	var parts []string
	if n := len(a.added); n > 0 {
		parts = append(parts, "adds "+idsShown(a.added)+from)
	}
	switch {
	case a.only:
		parts = append(parts, "mode 'only' from account "+a.name+" (the built-in rows are hidden)")
	case a.modeYields:
		parts = append(parts, "account "+a.name+"'s mode 'only' gives way to the playbook's own mode")
	}
	if len(parts) == 0 {
		return "Model picker at launch: adds nothing" + from + " (" + a.skip + ")"
	}
	return "Model picker at launch: " + strings.Join(parts, "; ")
}

// idsShown lists model ids for a human line: every one up to eight, else
// the first eight and how many more.
func idsShown(ids []string) string {
	const most = 8
	if len(ids) <= most {
		return strings.Join(ids, ", ")
	}
	return fmt.Sprintf("%d models (%s, and %d more)", len(ids), strings.Join(ids[:most], ", "), len(ids)-most)
}

// accountPickerJSONOf is EXPLAIN's JSON for the account's model rows; nil
// when the launch's account has none.
type accountPickerAtLaunchJSON struct {
	Account string   `json:"account"`
	Added   []string `json:"added"`
	// Mode is the account's mode ("only"), null when it states none;
	// ModeApplied says whether it decides the picker, which it does unless
	// the playbook states a mode of its own.
	Mode        *string `json:"mode"`
	ModeApplied bool    `json:"mode_applied"`
	Skip        *string `json:"skipped"`
}

func accountPickerJSONOf(p pickerAtLaunch) *accountPickerAtLaunchJSON {
	a := p.acct
	if a.none {
		return nil
	}
	v := &accountPickerAtLaunchJSON{Account: a.name, Added: nonNil(a.added), ModeApplied: a.only}
	if a.only || a.modeYields {
		v.Mode = strPtr(account.PickerOnly)
	}
	if a.skip != "" {
		v.Skip = strPtr(a.skip)
	}
	return v
}

// launchPickerJSONOf is EXPLAIN's JSON for the DEFAULTS model rows; nil
// when DEFAULTS has none.
type launchPickerJSON struct {
	Added []string `json:"added"`
	Skip  *string  `json:"skipped"`
}

func launchPickerJSONOf(p pickerAtLaunch) *launchPickerJSON {
	if p.none {
		return nil
	}
	v := &launchPickerJSON{Added: nonNil(p.added)}
	if len(p.added) == 0 {
		v.Skip = strPtr(p.skip)
	}
	return v
}
