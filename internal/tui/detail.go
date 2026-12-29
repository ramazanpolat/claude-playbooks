package tui

import (
	"fmt"
	"image/color"
	"sort"
	"strconv"
	"strings"
	"time"
)

func (m *Model) stateColor(st int) color.Color {
	return []color.Color{m.th.bad, m.th.good, m.th.accent, m.th.mute, m.th.mute}[st]
}

// mark is a session's state in two cells. A hollow square is an idle
// session whose account is at a limit: it could not go on if asked.
func (m *Model) mark(s *Session) cell {
	st := s.state(m.now)
	if st != stLimit && s.AccountAtLimit != nil {
		return cell{"□ ", 2, fg(m.th.bad), false}
	}
	return cell{stateMarks[st] + " ", 2, fg(m.stateColor(st)), false}
}

// tally counts sessions by state: ■1 ●2 ○5 ·9
func (m *Model) tally(ss []*Session) []cell {
	var n [5]int
	for _, s := range ss {
		n[s.state(m.now)]++
	}
	n[stRecent] += n[stToday]
	var out []cell
	for _, st := range []int{stLimit, stWork, stRecent, stQuiet} {
		if n[st] > 0 {
			out = append(out, cell{stateMarks[st] + strconv.Itoa(n[st]) + " ", 0, fg(m.stateColor(st)), false})
		}
	}
	return out
}

// sheet collects the lines of a detail.
type sheet struct {
	m   *Model
	w   int
	out []string
}

func (s *sheet) add(l ...string) { s.out = append(s.out, l...) }

func (s *sheet) text(t string, c color.Color) {
	for _, l := range wrap(t, s.w) {
		if c != nil {
			l = fg(c).Render(l)
		}
		s.add(l)
	}
}

// kvw is the width of a detail's labels.
const kvw = 15

func (s *sheet) kv(k, v string) {
	if v == "" {
		return
	}
	for i, l := range wrap(v, max(8, s.w-kvw)) {
		if i > 0 {
			k = ""
		}
		s.add(s.m.th.dim(pad(k, kvw)) + l)
	}
}

func (s *sheet) head(t string) { s.add("", s.m.th.dim(t)) }

func (s *sheet) list(ss []*Session, most int) {
	sort.SliceStable(ss, func(i, j int) bool { return ss[i].state(s.m.now) < ss[j].state(s.m.now) })
	s.head(plural(len(ss), "live session"))
	for i, x := range ss {
		if i == most {
			s.add(s.m.th.dim(fmt.Sprintf("  and %d more", len(ss)-most)))
			return
		}
		s.add(render([]cell{s.m.mark(x)}) + fit(x.title(), s.w-7) + s.m.th.dim(fmt.Sprintf("%5s", since(s.m.now.Sub(x.active())))))
	}
}

func (s *sheet) meter(k string, w *UsageWindow, length time.Duration) {
	if w == nil {
		return
	}
	th := s.m.th
	if w.Reset {
		s.add(th.dim(pad(k, kvw)) + "reset since the last figure")
		return
	}
	s.add(th.dim(pad(k, kvw)) + render(th.gauge(w.UsedPercentage, max(6, s.w-kvw-6-9))) + fmt.Sprintf(" %3.0f%%", w.UsedPercentage) +
		th.dim("  "+until(parseTime(w.ResetsAt).Sub(s.m.now))))
	if p := pace(w, length, s.m.now); p != "" {
		s.add(strings.Repeat(" ", kvw) + fg(th.level(max(70, w.UsedPercentage))).Render(p))
	}
}

func (s *sheet) vars(vs []Var, layers bool) {
	for _, v := range vs {
		l := v.Key + "  " + s.m.th.dim(v.Shown())
		if layers {
			l = v.Key + "  " + s.m.th.dim(v.Shown()+", from "+v.LayerName())
		}
		s.add(l)
	}
}

