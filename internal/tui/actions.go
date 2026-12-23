package tui

import (
	"fmt"
	"strconv"
	"strings"
)

// Everything the TUI changes is a statement of the grammar (SPEC.md,
// "Statement grammar"), written here as text and handed to cpb, which alone
// decides what it does. quote and name write it as the grammar reads it.

// quote is a string literal: a quote inside is doubled.
func quote(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// keywords are the grammar's words an object could be named after; as a
// name each must be quoted.
var keywords = strings.Fields("ACCOUNT ADD AFTER ALTER APPLY AS BEFORE BEHAVES BLOCK BRANCH CREATE DEFAULTS DENY DESCRIPTION DROP ENV EXISTS " +
	"EXPLAIN FIRST FROM IF INCLUDE LABEL LAST LINK MARKETPLACE MCP MODEL NOT OR PLAINTEXT PLAYBOOK PLUGIN RENAME REPLACE RESET SELECT SET SHOW " +
	"SKILL SUBDIR TO TOOL UNSET USE VAR WITH ALLOW")

// name is an object's name in a statement: bare when it can be.
func name(s string) string {
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-' || r == '.') {
			return quote(s)
		}
	}
	if s == "" || has(keywords, strings.ToUpper(s)) {
		return quote(s)
	}
	return s
}

func names(l []string) string {
	if len(l) == 0 {
		return "''" // the empty list
	}
	out := make([]string, len(l))
	for i, s := range l {
		out[i] = name(s)
	}
	return strings.Join(out, ", ")
}

// change is a statement and what it means in the user's terms.
type change struct {
	stmt  string
	facts [][2]string // label, value
	// launch: it reaches a live session at its next launch, not before.
	launch string // the playbook whose sessions that is said of
	then   obj    // where to go once applied
}

// action is one entry of an object's menu.
type action struct {
	label   string
	now     string // what it is set to today
	danger  bool
	changes bool // it leads to a statement; the finder lists only these
	run     func(m *Model) Cmd
}

type option struct{ value, note string }

