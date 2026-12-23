package tui

import (
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// A flow is the way to a change, in a box over the board: a menu, the lists
// and forms an action needs, then the statement with cpb's plan for it.
// esc goes back one step, and what was typed is still there.
type flow struct{ steps []step }

type step interface {
	key(m *Model, k tea.KeyPressMsg) Cmd
	paste(s string)
	// view is the step in w cells and at most h lines; keys its hints.
	view(m *Model, w, h int) []string
	keys() string
}

func (f *flow) top() step { return f.steps[len(f.steps)-1] }

// push adds a step, starting a flow when there is none.
func (m *Model) push(s step) Cmd {
	if m.flow == nil {
		m.flow = &flow{}
	}
	m.flow.steps = append(m.flow.steps, s)
	return nil
}

func (m *Model) back() {
	m.flow.steps = m.flow.steps[:len(m.flow.steps)-1]
	if len(m.flow.steps) == 0 {
		m.flow = nil
	}
}

// act opens an object's menu.
func (m *Model) act(o obj) Cmd {
	as := m.actions(o)
	if len(as) == 0 {
		return nil
	}
	title := o.id
	if s := m.st.session(o.id); o.kind == kSession && s != nil {
		title = s.title()
	} else if o.kind == kDefaults {
		title = "Defaults"
	}
	return m.push(&menu{title: title, o: o, as: as})
}

// boxSize is the room a step has in the box.
func (m *Model) boxSize() (w, h int) { return max(10, min(76, m.w-2)-6), max(3, m.h-6) }

func (m *Model) flowBox() string {
	w := min(76, m.w-2)
	in, h := m.boxSize()
	s := m.flow.top()
	l := s.view(m, in, h)
	for i := range l {
		l[i] = truncate(l[i], in)
	}
	return m.th.box(append(l, "", m.th.dim(truncate(s.keys(), in))), w)
}

// over lays a box on the screen.
func (m *Model) over(screen, box string) string {
	x := max(0, (m.w-lipgloss.Width(box))/2)
	y := max(0, (m.h-lipgloss.Height(box))/3)
	return lipgloss.NewCompositor(lipgloss.NewLayer(screen), lipgloss.NewLayer(box).X(x).Y(y).Z(1)).Render()
}

// menu is an object's actions.
type menu struct {
	title string
	o     obj
	as    []action
	at    int
}

func (s *menu) paste(string) {}
func (s *menu) keys() string { return "enter choose   esc close" }

func (s *menu) key(m *Model, k tea.KeyPressMsg) Cmd {
	switch t := k.String(); t {
	case "up", "k":
		s.at = max(0, s.at-1)
	case "down", "j":
		s.at = min(len(s.as)-1, s.at+1)
	case "enter":
		return s.as[s.at].run(m)
	default:
		if n, err := strconv.Atoi(t); err == nil && n >= 1 && n <= len(s.as) {
			s.at = n - 1
			return s.as[s.at].run(m)
		}
	}
	return nil
}

func (s *menu) view(m *Model, w, h int) []string {
	out := []string{m.th.strong(truncate(s.title, w)), ""}
	lw := 0
	for _, a := range s.as {
		lw = max(lw, width(a.label)+1)
	}
	n := max(1, h-2)
	for i := window(len(s.as), s.at, n); i < len(s.as) && len(out) < n+2; i++ {
		st, num := plain, "   "
		if s.as[i].danger {
			st = fg(m.th.bad)
		}
		if i < 9 {
			num = strconv.Itoa(i+1) + "  "
		}
		label := s.as[i].label
		if s.as[i].danger {
			label += "…"
		}
		out = append(out, m.th.row(w, i == s.at, cell{t: " " + num, s: fg(m.th.mute)}, cell{label, lw, st, false}, cell{t: "  " + s.as[i].now, s: fg(m.th.mute)}))
	}
	return out
}

// pick is a list to choose one from, narrowed by typing. free takes what was
// typed when nothing on the list matches it.
type pick struct {
	title string
	opts  []option
	free  bool
	in    input
	at    int
	done  func(m *Model, v string) Cmd
}

func newPick(title string, opts []option, free bool, done func(m *Model, v string) Cmd) *pick {
	return &pick{title: title, opts: opts, free: free, done: done}
}

func narrowed(opts []option, by string) []option {
	var out []option
	for _, o := range opts {
		if matches(by, o.value, o.note) {
			out = append(out, o)
		}
	}
	return out
}

func (s *pick) shown() []option {
	out := narrowed(s.opts, s.in.String())
	if v := strings.TrimSpace(s.in.String()); s.free && v != "" {
		for _, o := range s.opts {
			if o.value == v {
				return out
			}
		}
		out = append(out, option{v, "as typed"})
	}
	return out
}

func (s *pick) paste(t string) { s.in.insert(t); s.at = 0 }
func (s *pick) keys() string   { return "type to narrow   enter choose   esc back" }

func (s *pick) key(m *Model, k tea.KeyPressMsg) Cmd {
	l := s.shown()
	switch k.String() {
	case "up":
		s.at = max(0, s.at-1)
	case "down", "tab":
		s.at = max(0, min(len(l)-1, s.at+1))
	case "enter":
		if s.at < len(l) {
			return s.done(m, l[s.at].value)
		}
	default:
		if s.in.key(k) {
			s.at = 0
		}
	}
	return nil
}

func (s *pick) view(m *Model, w, h int) []string {
	out := []string{m.th.strong(truncate(s.title, w)), m.th.dim("› ") + s.in.view(w-2, nil), ""}
	l := s.shown()
	n := max(1, min(h-3, 12))
	for i := window(len(l), s.at, n); i < len(l) && len(out) < n+3; i++ {
		out = append(out, m.th.row(w, i == s.at, cell{t: " " + l[i].value, w: min(28, w/2)}, cell{" " + l[i].note, max(1, w-1-min(28, w/2)), fg(m.th.mute), false}))
	}
	if len(l) == 0 {
		out = append(out, m.th.dim(" Nothing matches."))
	}
	return out
}

// order is a list to choose several from, in an order that counts.
type order struct {
	title, note string
	opts        []option // the chosen first, in order
	n           int      // how many are chosen
	was         []string
	at          int
	build       func(l []string) change
	err         string
}

func newOrder(title, note string, all []option, chosen []string, build func(l []string) change) *order {
	s := &order{title: title, note: note, n: len(chosen), was: chosen, build: build}
	for _, c := range chosen {
		o := option{value: c}
		for _, x := range all {
			if x.value == c {
				o = x
			}
		}
		s.opts = append(s.opts, o)
	}
	for _, x := range all {
		if !has(chosen, x.value) {
			s.opts = append(s.opts, x)
		}
	}
	return s
}

func (s *order) chosen() []string {
	var out []string
	for _, o := range s.opts[:s.n] {
		out = append(out, o.value)
	}
	return out
}

func (s *order) paste(string) {}
func (s *order) keys() string {
	return "space add or remove   [ ] move up, down   enter go on   esc back"
}

// shift moves the option at i to j, the cursor with it.
func (s *order) shift(i, j int) {
	o := s.opts[i]
	rest := append(append([]option{}, s.opts[:i]...), s.opts[i+1:]...)
	s.opts = append(append(append([]option{}, rest[:j]...), o), rest[j:]...)
	s.at = j
}

func (s *order) key(m *Model, k tea.KeyPressMsg) Cmd {
	s.err = ""
	switch k.String() {
	case "up", "k":
		s.at = max(0, s.at-1)
	case "down", "j":
		s.at = max(0, min(len(s.opts)-1, s.at+1))
	case "space", "x":
		if s.at >= len(s.opts) {
			return nil
		}
		if at := s.at; at < s.n {
			s.n--
			s.shift(at, s.n)
		} else {
			s.shift(at, s.n)
			s.n++
		}
	case "[", "shift+up":
		if s.at > 0 && s.at < s.n {
			s.shift(s.at, s.at-1)
		}
	case "]", "shift+down":
		if s.at < s.n-1 {
			s.shift(s.at, s.at+1)
		}
	case "enter":
		if l := s.chosen(); strings.Join(l, "\n") != strings.Join(s.was, "\n") {
			return m.plan(s.build(l))
		}
		s.err = "Nothing is different yet. space adds or removes."
	}
	return nil
}

func (s *order) view(m *Model, w, h int) []string {
	out := []string{m.th.strong(truncate(s.title, w))}
	for _, l := range wrap(s.note, w) {
		out = append(out, m.th.dim(l))
	}
	out = append(out, "")
	top := len(out)
	n := max(1, min(h-top-1, 12))
	for i := window(len(s.opts), s.at, n); i < len(s.opts) && len(out) < n+top; i++ {
		box, st := "   ", fg(m.th.mute)
		if i < s.n {
			box, st = pad(strconv.Itoa(i+1), 3), plain
		}
		out = append(out, m.th.row(w, i == s.at, cell{t: " " + box, s: fg(m.th.accent)}, cell{s.opts[i].value, min(24, w/2), st, false},
			cell{" " + s.opts[i].note, max(1, w-5-min(24, w/2)), fg(m.th.mute), false}))
	}
	if len(s.opts) == 0 {
		out = append(out, m.th.dim(" There are none to choose from yet."))
	}
	if s.err != "" {
		out = append(out, fg(m.th.warn).Render(s.err))
	}
	return out
}

// field is one line of a form: typed, or chosen from a few words.
type field struct {
	label   string
	in      input
	hint    string // shown while it is empty
	choices []string
	secret  bool // masked when the value, or the form's name field, says so
}

func choice(label, now string, of ...string) field {
	return field{label: label, in: newInput(now), choices: of}
}

type form struct {
	title, note string
	fields      []field
	at          int
	build       func(v []string) (change, string)
	err         string
}

func newForm(title, note string, fields []field, build func(v []string) (change, string)) *form {
	return &form{title: title, note: note, fields: fields, build: build}
}

func (s *form) paste(t string) {
	if s.fields[s.at].choices == nil {
		s.fields[s.at].in.insert(t)
	}
}

func (s *form) keys() string {
	if s.fields[s.at].choices != nil {
		return "←→ change   ↑↓ field   enter go on   esc back"
	}
	return "↑↓ field   enter go on   esc back"
}

func (s *form) values() []string {
	out := make([]string, len(s.fields))
	for i, f := range s.fields {
		out[i] = strings.TrimSpace(f.in.String())
	}
	return out
}

func (s *form) key(m *Model, k tea.KeyPressMsg) Cmd {
	s.err = ""
	f := &s.fields[s.at]
	turn := func(d int) {
		i := 0
		for j, c := range f.choices {
			if c == f.in.String() {
				i = j
			}
		}
		f.in = newInput(f.choices[(i+d+len(f.choices))%len(f.choices)])
	}
	switch t := k.String(); {
	case t == "up", t == "shift+tab":
		s.at = max(0, s.at-1)
	case t == "down", t == "tab":
		s.at = min(len(s.fields)-1, s.at+1)
	case t == "enter":
		c, err := s.build(s.values())
		if err != "" {
			s.err = err
			return nil
		}
		return m.plan(c)
	case f.choices != nil:
		switch t {
		case "right", "space", "l":
			turn(1)
		case "left", "h":
			turn(-1)
		}
	default:
		f.in.key(k)
	}
	return nil
}

func (s *form) view(m *Model, w, h int) []string {
	out := []string{m.th.strong(truncate(s.title, w))}
	if s.note != "" {
		for _, l := range wrap(s.note, w) {
			out = append(out, m.th.dim(l))
		}
	}
	out = append(out, "")
	secretName := false // a name typed here, or the variable the form is of
	lw := 0
	for i, f := range s.fields {
		lw = max(lw, width(f.label))
		secretName = secretName || i == 0 && f.label == "Name" && credentialKey(f.in.String())
	}
	secretName = secretName || credentialKey(s.title)
	reference := false
	for _, f := range s.fields {
		reference = reference || f.choices != nil && f.in.String() == "secret reference" || f.label == "Reference"
	}
	for i, f := range s.fields {
		on, vw := i == s.at, w-lw-5
		var v string
		switch {
		case f.choices != nil:
			var parts []string
			for _, c := range f.choices {
				if c == f.in.String() {
					parts = append(parts, fg(m.th.accent).Bold(true).Render("["+c+"]"))
				} else {
					parts = append(parts, m.th.dim(" "+c+" "))
				}
			}
			v = strings.Join(parts, "")
		default:
			mask := func(t string) string {
				// A reference is no secret, unless the secret itself was typed.
				if f.secret && (credentialValue(t) && !(reference && strings.Contains(t, ":")) || secretName && !reference) {
					return bullets(t)
				}
				return maskURL(t)
			}
			switch {
			case on:
				v = f.in.view(vw, mask)
			default:
				v = truncate(mask(f.in.String()), vw)
			}
			if f.in.String() == "" && f.hint != "" {
				v += m.th.dim(truncate(f.hint, vw-1))
			}
		}
		bar := "  "
		label := m.th.dim(pad(f.label, lw))
		if on {
			bar, label = fg(m.th.accent).Render("▌ "), plain.Bold(true).Render(pad(f.label, lw))
		}
		out = append(out, bar+label+"  "+v)
	}
	if s.err != "" {
		out = append(out, "")
		for _, l := range wrap(s.err, w) {
			out = append(out, fg(m.th.warn).Render(l))
		}
	}
	return out
}

// typeStep takes any write statement.
type typeStep struct {
	in  input
	err string
}

func (s *typeStep) paste(t string) { s.in.insert(t) }
func (s *typeStep) keys() string   { return "enter plan it   esc back" }

func (s *typeStep) key(m *Model, k tea.KeyPressMsg) Cmd {
	s.err = ""
	if k.String() != "enter" {
		s.in.key(k)
		return nil
	}
	t := strings.TrimSpace(s.in.String())
	t = strings.TrimSuffix(strings.TrimSpace(strings.TrimPrefix(t, "cpb ")), ";")
	if t == "" {
		s.err = "Type a statement, such as CREATE ENV proxy."
		return nil
	}
	return m.plan(change{stmt: t})
}

func (s *typeStep) view(m *Model, w, h int) []string {
	out := []string{m.th.strong("A statement"), m.th.dim("CREATE, ALTER or DROP, as on the command line. Nothing runs before you see its plan."), "",
		fg(m.th.accent).Render("› ") + s.in.view(w-2, maskStatement)}
	if s.err != "" {
		out = append(out, "", fg(m.th.warn).Render(s.err))
	}
	return out
}
