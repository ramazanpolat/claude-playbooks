package tui

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

// The board: what needs a look comes first. The accounts' gauges are on
// top, the sessions sorted by state under them, and everything about the
// selected one beside the list, or under it on a narrow terminal.

type view int

const (
	vSessions view = iota
	vPlaybooks
	vAccounts
	vEnvs
	vDefaults
	vLog
	nViews
)

var viewNames = []string{"Sessions", "Playbooks", "Accounts", "Env sets", "Defaults", "Log"}

var groupings = []string{"state", "account", "playbook", "folder"}

// item is one line of a list. A heading is a stop for the cursor only when
// it is folded: unfolded, its sessions are.
type item struct {
	o      obj
	head   bool
	folded bool
	state  int // a heading's, or -1
	n      int
	group  string
}

func (i item) stop() bool { return !i.head || i.folded }

// place is where a view's cursor is: on an object, wherever the object goes
// when the rows are sorted again, and at an index once it is gone.
type place struct {
	at int
	on obj
}

func (p *place) settle(its []item) {
	p.at = max(0, min(p.at, len(its)-1))
	if len(its) == 0 {
		p.on = obj{}
		return
	}
	if p.on.kind != kNone && its[p.at].o != p.on {
		for i, it := range its {
			if it.o == p.on {
				p.at = i
			}
		}
	}
	for d := 0; d < len(its) && !its[p.at].stop(); d++ {
		if p.at+d < len(its) && its[p.at+d].stop() {
			p.at += d
		} else if p.at-d >= 0 && its[p.at-d].stop() {
			p.at -= d
		}
	}
	p.on = its[p.at].o
}

func (p *place) move(its []item, d int) {
	step := 1
	if d < 0 {
		step, d = -1, -d
	}
	for ; d > 0; d-- {
		i := p.at + step
		for i >= 0 && i < len(its) && !its[i].stop() {
			i += step
		}
		if i < 0 || i >= len(its) {
			break
		}
		p.at = i
	}
	if p.at < len(its) {
		p.on = its[p.at].o
	}
}

func (m *Model) items() []item {
	var out []item
	add := func(k kind, id string) { out = append(out, item{o: obj{k, id}}) }
	switch m.view {
	case vSessions:
		return m.sessionItems()
	case vPlaybooks:
		n := map[string]int{}
		for _, s := range m.st.Sessions {
			n[s.Playbook]++
		}
		ps := append([]Playbook{}, m.st.Playbooks...)
		sort.SliceStable(ps, func(i, j int) bool {
			if a, b := n[ps[i].Name], n[ps[j].Name]; a != b {
				return a > b
			}
			return ps[i].Name < ps[j].Name
		})
		for _, p := range ps {
			if matches(m.filter, p.Name, deref(p.Launcher), deref(p.Description), deref(p.Model), deref(p.Account), strings.Join(p.Envs, " ")) {
				add(kPlaybook, p.Name)
			}
		}
	case vAccounts:
		for _, n := range m.st.accountNames() {
			if matches(m.filter, n) {
				add(kAccount, n)
			}
		}
	case vEnvs:
		for _, e := range m.st.Envs {
			if matches(m.filter, e.Name, e.Description) {
				add(kEnv, e.Name)
			}
		}
	case vDefaults:
		add(kDefaults, "DEFAULTS")
	case vLog:
		for i := len(m.log) - 1; i >= 0; i-- {
			if matches(m.filter, m.log[i].what, m.log[i].text) {
				add(kLog, strconv.Itoa(i))
			}
		}
	}
	return out
}