// actions are what can be done with an object.
func (m *Model) actions(o obj) []action {
	goTo := func(label string, to obj) action {
		return action{label: label, run: func(m *Model) Cmd { m.flow = nil; m.reveal(to); return nil }}
	}
	do := func(label, now string, run func(m *Model) Cmd) action {
		return action{label: label, now: now, changes: true, run: run}
	}
	switch o.kind {
	case kSession:
		s := m.st.session(o.id)
		if s == nil {
			return nil
		}
		out := []action{{label: "Copy the command that resumes it", run: func(m *Model) Cmd { m.flow = nil; return m.copy(s.Resume, "resume command") }}}
		if p := m.st.playbook(s.Playbook); p != nil {
			out = append(out, goTo("Go to playbook "+p.Name, obj{kPlaybook, p.Name}), m.accountsAction("Accounts of "+p.Name, *p))
		}
		if s.Account != nil {
			out = append(out, goTo("Go to account "+*s.Account, obj{kAccount, *s.Account}))
		}
		return out
	case kPlaybook:
		p := m.st.playbook(o.id)
		if p == nil {
			return nil
		}
		return []action{
			m.accountsAction("Accounts", *p),
			do("Model", orWord(modelName(deref(p.Model)), "Claude Code's own default"), func(m *Model) Cmd { return m.pickModel(*p) }),
			do("Env sets", list(p.Envs), func(m *Model) Cmd {
				var all []option
				for _, e := range m.st.Envs {
					if !e.Default || has(p.Envs, e.Name) {
						all = append(all, option{e.Name, e.Description})
					}
				}
				return m.push(newOrder("Env sets of "+p.Name, "A later set overrides an earlier one.", all, p.Envs, func(l []string) change {
					return change{stmt: "ALTER PLAYBOOK " + name(p.Name) + " USE ENV " + names(l), launch: p.Name,
						facts: nowAfter("Env sets", list(p.Envs), list(l))}
				}))
			}),
			do("Variables", orWord(strings.Join(keysOf(p.Vars), ", "), "none of its own"), func(m *Model) Cmd {
				return m.push(m.pickVar("PLAYBOOK "+name(p.Name), p.Name, p.Vars, p.Name))
			}),
			do("Settings", "launcher, login, agent, status line", func(m *Model) Cmd { return m.push(playbookSettings(*p)) }),
			do("Rename", "", func(m *Model) Cmd {
				return m.push(newForm("Rename "+p.Name, "", []field{{label: "New name", in: newInput(p.Name)}}, func(v []string) (change, string) {
					if v[0] == "" || v[0] == p.Name {
						return change{}, "Type another name."
					}
					return change{stmt: "ALTER PLAYBOOK " + name(p.Name) + " RENAME TO " + name(v[0]), then: obj{kPlaybook, v[0]}}, ""
				}))
			}),
			m.typeAction("Type another change", "ALTER PLAYBOOK "+name(p.Name)+" "),
			{label: "Show it as statements", run: func(m *Model) Cmd { m.flow = nil; return m.showCreate(o) }},
			{label: "Export it as " + p.Name + ".cpb", run: func(m *Model) Cmd { m.flow = nil; return m.exportCmd(o) }},
			{label: "Drop it", danger: true, changes: true, run: func(m *Model) Cmd {
				return m.plan(change{stmt: "DROP PLAYBOOK " + name(p.Name)})
			}},
		}
	case kAccount:
		a := m.st.account(o.id)
		if a == nil {
			return nil // the machine's login, or a playbook's own: nothing to alter
		}
		out := []action{do("Give it to a playbook", "", func(m *Model) Cmd {
			var opts []option
			for _, p := range m.st.Playbooks {
				if len(p.Accounts) == 0 || p.Accounts[0] != a.Name {
					opts = append(opts, option{p.Name, "now " + orWord(deref(p.Account), "none")})
				}
			}
			return m.push(newPick("Which playbook runs on "+a.Name+"?", opts, false, func(m *Model, v string) Cmd {
				p := m.st.playbook(v)
				if p == nil {
					return nil
				}
				next := []string{a.Name}
				for _, x := range p.Accounts {
					if x != a.Name {
						next = append(next, x)
					}
				}
				return m.plan(useAccounts(*p, next))
			}))
		})}
		if !a.Default {
			out = append(out, do("Make it the default", "", func(m *Model) Cmd { return m.plan(m.defaultAccount(a.Name)) }))
		}
		return append(out,
			do("Settings", "description, access, models", func(m *Model) Cmd { return m.push(accountSettings(*a)) }),
			m.typeAction("Type another change", "ALTER ACCOUNT "+name(a.Name)+" "),
			action{label: "Show it as statements", run: func(m *Model) Cmd { m.flow = nil; return m.showCreate(o) }},
			action{label: "Drop it", danger: true, changes: true, run: func(m *Model) Cmd {
				return m.plan(change{stmt: "DROP ACCOUNT " + name(a.Name), facts: [][2]string{{"Used by", list(a.UsedBy)}}})
			}})
	case kEnv:
		e := m.st.env(o.id)
		if e == nil {
			return nil
		}
		return []action{
			do("Variables", orWord(strings.Join(keysOf(e.Vars), ", "), "none"), func(m *Model) Cmd { return m.push(m.pickVar("ENV "+name(e.Name), e.Name, e.Vars, "")) }),
			do("Attach it to a playbook", "", func(m *Model) Cmd {
				var opts []option
				for _, p := range m.st.Playbooks {
					if !has(p.Envs, e.Name) {
						opts = append(opts, option{p.Name, "has " + list(p.Envs)})
					}
				}
				return m.push(newPick("Attach "+e.Name+" to", opts, false, func(m *Model, v string) Cmd {
					p := m.st.playbook(v)
					if p == nil {
						return nil
					}
					return m.plan(change{stmt: "ALTER PLAYBOOK " + name(v) + " ADD ENV " + name(e.Name), launch: v,
						facts: nowAfter("Env sets", list(p.Envs), list(append(append([]string{}, p.Envs...), e.Name)))})
				}))
			}),
			do("Description", e.Description, func(m *Model) Cmd {
				return m.push(newForm("Description of "+e.Name, "", []field{{label: "Description", in: newInput(e.Description)}}, func(v []string) (change, string) {
					return change{stmt: "ALTER ENV " + name(e.Name) + " DESCRIPTION " + quote(v[0])}, ""
				}))
			}),
			m.typeAction("Type another change", "ALTER ENV "+name(e.Name)+" "),
			{label: "Show it as statements", run: func(m *Model) Cmd { m.flow = nil; return m.showCreate(o) }},
			{label: "Export it as " + e.Name + ".cpb", run: func(m *Model) Cmd { m.flow = nil; return m.exportCmd(o) }},
			{label: "Drop it", danger: true, changes: true, run: func(m *Model) Cmd {
				return m.plan(change{stmt: "DROP ENV " + name(e.Name), facts: [][2]string{{"Used by", list(e.UsedBy)}}})
			}},
		}
	case kDefaults:
		d := m.st.Defaults
		return []action{
			do("Default env sets", list(d.Envs), func(m *Model) Cmd {
				var all []option
				for _, e := range m.st.Envs {
					all = append(all, option{e.Name, e.Description})
				}
				return m.push(newOrder("Env sets under every playbook", "A later set overrides an earlier one, and a playbook's own come after.", all, d.Envs, func(l []string) change {
					return change{stmt: "ALTER DEFAULTS USE ENV " + names(l), facts: nowAfter("Env sets", list(d.Envs), list(l))}
				}))
			}),
			do("Default account", orWord(deref(d.Account), "none"), func(m *Model) Cmd {
				opts := []option{{"none", "the machine's own login"}}
				for _, a := range m.st.Accounts {
					opts = append(opts, option{a.Name, m.usageNote(a.Name)})
				}
				return m.push(newPick("The account of playbooks that name none", opts, false, func(m *Model, v string) Cmd {
					if v == "none" {
						v = ""
					}
					return m.plan(m.defaultAccount(v))
				}))
			}),
			do("Failover", orWord(d.Failover, "off"), func(m *Model) Cmd {
				return m.push(newForm("Account failover", "Move a session at a usage limit to another account.", []field{
					choice("Failover", orWord(d.Failover, "off"), "off", "on"),
					{label: "Accounts, in order", in: newInput(strings.Join(d.FailoverAccounts, ", ")), hint: "comma-separated"},
				}, func(v []string) (change, string) {
					var set, reset []string
					if v[0] != orWord(d.Failover, "off") {
						set = append(set, "failover = "+quote(v[0]))
					}
					var to []string
					for _, a := range strings.Split(v[1], ",") {
						if a = strings.TrimSpace(a); a != "" {
							to = append(to, quote(a))
						}
					}
					if strings.Join(to, ", ") != quoteAll(d.FailoverAccounts) {
						if len(to) == 0 {
							reset = append(reset, "failover_accounts")
						} else {
							set = append(set, "failover_accounts = ["+strings.Join(to, ", ")+"]")
						}
					}
					return alter("DEFAULTS", set, reset)
				}))
			}),
			m.typeAction("Type another change", "ALTER DEFAULTS "),
		}
	}
	return nil
}