// detail is everything about one object in w cells. full adds what only its
// own page has room for.
func (m *Model) detail(o obj, w int, full bool) []string {
	s := &sheet{m: m, w: w}
	most := 10
	if full {
		most = 1000
	}
	switch o.kind {
	case kSession:
		x := m.st.session(o.id)
		if x == nil {
			return []string{m.th.dim("This session has ended.")}
		}
		m.sessionDetail(s, x)
	case kPlaybook:
		p := m.st.playbook(o.id)
		if p == nil {
			return []string{m.th.dim("No such playbook now.")}
		}
		m.playbookDetail(s, p, full, most)
	case kAccount:
		m.accountDetail(s, o.id, full, most)
	case kEnv:
		e := m.st.env(o.id)
		if e == nil {
			return []string{m.th.dim("No such env set now.")}
		}
		s.add(m.th.strong(e.Name))
		if e.Description != "" {
			s.text(e.Description, nil)
		}
		s.add("")
		s.kv("Used by", orWord(strings.Join(e.UsedBy, ", "), "no playbook"))
		if e.Default {
			s.kv("Default", "under every playbook")
		}
		s.head(plural(len(e.Vars), "variable"))
		s.vars(e.Vars, false)
	case kDefaults:
		d := m.st.Defaults
		s.text("What every playbook starts from. A playbook's own settings come on top.", nil)
		s.add("")
		s.kv("Env sets", orWord(strings.Join(d.Envs, ", "), "none"))
		s.kv("Account", orWord(deref(d.Account), "none, the machine's login"))
		helper := orWord(deref(d.SecretHelper), "none")
		if d.SecretHelperFrom != nil {
			helper += " (from " + *d.SecretHelperFrom + ")"
		}
		s.kv("Secret helper", helper)
		f := orWord(d.Failover, "off")
		if len(d.FailoverAccounts) > 0 {
			f += ", to " + strings.Join(d.FailoverAccounts, ", then ")
		}
		s.kv("Failover", f)
		if d.MachineModels != nil {
			s.kv("Machine models", usableModels(d.MachineModels))
		}
	case kGroup:
		s.add(m.th.strong(o.id), "", m.th.dim("Folded. enter opens it."))
	case kLog:
		if i, err := strconv.Atoi(o.id); err == nil && i < len(m.log) {
			s.add(m.log[i].at.Format("15:04:05")+"  "+m.log[i].what, "")
			s.text(m.log[i].text, m.th.accent)
		}
	}
	return s.out
}

func orWord(s, none string) string {
	if s == "" {
		return none
	}
	return s
}

func (m *Model) sessionDetail(s *sheet, x *Session) {
	for _, l := range wrap(x.title(), s.w) {
		s.add(m.th.strong(l))
	}
	switch st := x.state(m.now); st {
	case stLimit:
		s.text("Stopped at the "+x.AtLimit.name()+" limit. Resets in "+until(parseTime(x.AtLimit.ResetsAt).Sub(m.now))+".", m.th.bad)
		if room := m.withRoom(deref(x.Account)); len(room) > 0 {
			s.text("Has room: "+strings.Join(room, ", "), nil)
		}
	case stWork:
		word := "Working"
		if v := deref(x.Status); v != "busy" {
			word += " (" + v + ")"
		}
		s.text(word, m.th.good)
	default:
		s.text("Idle for "+since(m.now.Sub(x.active())), m.th.mute)
		if l := x.AccountAtLimit; l != nil {
			s.text("Its account is at the "+l.name()+" limit for another "+until(parseTime(l.ResetsAt).Sub(m.now))+".", m.th.bad)
		}
	}
	s.add("")
	s.kv("Playbook", m.short(x.Playbook))
	s.kv("Account", orWord(deref(x.Account), "not known, cpb did not start it"))
	s.kv("Model", modelName(deref(x.Model)))
	s.kv("Folder", m.short(x.Cwd))
	s.kv("Worktree", x.worktree())
	if p := x.worktreePath(); p != "" && p != x.Cwd {
		s.kv("", m.short(p))
	}
	s.kv("Terminal", orWord(deref(x.TTY), "none, in the background")+", pid "+strconv.Itoa(x.PID))
	s.kv("Started", since(m.now.Sub(parseTime(x.StartedAt)))+" ago")
	s.head("Resume it once it ends (y copies this)")
	s.text(x.Resume, nil)
}