func (m *Model) sessionItems() []item {
	by := map[string][]*Session{}
	var keys []string
	for _, s := range m.st.sessions(func(s *Session) bool {
		return matches(m.filter, s.title(), s.Playbook, deref(s.Account), s.Cwd, s.worktree(), s.worktreePath(), deref(s.Model), modelName(deref(s.Model)), s.SessionID)
	}) {
		var k string
		switch groupings[m.group] {
		case "state":
			k = stateNames[s.state(m.now)]
		case "account":
			k = orWord(deref(s.Account), "no account known")
		case "playbook":
			k = m.short(s.Playbook)
		case "folder":
			k = m.short(s.Cwd)
		}
		if by[k] == nil {
			keys = append(keys, k)
		}
		by[k] = append(by[k], s)
	}
	sort.SliceStable(keys, func(i, j int) bool {
		a, b := by[keys[i]], by[keys[j]]
		if groupings[m.group] == "state" {
			return a[0].state(m.now) < b[0].state(m.now)
		}
		if len(a) != len(b) {
			return len(a) > len(b)
		}
		return keys[i] < keys[j]
	})
	var out []item
	for _, k := range keys {
		h := item{o: obj{kGroup, k}, head: true, folded: m.folds[k] && m.filter == "", state: -1, n: len(by[k]), group: k}
		if groupings[m.group] == "state" {
			h.state = by[k][0].state(m.now)
		}
		out = append(out, h)
		if h.folded {
			continue
		}
		for _, s := range by[k] {
			out = append(out, item{o: obj{kSession, s.SessionID}, group: k})
		}
	}
	return out
}

// current is what the cursor is on.
func (m *Model) current() obj {
	p := &m.places[m.view]
	p.settle(m.items())
	return p.on
}

// reveal moves the board to an object.
func (m *Model) reveal(o obj) {
	v, ok := map[kind]view{kSession: vSessions, kPlaybook: vPlaybooks, kAccount: vAccounts, kEnv: vEnvs, kDefaults: vDefaults}[o.kind]
	if !ok {
		return
	}
	m.view, m.filter, m.typing, m.page = v, "", false, nil
	for _, it := range m.items() {
		if s := m.st.session(o.id); o.kind == kSession && s != nil && it.folded && groupings[m.group] == "state" && it.state == s.state(m.now) {
			m.folds[it.group] = false
		}
	}
	m.places[v].on = o
	m.places[v].settle(m.items())
}

func (m *Model) header() string {
	counts := []int{len(m.st.Sessions), len(m.st.Playbooks), len(m.st.accountNames()), len(m.st.Envs), 0, len(m.log)}
	gap := "   "
	if m.w < 100 {
		gap = "  "
	}
	l := "  "
	for i, n := range viewNames {
		c := ""
		if counts[i] > 0 {
			c = " " + strconv.Itoa(counts[i])
		}
		if view(i) == m.view {
			l += fg(m.th.accent).Bold(true).Underline(true).Render(n) + c + gap
		} else {
			l += m.th.dim(n+c) + gap
		}
	}
	r := ""
	switch {
	case m.typing:
		r = m.th.dim("filter ") + m.filterIn.view(24, nil)
	case m.filter != "":
		r = m.th.dim("filter ") + truncate(m.filter, 24)
	case m.view == vSessions && len(m.st.Sessions) > 0:
		r = m.th.dim("by " + groupings[m.group])
	}
	if r == "" {
		return fit(l, m.w)
	}
	return fit(l, m.w-width(r)-2) + " " + r + " "
}

// strip is a line per account with live sessions: how much is used, when it
// resets, and whether it lasts.
func (m *Model) strip(most int) []string {
	th := m.th
	var out []string
	for _, name := range m.st.accountNames() {
		ss := m.st.sessionsOn(name)
		if len(ss) == 0 {
			continue
		}
		if len(out) == most {
			break
		}
		l := "  " + fit(name, 14) + th.dim(fmt.Sprintf("%3d live  ", len(ss)))
		u := m.st.usage(name)
		if u == nil || u.State != "reported" {
			word := "no usage reported"
			if u != nil && u.State == "not_seen" {
				word = "no usage seen yet"
			}
			out = append(out, l+th.dim(word))
			continue
		}
		rest, note := m.w-width(l)-1, ""
		if m.w >= 100 {
			if p := pace(u.SevenDay, oneWeek, m.now); p != "" {
				note = "week " + p
			} else if p := pace(u.FiveHour, fiveHours, m.now); p != "" {
				note = "5h " + p
			}
			rest -= 28
		}
		bar := max(4, rest/2-18)
		one := func(k string, w *UsageWindow) string {
			switch {
			case w == nil:
				return th.dim(fit(k+" -", bar+18))
			case w.Reset:
				return th.dim(fit(k+" reset", bar+18))
			}
			return th.dim(k+" ") + render(th.gauge(w.UsedPercentage, bar)) + fmt.Sprintf(" %3.0f%%", w.UsedPercentage) +
				th.dim(fit(" "+until(parseTime(w.ResetsAt).Sub(m.now)), 9)) + " "
		}
		out = append(out, l+one("5h", u.FiveHour)+one("7d", u.SevenDay)+fg(th.warn).Render(note))
	}
	return out
}