// newActions make an object.
func (m *Model) newActions() []action {
	return []action{
		{label: "New playbook", changes: true, run: func(m *Model) Cmd { return m.push(newPlaybook()) }},
		{label: "New account", changes: true, run: func(m *Model) Cmd { return m.push(newAccount()) }},
		{label: "New env set", changes: true, run: func(m *Model) Cmd { return m.push(newEnv()) }},
		m.typeAction("Type a statement", ""),
	}
}

func (m *Model) typeAction(label, start string) action {
	return action{label: label, changes: true, run: func(m *Model) Cmd {
		return m.push(&typeStep{in: newInput(start)})
	}}
}

func keysOf(vs []Var) []string {
	var out []string
	for _, v := range vs {
		out = append(out, v.Key)
	}
	return out
}

func list(l []string) string { return orWord(strings.Join(l, ", "), "none") }

func quoteAll(l []string) string {
	q := make([]string, len(l))
	for i, s := range l {
		q[i] = quote(s)
	}
	return strings.Join(q, ", ")
}

func nowAfter(what, now, after string) [][2]string {
	return [][2]string{{what + " now", now}, {what + " after", after}}
}

// alter writes the SET and RESET lists of an ALTER; an empty one is no
// change to make.
func alter(object string, set, reset []string) (change, string) {
	if len(set)+len(reset) == 0 {
		return change{}, "Nothing is different yet."
	}
	s := "ALTER " + object
	if len(set) > 0 {
		s += " SET " + strings.Join(set, ", ")
	}
	if len(reset) > 0 {
		s += " RESET " + strings.Join(reset, ", ")
	}
	return change{stmt: s}, ""
}