// withRoom names the accounts under 70% of both windows, except one.
func (m *Model) withRoom(except string) []string {
	var out []string
	for _, a := range m.st.Accounts {
		u := m.st.usage(a.Name)
		if a.Name == except || u == nil || u.SevenDay == nil || used(u.SevenDay) >= 70 || used(u.FiveHour) >= 70 {
			continue
		}
		out = append(out, fmt.Sprintf("%s (%.0f%% of the week used)", a.Name, used(u.SevenDay)))
	}
	return out
}

// used is what a window has used now: nothing once it has reset.
func used(w *UsageWindow) float64 {
	if w == nil || w.Reset {
		return 0
	}
	return w.UsedPercentage
}

func (m *Model) playbookDetail(s *sheet, p *Playbook, full bool, most int) {
	s.add(m.th.strong(p.Name) + m.th.dim("  "+deref(p.Version)))
	if d := deref(p.Description); d != "" {
		s.text(d, nil)
	}
	s.add("")
	s.kv("Launcher", orWord(deref(p.Launcher), "none, cpb run "+p.Name))
	acct := strings.Join(p.Accounts, ", then ")
	if acct == "" && p.Account != nil {
		acct = *p.Account + " (the default)"
	}
	s.kv("Account", orWord(acct, "cannot be resolved"))
	s.kv("Model", orWord(modelName(deref(p.Model)), "Claude Code's own default"))
	s.kv("Login", p.Login())
	s.kv("Env sets", orWord(strings.Join(p.Envs, ", "), "none"))
	s.kv("Agent", deref(p.Agent))
	var plugins, servers, skills []string
	for _, x := range p.Plugins {
		n := x.ID
		if !x.Enabled {
			n += " (disabled)"
		}
		plugins = append(plugins, n)
	}
	for _, x := range p.MCPServers {
		servers = append(servers, x.Name)
	}
	for _, x := range p.Skills {
		skills = append(skills, x.Name)
	}
	s.kv("Plugins", strings.Join(plugins, ", "))
	if !full {
		s.kv("MCP servers", strings.Join(servers, ", "))
		s.kv("Skills", strings.Join(skills, ", "))
		if len(p.Vars) > 0 {
			s.head("Its own variables")
			s.vars(p.Vars, false)
		}
	} else {
		var mk []string
		for _, x := range p.Marketplaces {
			mk = append(mk, x.Name)
		}
		s.kv("Marketplaces", strings.Join(mk, ", "))
		s.kv("Instructions", "global ones "+orWord(p.GlobalInstructions, "excluded"))
		s.kv("Failover", p.Failover)
		if c := deref(p.Statusline.Command); c != "" {
			if p.Statusline.Refresh != nil {
				c += fmt.Sprintf(" (every %d s)", *p.Statusline.Refresh)
			}
			s.kv("Status line", c)
		}
		s.kv("Folder", m.short(p.Path))
		if p.Source != nil {
			src := maskURL(p.Source.URL)
			if p.Source.Branch != nil {
				src += " (branch " + *p.Source.Branch + ")"
			}
			s.kv("Installed from", src)
		} else if p.Linked != nil {
			s.kv("Linked to", m.short(*p.Linked))
		}
		m.effectiveVars(s, p)
		if len(p.MCPServers) > 0 {
			s.head("MCP servers")
			for _, x := range p.MCPServers {
				target := deref(x.Command)
				if x.URL != nil {
					target = maskURL(*x.URL)
				}
				s.text(x.Name+"  "+x.Transport+"  "+target, nil)
				for _, v := range append(append([]Var{}, x.Env...), x.Headers...) {
					s.add("  " + v.Key + "  " + m.th.dim(v.Shown()))
				}
			}
		}
		if len(p.Skills) > 0 {
			s.head("Skills")
			for _, x := range p.Skills {
				s.add(x.Name + "  " + m.th.dim(x.Mode+" from "+m.short(x.Source)))
			}
		}
		if len(p.Tools.Allow)+len(p.Tools.Deny) > 0 {
			s.head("Tool rules")
			for _, r := range p.Tools.Allow {
				s.add("allow  " + r)
			}
			for _, r := range p.Tools.Deny {
				s.add("deny   " + r)
			}
		}
		if p.ModelPicker != nil && len(p.ModelPicker.Options) > 0 {
			s.head("Model picker, " + p.ModelPicker.Mode)
			for _, r := range p.ModelPicker.Options {
				s.add(r.Model + "  " + m.th.dim(deref(r.Label)))
			}
		}
	}
	if ss := m.st.sessionsOf(p.Name); len(ss) > 0 {
		s.list(ss, most)
	}
}