const wideFrom = 104 // the width at which the detail goes beside the list

// board is the screen's body: header, accounts, list, detail.
func (m *Model) board(h int) []string {
	its := m.items()
	p := &m.places[m.view]
	p.settle(its)
	out := []string{m.header()}
	if m.view == vSessions && h >= 16 {
		most := 3
		if h >= 32 {
			most = 6
		}
		if s := m.strip(most); len(s) > 0 {
			out = append(append(out, ""), s...)
		}
	}
	out = append(out, m.th.rule(m.w))
	h = max(1, h-len(out))
	if m.view == vDefaults {
		d := m.detail(p.on, m.w-4, true)
		for i := range d {
			d[i] = "  " + d[i]
		}
		return append(out, block(d, m.w, h)...)
	}
	if len(its) == 0 {
		return append(out, block([]string{"", "  " + m.th.dim(m.empty())}, m.w, h)...)
	}
	var head func(int) string
	if m.view == vSessions {
		head = m.sessionHead
	}
	return append(out, m.listAndDetail(len(its), p.at, h, head, func(i, w int) string { return m.line(its[i], i == p.at, w) }, p.on)...)
}

// listAndDetail lays a list of n lines out with the detail of the one the
// cursor is on.
func (m *Model) listAndDetail(n, at, h int, head func(w int) string, line func(i, w int) string, o obj) []string {
	lw, lh := m.w, h
	wide, under := m.w >= wideFrom, 0
	if wide {
		lw = m.w - min(56, m.w*2/5) - 2
	} else if h >= 11 {
		under = 4
		lh = h - under - 1
	}
	var list []string
	rows := lh
	if head != nil && lh >= 6 {
		list, rows = append(list, head(lw)), lh-1
	}
	for i := window(n, at, rows); i < n && len(list) < lh; i++ {
		list = append(list, line(i, lw))
	}
	if wide {
		rw := m.w - lw - 2
		d := m.detail(o, rw-1, false)
		if len(d) > h {
			d = append(d[:h-1:h-1], m.th.dim("o shows the rest"))
		}
		return m.th.beside(list, d, lw, rw, h)
	}
	out := block(list, m.w, lh)
	if under > 0 {
		out = append(append(out, m.th.rule(m.w)), block(m.brief(o), m.w, under)...)
	}
	return out
}

func (m *Model) empty() string {
	if m.filter != "" {
		return "Nothing matches the filter. esc clears it."
	}
	return []string{
		"No live Claude Code sessions. Past ones: <launcher> --resume.",
		"No playbooks yet. n makes one.",
		"No accounts yet. n adds one.",
		"No env sets yet. n makes one.",
		"",
		"Nothing yet. What you change, copy and export here is listed.",
	}[m.view]
}

func (m *Model) description(o obj) string {
	switch o.kind {
	case kPlaybook:
		if p := m.st.playbook(o.id); p != nil {
			return deref(p.Description)
		}
	case kAccount:
		if a := m.st.account(o.id); a != nil {
			return deref(a.Description)
		}
	case kEnv:
		if e := m.st.env(o.id); e != nil {
			return e.Description
		}
	}
	return ""
}