func (m *Model) usageNote(account string) string {
	u := m.st.usage(account)
	switch {
	case u == nil || u.State == "not_seen":
		return "no usage seen yet"
	case u.State != "reported":
		return "no usage reported"
	}
	return fmt.Sprintf("5h %.0f%%, week %.0f%%", used(u.FiveHour), used(u.SevenDay))
}

func useAccounts(p Playbook, l []string) change {
	return change{stmt: "ALTER PLAYBOOK " + name(p.Name) + " USE ACCOUNT " + names(l), launch: p.Name,
		facts: nowAfter("Accounts", list(p.Accounts), orWord(strings.Join(l, ", "), "none, the default"))}
}

func (m *Model) accountsAction(label string, p Playbook) action {
	return action{label: label, now: orWord(strings.Join(p.Accounts, ", "), "the default"), changes: true, run: func(m *Model) Cmd {
		var all []option
		for _, a := range m.st.Accounts {
			all = append(all, option{a.Name, m.usageNote(a.Name)})
		}
		return m.push(newOrder("Accounts "+p.Name+" may run on", "The first is used unless a launch names another.", all, p.Accounts, func(l []string) change {
			return useAccounts(p, l)
		}))
	}}
}

func (m *Model) defaultAccount(v string) change {
	stmt := "ALTER DEFAULTS USE ACCOUNT ''"
	if v != "" {
		stmt = "ALTER DEFAULTS USE ACCOUNT " + name(v)
	}
	return change{stmt: stmt, facts: nowAfter("Default account", orWord(deref(m.st.Defaults.Account), "none"), orWord(v, "none"))}
}

func (m *Model) pickModel(p Playbook) Cmd {
	opts := []option{{"default", "Claude Code's own choice"}, {"opus", "the newest Opus"}, {"sonnet", "the newest Sonnet"}, {"haiku", "the newest Haiku"}}
	seen := []string{"default", "opus", "sonnet", "haiku"}
	add := func(id, note string) {
		if id != "" && !has(seen, id) {
			seen = append(seen, id)
			opts = append(opts, option{id, note})
		}
	}
	for _, x := range m.st.Playbooks {
		add(deref(x.Model), "used by "+x.Name)
	}
	for _, x := range m.st.Sessions {
		add(deref(x.Model), "in a live session")
	}
	return m.push(newPick("Model of "+p.Name+" (or type an id)", opts, true, func(m *Model, v string) Cmd {
		stmt := "ALTER PLAYBOOK " + name(p.Name) + " SET model = " + quote(v)
		if v == "default" {
			stmt = "ALTER PLAYBOOK " + name(p.Name) + " RESET model"
		}
		return m.plan(change{stmt: stmt, facts: nowAfter("Model", orWord(deref(p.Model), "default"), v)})
	}))
}

const newVar = "New variable"