// effectiveVars are the variables a launch gets, from EXPLAIN, which is read
// when the page opens.
func (m *Model) effectiveVars(s *sheet, p *Playbook) {
	e := m.explained
	switch {
	case e.name != p.Name || e.err == "" && e.data == nil:
		s.head("Variables at launch: reading…")
	case e.err != "":
		s.head("Its own variables (EXPLAIN failed)")
		s.text(e.err, m.th.warn)
		s.vars(p.Vars, false)
	case len(e.data.Vars) == 0:
		s.head("No variables at launch")
	default:
		s.head("Variables at launch, and the layer each comes from")
		s.vars(e.data.Vars, true)
	}
}

func (m *Model) accountDetail(s *sheet, name string, full bool, most int) {
	a, u := m.st.account(name), m.st.usage(name)
	title := m.th.strong(name)
	if a != nil && a.Default {
		title += m.th.dim("  the default")
	}
	s.add(title)
	switch {
	case a != nil && deref(a.Description) != "":
		s.text(*a.Description, nil)
	case a == nil && name == "machine":
		s.text("This machine's own Claude login", nil)
	case a == nil && strings.HasPrefix(name, "playbook:"):
		s.text("That playbook's own Claude login", nil)
	}
	s.add("")
	switch {
	case u == nil || u.State == "not_seen":
		s.add(m.th.dim("No session has reported its usage yet."))
	case u.State == "not_reported":
		s.add(m.th.dim("Its provider reports no usage."))
	default:
		s.meter("5 hours", u.FiveHour, fiveHours)
		s.meter("Week", u.SevenDay, oneWeek)
		if u.SeenAt != nil {
			s.kv("Seen", since(m.now.Sub(parseTime(*u.SeenAt)))+" ago")
		}
	}
	if a != nil {
		s.add("")
		s.kv("Provider", a.Provider)
		s.kv("Address", maskURL(deref(a.BaseURL)))
		cred := strings.ReplaceAll(a.Auth, "_", " ")
		if a.AuthRef != nil {
			cred += " from " + *a.AuthRef
		} else if a.AuthPlaintext {
			cred += " (plaintext)"
		}
		s.kv("Credential", cred)
		var slots []string
		for k := range a.Models {
			slots = append(slots, k)
		}
		sort.Strings(slots)
		for _, k := range slots {
			s.kv(strings.ReplaceAll(k, "_", " "), a.Models[k])
		}
		s.kv("Usable models", usableModels(a.UsableModels))
		if a.Access == "listed" {
			s.kv("Access", "only playbooks that name it")
		}
		s.kv("Used by", orWord(strings.Join(a.UsedBy, ", "), "no playbook names it"))
	}
	if ss := m.st.sessionsOn(name); len(ss) > 0 {
		s.list(ss, most)
	}
}

// usableModels is a models list as the detail shows it: no list is not
// known, an empty one is none.
func usableModels(list []string) string {
	if list == nil {
		return "not known"
	}
	return orWord(strings.Join(list, ", "), "none")
}