// brief is the preview under the list: the first lines that say something.
func (m *Model) brief(o obj) []string {
	th, w := m.th, m.w-4
	var l []string
	if x := m.st.session(o.id); o.kind == kSession && x != nil {
		st, c := "idle for "+since(m.now.Sub(x.active())), th.mute
		switch {
		case x.AtLimit != nil:
			st, c = "limit resets in "+until(parseTime(x.AtLimit.ResetsAt).Sub(m.now)), th.bad
		case x.state(m.now) == stWork:
			st, c = "working", th.good
		case x.AccountAtLimit != nil:
			st, c = "account at its limit for "+until(parseTime(x.AccountAtLimit.ResetsAt).Sub(m.now)), th.bad
		}
		where := []string{}
		for _, v := range []string{deref(x.Account), modelName(deref(x.Model))} {
			if v != "" {
				where = append(where, v)
			}
		}
		wt := ""
		if v := x.worktree(); v != "" {
			wt = ", worktree " + v
		}
		l = []string{th.strong(truncate(x.title(), w-width(st)-2)) + "  " + fg(c).Render(st),
			strings.Join(append(where, midTruncate(m.short(x.Cwd), max(10, w-40))), th.dim(", ")),
			th.dim(orWord(deref(x.TTY), "no terminal") + ", pid " + strconv.Itoa(x.PID) + ", started " + since(m.now.Sub(parseTime(x.StartedAt))) + " ago" + wt),
			th.dim(x.Resume)}
	} else {
		for _, x := range m.detail(o, w, false) {
			if strings.TrimSpace(x) != "" && len(l) < 5 {
				l = append(l, x)
			}
		}
		// A description goes beside the name, to leave the lines to the rest.
		if d := m.description(o); d != "" && len(l) > 1 && width(d) <= w {
			l = append([]string{truncate(l[0]+"  "+d, w)}, l[2:]...)
		}
		l = l[:min(len(l), 4)]
	}
	for i := range l {
		l[i] = "  " + l[i]
	}
	return l
}

func (m *Model) line(it item, sel bool, w int) string {
	mute, name := fg(m.th.mute), plain
	if sel {
		name = name.Bold(true)
	}
	switch it.o.kind {
	case kGroup:
		c := mute
		if it.state >= 0 {
			c = fg(m.stateColor(it.state))
		}
		folded := ""
		if it.folded {
			folded = "  folded"
		}
		return m.th.row(w, sel, cell{t: " " + it.o.id, s: c.Bold(true)}, cell{t: " " + strconv.Itoa(it.n)}, cell{t: folded, s: mute})
	case kSession:
		if s := m.st.session(it.o.id); s != nil {
			return m.sessionLine(s, sel, w)
		}
	case kPlaybook:
		p := m.st.playbook(it.o.id)
		if p == nil {
			break
		}
		cs := []cell{{" " + p.Name, 20, name, false}, {" " + deref(p.Account), 14, mute, false}, {" " + modelName(deref(p.Model)), 14, mute, false}}
		if rest := w - 1 - 48 - 16; rest >= 12 {
			cs = append(cs, cell{" " + strings.Join(p.Envs, ", "), rest, mute, false})
		}
		return m.th.row(w, sel, append(append(cs, cell{t: " "}), m.tally(m.st.sessionsOf(p.Name))...)...)
	case kAccount:
		cs := []cell{{" " + it.o.id, 18, name, false}}
		u := m.st.usage(it.o.id)
		if u != nil && u.State == "reported" {
			bar := max(4, (w-1-18-16-18)/2)
			for _, x := range []struct {
				k string
				w *UsageWindow
			}{{"5h", u.FiveHour}, {"7d", u.SevenDay}} {
				cs = append(append(append(cs, cell{t: x.k + " ", s: mute}), m.th.gauge(used(x.w), bar)...), cell{t: fmt.Sprintf("%4.0f%% ", used(x.w))})
			}
		} else {
			word := "no usage reported"
			if u == nil || u.State == "not_seen" {
				word = "no usage seen yet"
			}
			cs = append(cs, cell{word, w - 1 - 18 - 16, mute, false})
		}
		return m.th.row(w, sel, append(append(cs, cell{t: " "}), m.tally(m.st.sessionsOn(it.o.id))...)...)
	case kEnv:
		e := m.st.env(it.o.id)
		if e == nil {
			break
		}
		by := plural(len(e.UsedBy), "playbook")
		if e.Default {
			by = "every playbook"
		}
		return m.th.row(w, sel, cell{" " + e.Name, 20, name, false}, cell{plural(len(e.Vars), "variable"), 14, mute, false},
			cell{by, 15, mute, false}, cell{e.Description, max(0, w-50), mute, false})
	case kLog:
		i, _ := strconv.Atoi(it.o.id)
		if i < len(m.log) {
			x := m.log[i]
			return m.th.row(w, sel, cell{x.at.Format(" 15:04:05  "), 0, mute, false}, cell{x.what, 10, plain, false}, cell{x.text, max(0, w-22), name, false})
		}
	}
	return strings.Repeat(" ", w)
}

