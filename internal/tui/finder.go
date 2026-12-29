package tui

import (
	"sort"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// finder is one line to type in that everything answers: sessions,
// playbooks, accounts, env sets, and what can be done with them.
type finder struct {
	in  input
	k   int // which of findKinds
	pos int
	on  hit
}

var findKinds = []string{"All", "Sessions", "Playbooks", "Accounts", "Env sets", "Actions"}

type hit struct {
	o     obj
	do    string // an action's label; "" goes to the object
	score int
}

func (h hit) same(x hit) bool { return h.o == x.o && h.do == x.do }

// score ranks a word against fields: a whole field beats a word's start,
// which beats its middle, and the first field beats the rest. 0: no match.
func score(word string, fields ...string) int {
	best := 0
	for i, f := range fields {
		f = strings.ToLower(f)
		s := 0
		switch j := strings.Index(f, word); {
		case f == word:
			s = 100
		case j == 0:
			s = 80
		case j > 0 && !letter(f[j-1]):
			s = 60
		case j > 0:
			s = 30
		}
		if i > 0 {
			s /= 2
		}
		best = max(best, s)
	}
	return best
}

// inPath is whether a path has text in it, in lower case, as the screen
// shows it. Text that starts with / is looked for in the whole path too, as
// one copied from a shell; other text is not, since the home folder's own
// name is in nearly every path.
func (m *Model) inPath(path, text string) bool {
	return strings.Contains(strings.ToLower(m.short(path)), text) ||
		strings.HasPrefix(text, "/") && strings.Contains(strings.ToLower(path), text)
}

func letter(b byte) bool { return b >= 'a' && b <= 'z' || b >= '0' && b <= '9' || b >= 0x80 }

// stateWords are what is: takes for each state.
var stateWords = []string{"limit", "working", "idle", "idle", "quiet"}

func (m *Model) hits() []hit {
	f := m.find
	terms := strings.Fields(strings.ToLower(f.in.String()))
	var out []hit
	// add keeps a hit every term matches. session is set for sessions only:
	// is:<state>, @<account>, cwd:<folder> and wt:<worktree> narrow those.
	add := func(k int, h hit, bonus int, session *Session, fields ...string) {
		if f.k != 0 && f.k != k {
			return
		}
		sum := 0
		for _, t := range terms {
			s := 0
			switch {
			case strings.HasPrefix(t, "is:"):
				if session != nil && strings.HasPrefix(stateWords[session.state(m.now)], t[3:]) {
					s = 50
				}
			case strings.HasPrefix(t, "@"):
				if session != nil && strings.HasPrefix(strings.ToLower(deref(session.Account)), t[1:]) {
					s = 50
				}
			case strings.HasPrefix(t, "cwd:"):
				if session != nil && m.inPath(session.Cwd, t[4:]) {
					s = 50
				}
			case strings.HasPrefix(t, "wt:"):
				if session != nil && session.worktree() != "" && (matches(t[3:], session.worktree()) || m.inPath(session.worktreePath(), t[3:])) {
					s = 50
				}
			default:
				s = score(t, fields...)
				if s == 0 && session != nil && strings.HasPrefix(t, "/") && (m.inPath(session.Cwd, t) || m.inPath(session.worktreePath(), t)) {
					s = 15 // as score's middle of a later field
				}
			}
			if s == 0 {
				return
			}
			sum += s
		}
		h.score = sum*10 + bonus
		out = append(out, h)
	}
	all := len(terms) == 0 && f.k == 0
	for i, s := range m.st.sessions(func(*Session) bool { return true }) {
		if st := s.state(m.now); !all || st <= stRecent { // nothing typed: what needs a look or moves
			add(1, hit{o: obj{kSession, s.SessionID}}, 300-60*st-min(i, 59), s, s.title(), s.Playbook, deref(s.Account), base(s.Cwd), s.worktree(), m.short(s.Cwd), m.short(s.worktreePath()), modelName(deref(s.Model)))
		}
	}
	if !all {
		for _, p := range m.st.Playbooks {
			add(2, hit{o: obj{kPlaybook, p.Name}}, 320, nil, p.Name, deref(p.Launcher), deref(p.Description))
		}
		for _, n := range m.st.accountNames() {
			add(3, hit{o: obj{kAccount, n}}, 340, nil, n)
		}
		for _, e := range m.st.Envs {
			add(4, hit{o: obj{kEnv, e.Name}}, 200, nil, e.Name, e.Description)
		}
		for _, a := range m.newActions() {
			add(5, hit{do: a.label}, 10, nil, a.label)
		}
		var objs []obj
		for _, p := range m.st.Playbooks {
			objs = append(objs, obj{kPlaybook, p.Name})
		}
		for _, a := range m.st.Accounts {
			objs = append(objs, obj{kAccount, a.Name})
		}
		for _, e := range m.st.Envs {
			objs = append(objs, obj{kEnv, e.Name})
		}
		for _, o := range append(objs, obj{kDefaults, "DEFAULTS"}) {
			for _, a := range m.actions(o) {
				if a.changes {
					add(5, hit{o: o, do: a.label}, 0, nil, a.label, o.id)
				}
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].score > out[j].score })
	return out
}

func (f *finder) settle(hs []hit) {
	f.pos = max(0, min(f.pos, len(hs)-1))
	if len(hs) == 0 {
		return
	}
	if !hs[f.pos].same(f.on) {
		for i, h := range hs {
			if h.same(f.on) {
				f.pos = i
			}
		}
	}
	f.on = hs[f.pos]
}

func (m *Model) findKey(k tea.KeyPressMsg) Cmd {
	f, hs := m.find, m.hits()
	f.settle(hs)
	move := func(d int) {
		f.pos = max(0, min(len(hs)-1, f.pos+d))
		if len(hs) > 0 {
			f.on = hs[f.pos]
		}
	}
	first := func() { f.pos, f.on = 0, hit{} }
	switch k.String() {
	case "esc":
		m.find = nil
	case "up", "ctrl+p":
		move(-1)
	case "down", "ctrl+n":
		move(1)
	case "pgup":
		move(-10)
	case "pgdown":
		move(10)
	case "tab":
		f.k = (f.k + 1) % len(findKinds)
		first()
	case "shift+tab":
		f.k = (f.k + len(findKinds) - 1) % len(findKinds)
		first()
	case "enter":
		if len(hs) == 0 {
			return nil
		}
		h := f.on
		m.find = nil
		if h.o.kind != kNone {
			m.reveal(h.o)
		}
		if h.do == "" {
			return nil
		}
		for _, a := range append(m.actions(h.o), m.newActions()...) {
			if a.label == h.do {
				return a.run(m)
			}
		}
	default:
		if f.in.key(k) {
			first()
		}
	}
	return nil
}

func (m *Model) findView(h int) []string {
	f, hs := m.find, m.hits()
	f.settle(hs)
	in := "  " + fg(m.th.accent).Bold(true).Render("› ") + f.in.view(m.w-6, nil)
	if f.in.String() == "" {
		in += m.th.dim("a session, an account, what to do;  @account cwd:folder wt:worktree")
	}
	ks := "  "
	for i, k := range findKinds {
		if i == f.k {
			ks += fg(m.th.accent).Bold(true).Underline(true).Render(k) + "   "
		} else {
			ks += m.th.dim(k) + "   "
		}
	}
	out := []string{fit(in, m.w), "", fit(ks, m.w), m.th.rule(m.w)}
	h = max(1, h-len(out))
	if len(hs) == 0 {
		return append(out, block([]string{"", "  " + m.th.dim("Nothing matches.")}, m.w, h)...)
	}
	return append(out, m.listAndDetail(len(hs), f.pos, h, nil, func(i, w int) string { return m.hitLine(hs[i], i == f.pos, w) }, f.on.o)...)
}

func (m *Model) hitLine(h hit, sel bool, w int) string {
	mute, name := fg(m.th.mute), plain
	if sel {
		name = name.Bold(true)
	}
	rest := w - 12
	line := func(tag, n, note string) string {
		return m.th.row(w, sel, cell{" " + tag, 11, mute, false}, cell{"  " + n, 20, name, false}, cell{" " + note, max(0, rest-20), mute, false})
	}
	if h.do != "" {
		on := ""
		if h.o.kind != kNone && h.o.kind != kDefaults {
			on = "  " + h.o.id
		}
		return m.th.row(w, sel, cell{" do", 11, fg(m.th.accent), false}, cell{t: "  " + h.do, s: name}, cell{t: on, s: mute})
	}
	switch h.o.kind {
	case kSession:
		if s := m.st.session(h.o.id); s != nil {
			return m.th.row(w, sel, append([]cell{{" session", 11, mute, false}}, m.sessionCells(s, sel, w-11)...)...)
		}
	case kPlaybook:
		if p := m.st.playbook(h.o.id); p != nil {
			return line("playbook", p.Name, deref(p.Description))
		}
	case kAccount:
		return line("account", h.o.id, m.usageNote(h.o.id))
	case kEnv:
		if e := m.st.env(h.o.id); e != nil {
			return line("env set", e.Name, e.Description)
		}
	}
	return strings.Repeat(" ", w)
}