// pickVar chooses a variable of a playbook or an env set, then edits it.
// object is the statement's; launch the playbook whose sessions it reaches.
func (m *Model) pickVar(object, title string, vars []Var, launch string) step {
	opts := []option{{newVar, ""}}
	for _, v := range vars {
		opts = append(opts, option{v.Key, v.Shown()})
	}
	return newPick("Variables of "+title, opts, false, func(m *Model, key string) Cmd {
		var v Var
		for _, x := range vars {
			if x.Key == key {
				v = x
			}
		}
		how, val := "value", deref(v.Value)
		switch {
		case v.Ref != nil:
			how, val = "secret reference", *v.Ref
		case v.Blocked:
			how = "blocked"
		case v.Redacted:
			how, val = "secret reference", ""
		}
		fields := []field{choice("Set it as a", how, "value", "secret reference", "blocked"), {label: "Value", in: newInput(val), secret: true}}
		t := "Variable of " + title
		if key == newVar {
			fields = append([]field{{label: "Name", in: newInput("")}}, fields...)
		} else {
			t = key
			fields[0].choices = append(fields[0].choices, "removed")
		}
		return m.push(newForm(t, "A secret is a reference, such as keychain:name; blocked removes it even if the shell sets it.", fields, func(f []string) (change, string) {
			k := key
			if key == newVar {
				k, f = f[0], f[1:]
			}
			if k == "" {
				return change{}, "Give it a name."
			}
			c := change{launch: launch}
			switch f[0] {
			case "value":
				if credentialKey(k) && !plainSetting(f[1]) || credentialValue(f[1]) {
					return change{}, "That looks like a secret. Set it as a secret reference, so the value stays in your keychain."
				}
				c.stmt = "ALTER " + object + " SET VAR " + k + "=" + quote(f[1])
			case "secret reference":
				if f[1] == "" {
					return change{}, "Type the reference, such as keychain:name."
				}
				c.stmt = "ALTER " + object + " SET VAR " + k + " FROM " + quote(f[1])
			case "blocked":
				c.stmt = "ALTER " + object + " BLOCK VAR " + k
			case "removed":
				c.stmt = "ALTER " + object + " UNSET VAR " + k
			}
			return c, ""
		}))
	})
}

func playbookSettings(p Playbook) step {
	refresh := ""
	if p.Statusline.Refresh != nil {
		refresh = strconv.Itoa(*p.Statusline.Refresh)
	}
	was := []string{deref(p.Launcher), orWord(p.LoginProperty, "shared"), orWord(p.GlobalInstructions, "excluded"), orWord(p.Failover, "inherited"),
		deref(p.Agent), deref(p.Statusline.Command), refresh}
	return newForm("Settings of "+p.Name, "", []field{
		{label: "Launcher", in: newInput(was[0]), hint: "empty for none"},
		choice("Login", was[1], "shared", "isolated"),
		choice("Global instructions", was[2], "excluded", "inherited"),
		choice("Failover", was[3], "inherited", "on", "off"),
		{label: "Agent", in: newInput(was[4])},
		{label: "Status line", in: newInput(was[5]), hint: "a command"},
		{label: "Refresh, seconds", in: newInput(was[6])},
	}, func(v []string) (change, string) {
		var set, reset []string
		if v[0] != was[0] {
			set = append(set, "launcher = "+quote(v[0]))
		}
		for i, k := range []string{"login", "global_instructions", "failover"} {
			if v[i+1] != was[i+1] {
				set = append(set, k+" = "+quote(v[i+1]))
			}
		}
		if v[4] != was[4] {
			if v[4] == "" {
				reset = append(reset, "agent")
			} else {
				set = append(set, "agent = "+quote(v[4]))
			}
		}
		if n, err := strconv.Atoi(v[6]); v[6] != "" && (err != nil || n < 1) {
			return change{}, "Refresh is a whole number of seconds, or empty."
		}
		if v[5] == "" && was[5] != "" {
			reset = append(reset, "statusline") // its refresh goes with it
			return alter("PLAYBOOK "+name(p.Name), set, reset)
		}
		if v[5] != was[5] {
			set = append(set, "statusline.command = "+quote(v[5]))
		}
		if v[6] != was[6] {
			if v[6] == "" {
				reset = append(reset, "statusline.refresh")
			} else {
				set = append(set, "statusline.refresh = "+v[6])
			}
		}
		return alter("PLAYBOOK "+name(p.Name), set, reset)
	})
}