func (m *Model) sessionLine(s *Session, sel bool, w int) string {
	return m.th.row(w, sel, m.sessionCells(s, sel, w)...)
}

// column is one of a session row's columns after its title.
type column struct {
	head string
	w    int
	of   func(*Session) string
}

// titleLeast is what a session's title keeps while columns are added, and
// titleGood what it keeps while they grow past their usual width.
const titleLeast, titleGood = 24, 40

// sessionColumns are the columns a row of w cells has room for, as wide as
// what is in them, and what is left for the title. The account comes first
// and in full: it is the last to go on a narrow screen. The others stay at
// their usual width until the title has room.
func (m *Model) sessionColumns(w int) (title int, cols []column) {
	title = w - 1 - 3 - 7
	pb := column{"Playbook", 14, func(s *Session) string {
		if strings.HasPrefix(s.Playbook, "/") {
			return base(s.Playbook)
		}
		return s.Playbook
	}}
	acct := column{"Account", math.MaxInt - 1, func(s *Session) string { return deref(s.Account) }}
	wt := column{"Worktree", 30, func(s *Session) string { return s.worktree() }}
	dir := column{"Folder", 16, func(s *Session) string { return base(s.Cwd) }}
	got, full := map[string]column{}, map[string]int{}
	order := []column{acct, pb, wt, dir}
	for _, c := range order {
		n := 0
		for i := range m.st.Sessions {
			n = max(n, width(c.of(&m.st.Sessions[i])))
		}
		if n == 0 {
			continue // nothing to show in it
		}
		// One cell more for the gap before it.
		full[c.head] = max(n, width(c.head)) + 1
		want := min(full[c.head]-1, c.w) + 1
		if c.w = min(want, title-titleLeast); c.w < min(want, 13) {
			continue
		}
		title -= c.w
		got[c.head] = c
	}
	for _, c := range order {
		if c, ok := got[c.head]; ok {
			more := max(0, min(full[c.head]-c.w, title-titleGood))
			c.w += more
			title -= more
			got[c.head] = c
		}
	}
	for _, c := range []column{pb, acct, dir, wt} {
		if c, ok := got[c.head]; ok {
			cols = append(cols, c)
		}
	}
	return title, cols
}

// sessionHead names the columns of the rows under it.
func (m *Model) sessionHead(w int) string {
	mute := fg(m.th.mute)
	title, cols := m.sessionColumns(w)
	cs := []cell{{"   Session", title + 3, mute, false}}
	for _, c := range cols {
		cs = append(cs, cell{" " + c.head, c.w, mute, false})
	}
	return m.th.row(w, false, append(cs, cell{"Active ", 7, mute, true})...)
}

// sessionCells is a session's row: its mark, title, columns and when it was
// last active.
func (m *Model) sessionCells(s *Session, sel bool, w int) []cell {
	mute, name := fg(m.th.mute), plain
	if sel {
		name = name.Bold(true)
	}
	mark := m.mark(s)
	mark.t, mark.w = " "+mark.t, 3
	when := since(m.now.Sub(s.active()))
	switch s.state(m.now) {
	case stLimit:
		when = "limit"
	case stWork:
		when = "now"
	}
	title, cols := m.sessionColumns(w)
	cs := []cell{mark, {s.title(), title, name, false}}
	for _, c := range cols {
		// From the middle: a branch's end says more than its start.
		cs = append(cs, cell{" " + midTruncate(c.of(s), c.w-1), c.w, mute, false})
	}
	return append(cs, cell{when + " ", 7, mute, true})
}