func accountSettings(a Account) step {
	keys := []string{"description", "model", "opus_model", "sonnet_model", "haiku_model"}
	was := []string{deref(a.Description), a.Models["model"], a.Models["opus_model"], a.Models["sonnet_model"], a.Models["haiku_model"]}
	fields := []field{choice("Who may use it", orWord(a.Access, "any"), "any", "listed")}
	for i, l := range []string{"Description", "Model", "Opus is", "Sonnet is", "Haiku is"} {
		fields = append(fields, field{label: l, in: newInput(was[i])})
	}
	return newForm("Settings of "+a.Name, "Its address and credential change together: type that statement.", fields, func(v []string) (change, string) {
		var set, reset []string
		if v[0] != orWord(a.Access, "any") {
			set = append(set, "access = "+quote(v[0]))
		}
		for i, k := range keys {
			switch {
			case v[i+1] == was[i]:
			case v[i+1] == "":
				reset = append(reset, k)
			default:
				set = append(set, k+" = "+quote(v[i+1]))
			}
		}
		return alter("ACCOUNT "+name(a.Name), set, reset)
	})
}

func newPlaybook() step {
	return newForm("New playbook", "", []field{
		{label: "Name", in: newInput("")},
		{label: "Install from", in: newInput(""), hint: "a git URL or a folder; empty starts from scratch"},
		{label: "Branch", in: newInput(""), hint: "of that source"},
		{label: "Launcher", in: newInput(""), hint: "the command that runs it; empty: its name"},
		choice("Login", "shared", "shared", "isolated"),
	}, func(v []string) (change, string) {
		if v[0] == "" {
			return change{}, "Give it a name."
		}
		s := "CREATE PLAYBOOK " + name(v[0])
		if v[1] != "" {
			s += " FROM " + quote(v[1])
			if v[2] != "" {
				s += " BRANCH " + quote(v[2])
			}
		} else if v[2] != "" {
			return change{}, "A branch needs a source to install from."
		}
		var set []string
		if v[3] != "" {
			set = append(set, "launcher = "+quote(v[3]))
		}
		if v[4] != "shared" {
			set = append(set, "login = "+quote(v[4]))
		}
		if len(set) > 0 {
			s += " SET " + strings.Join(set, ", ")
		}
		return change{stmt: s, then: obj{kPlaybook, v[0]}}, ""
	})
}

func newEnv() step {
	return newForm("New env set", "", []field{{label: "Name", in: newInput("")}, {label: "Description", in: newInput("")}}, func(v []string) (change, string) {
		if v[0] == "" {
			return change{}, "Give it a name."
		}
		s := "CREATE ENV " + name(v[0])
		if v[1] != "" {
			s += " DESCRIPTION " + quote(v[1])
		}
		return change{stmt: s, then: obj{kEnv, v[0]}}, ""
	})
}

func newAccount() step {
	return newForm("New account", "The credential is a reference, such as keychain:name; its value stays there.", []field{
		{label: "Name", in: newInput("")},
		choice("Provider", "anthropic", "anthropic", "gateway"),
		{label: "Address", in: newInput(""), hint: "a gateway's URL"},
		choice("Credential", "claude token", "claude token", "auth token", "api key", "claude login", "none"),
		{label: "Reference", in: newInput(""), secret: true},
		{label: "Model", in: newInput(""), hint: "the provider's name for it; may be empty"},
		{label: "Description", in: newInput("")},
	}, func(v []string) (change, string) {
		if v[0] == "" {
			return change{}, "Give it a name."
		}
		set := []string{"provider = " + quote(v[1])}
		if v[2] != "" {
			set = append(set, "base_url = "+quote(v[2]))
		}
		switch v[3] {
		case "claude login", "none":
			set = append(set, "auth = "+quote(strings.ReplaceAll(v[3], " ", "_")))
		default:
			if v[4] == "" {
				return change{}, "Type the credential's reference, such as keychain:name."
			}
			if credentialValue(v[4]) && !strings.Contains(v[4], ":") {
				return change{}, "That looks like the secret itself. Store it in your keychain and type its reference."
			}
			set = append(set, strings.ReplaceAll(v[3], " ", "_")+" FROM "+quote(v[4]))
		}
		if v[5] != "" {
			set = append(set, "model = "+quote(v[5]))
		}
		if v[6] != "" {
			set = append(set, "description = "+quote(v[6]))
		}
		return change{stmt: "CREATE ACCOUNT " + name(v[0]) + " SET " + strings.Join(set, ", "), then: obj{kAccount, v[0]}}, ""
	})
}
