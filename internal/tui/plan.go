package tui

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// planJSON is what APPLY --dry-run --json prints (SPEC.md), as far as the
// TUI shows it.
type planJSON struct {
	Schema int `json:"schema"`
	// Files are those it read: stdin, and any INCLUDE.
	Files []string `json:"files"`
	OK    bool     `json:"ok"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
	Warnings   []planWarning `json:"warnings"`
	Statements []struct {
		Verb   string `json:"verb"`
		Object string `json:"object"`
		Target *struct {
			Kind string `json:"kind"`
			Name string `json:"name"`
		} `json:"target"`
		Statement string        `json:"statement"`
		Verdict   string        `json:"verdict"`
		Reason    *string       `json:"reason"`
		Actions   []planAction  `json:"actions"`
		Warnings  []planWarning `json:"warnings"`
	} `json:"statements"`
	Summary struct {
		Created   int `json:"created"`
		Changed   int `json:"changed"`
		Unchanged int `json:"unchanged"`
		Dropped   int `json:"dropped"`
	} `json:"summary"`
}

type planWarning struct {
	Message string `json:"message"`
}

type planAction struct {
	Type    string   `json:"type"`
	Argv    []string `json:"argv"`
	Network bool     `json:"network"`
	Source  string   `json:"source"`
	What    string   `json:"what"`
	Op      string   `json:"op"`
	Name    string   `json:"name"`
	Path    string   `json:"path"`
	Bytes   int64    `json:"bytes"`
}

// planStep is the last step: the statement, what cpb says it would do, and
// enter to do it. Nothing is applied that was not planned here first.
type planStep struct {
	c     change
	id    int // tells its answers from those of a plan left behind
	res   *planJSON
	notes []string
	err   string
	// drops are the playbooks it would delete: typed out before enter works.
	drops    []string
	in       input
	applying bool
	scroll   int // the first line in view of a plan longer than the box
}

type (
	planMsg struct {
		id    int
		res   *planJSON
		notes []string
		err   string
	}
	applyMsg struct {
		id    int
		notes []string
		err   string
	}
)

// plan opens the plan step for a change and asks cpb for its plan.
func (m *Model) plan(c change) Cmd {
	m.planID++
	s := &planStep{c: c, id: m.planID}
	m.push(s)
	r, id, text := m.o.Runner, s.id, c.stmt+";\n"
	return func() Msg {
		out, notes, err := r.Apply(text, "--dry-run", "--json")
		var p planJSON
		if jerr := json.Unmarshal(out, &p); jerr != nil {
			return planMsg{id: id, err: planError(notes, err, jerr)}
		}
		if p.Schema != 1 {
			return planMsg{id: id, err: "this cpb plans in a format the TUI does not know"}
		}
		if len(p.Files) > 1 {
			// The file could change after this plan, and the apply would do
			// what was never shown.
			return planMsg{id: id, err: "INCLUDE reads another file, which may change between this plan and the change itself. Run it with cpb APPLY in a terminal."}
		}
		return planMsg{id: id, res: &p, notes: noteLines(notes)}
	}
}

func planError(notes string, errs ...error) string {
	if s := clean(notes); s != "" {
		return s
	}
	return errors.Join(errs...).Error()
}

var (
	stdinAt  = lazy(`(/dev/)?stdin(:\d+|: line \d+, col \d+)?( \([^)]*\))?:? ?`)
	noteLine = lazy(`(?m)^(?:Note|Warning): (.+)$`)
)

// clean is a message of APPLY without what only a file needs: where in it,
// and that nothing was written.
func clean(s string) string {
	s = strings.TrimPrefix(strings.TrimSpace(s), "Error: ")
	for _, tail := range []string{"nothing was written", "the dry run stops here; nothing was written"} {
		s = strings.TrimSuffix(strings.TrimSpace(s), tail)
	}
	if i := strings.Index(s, "\napplied before it:"); i >= 0 {
		s = s[:i]
	}
	return strings.Trim(stdinAt().ReplaceAllString(s, ""), "; \n")
}

func noteLines(s string) []string {
	var out []string
	for _, m := range noteLine().FindAllStringSubmatch(s, -1) {
		out = append(out, clean(m[1]))
	}
	return out
}

func (m *Model) planned(msg planMsg) {
	s, ok := m.planStep(msg.id)
	if !ok {
		return
	}
	s.res, s.notes, s.err, s.scroll = msg.res, msg.notes, msg.err, 0
	if s.res == nil {
		return
	}
	if !s.res.OK {
		s.err = "cpb refuses it."
		if s.res.Error != nil {
			s.err = clean(s.res.Error.Message)
		}
	}
	warnings := s.res.Warnings
	for _, x := range s.res.Statements {
		warnings = append(warnings, x.Warnings...)
		if x.Reason != nil {
			s.err = clean(*x.Reason)
		}
		if x.Verdict == "dropped" && x.Object == "PLAYBOOK" && x.Target != nil {
			s.drops = append(s.drops, x.Target.Name)
		}
	}
	for _, w := range warnings { // cpb may say one on stderr too
		if t := clean(w.Message); !has(s.notes, t) {
			s.notes = append(s.notes, t)
		}
	}
}

func (m *Model) planStep(id int) (*planStep, bool) {
	if m.flow == nil {
		return nil, false
	}
	s, ok := m.flow.top().(*planStep)
	return s, ok && s.id == id
}

// ready is whether enter applies it.
func (s *planStep) ready() bool {
	return s.res != nil && s.res.OK && s.err == "" && !s.applying && !s.nothing() && (len(s.drops) == 0 || s.in.String() == s.phrase())
}

func (s *planStep) nothing() bool {
	x := s.res.Summary
	return x.Created+x.Changed+x.Dropped == 0
}

// phrase is what must be typed before a playbook is deleted: its name, or
// for several, how many.
func (s *planStep) phrase() string {
	if len(s.drops) == 1 {
		return s.drops[0]
	}
	return "drop " + plural(len(s.drops), "playbook")
}

func (s *planStep) paste(string) {} // the phrase is typed, not pasted

func (s *planStep) keys() string {
	switch {
	case s.applying:
		return "applying…"
	case s.err != "":
		return "esc back"
	case s.res == nil:
		return "asking cpb…   esc back"
	case s.nothing():
		return "enter close   esc back"
	case len(s.drops) > 0:
		return "enter delete, once typed   esc back"
	}
	return "enter apply   y copy the statement   esc back"
}

func (s *planStep) key(m *Model, k tea.KeyPressMsg) Cmd {
	if s.applying {
		return nil // it runs to its end
	}
	w, h := m.boxSize()
	lines := len(s.body(m, w))
	switch t := k.String(); {
	case t == "up":
		s.scroll = max(0, s.scroll-1)
	case t == "down":
		s.scroll = min(planEnd(lines, h), s.scroll+1)
	case t == "pgup":
		s.scroll = max(0, s.scroll-(h-1))
	case t == "pgdown", t == "enter" && s.scroll < planEnd(lines, h):
		// Nothing is applied before its whole plan was in view.
		s.scroll = min(planEnd(lines, h), s.scroll+h-1)
	case t == "enter" && s.res != nil && s.err == "" && s.nothing():
		m.flow = nil
	case t == "enter" && s.ready():
		return m.apply(s)
	case len(s.drops) > 0 && t != "enter":
		s.in.key(k)
	case t == "y":
		// A masked statement is not copied whole: what is on the clipboard
		// may be pasted anywhere.
		return m.copy("cpb "+shellQuote(maskStatement(s.c.stmt)), "statement")
	}
	return nil
}

// shellQuote is a statement as one argument of a shell.
func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

func (m *Model) apply(s *planStep) Cmd {
	s.applying = true
	var args []string
	if len(s.drops) > 0 {
		args = []string{"--yes"}
	}
	r, id, text, busy := m.o.Runner, s.id, s.c.stmt+";\n", m.busy
	return func() Msg {
		busy.Add(1)
		defer busy.Done()
		_, notes, err := r.Apply(text, args...)
		if err != nil {
			return applyMsg{id: id, err: planError(notes, err)}
		}
		return applyMsg{id: id, notes: noteLines(notes)}
	}
}

func (m *Model) applied(msg applyMsg) Cmd {
	s, ok := m.planStep(msg.id)
	if !ok {
		return m.loadAll()
	}
	shown := maskStatement(s.c.stmt)
	s.applying = false
	if msg.err != "" {
		s.err = msg.err
		m.logAdd("failed", shown)
		return m.loadAll() // what it did before it failed shows
	}
	m.flow = nil
	m.logAdd("applied", shown)
	m.say("Done: " + shown)
	if len(msg.notes) > 0 {
		m.say("Done. " + strings.Join(msg.notes, " "))
	}
	m.goAfter = s.c.then
	return m.loadAll()
}

var verdictWords = map[string]string{"created": "Creates", "changed": "Changes", "dropped": "Deletes"}

// planEnd is how far a plan of n lines scrolls in h: its last line in view,
// over the one that says there is more.
func planEnd(n, h int) int {
	if n <= h {
		return 0
	}
	return n - (h - 1)
}

func (s *planStep) view(m *Model, w, h int) []string {
	l := s.body(m, w)
	end := planEnd(len(l), h)
	if end == 0 {
		return l
	}
	from := min(s.scroll, end)
	more := "↑ " + plural(from, "line") + " above"
	if from < end {
		more = "↓ " + plural(end-from, "more line") + ", enter shows them"
	}
	return append(l[from:from+h-1:from+h-1], fg(m.th.warn).Render(more))
}

// body is the whole plan, in w cells.
func (s *planStep) body(m *Model, w int) []string {
	th := m.th
	var out []string
	for _, l := range wrap(maskStatement(s.c.stmt), w) {
		out = append(out, fg(th.accent).Render(l))
	}
	out = append(out, "")
	say := func(t string, st func(string) string) {
		for _, l := range wrap(t, w) {
			if st != nil {
				l = st(l)
			}
			out = append(out, l)
		}
	}
	bad := func(l string) string { return fg(th.bad).Render(l) }
	warn := func(l string) string { return fg(th.warn).Render(l) }
	lw := 0
	for _, f := range s.c.facts {
		lw = max(lw, width(f[0]))
	}
	for _, f := range s.c.facts {
		for i, l := range wrap(f[1], max(10, w-lw-2)) {
			k := f[0]
			if i > 0 {
				k = ""
			}
			out = append(out, th.dim(pad(k, lw))+"  "+l)
		}
	}
	if len(s.c.facts) > 0 {
		out = append(out, "")
	}
	switch {
	case s.err != "":
		say(s.err, bad)
		return out
	case s.res == nil:
		return append(out, th.dim("Asking cpb what it would do…"))
	case s.nothing():
		say("Nothing to change: it is so already.", nil)
		return out
	}
	for _, x := range s.res.Statements {
		v := verdictWords[x.Verdict]
		if v == "" {
			continue
		}
		what := strings.TrimPrefix(x.Statement, x.Verb+" ")
		if x.Target != nil && x.Target.Name != "" {
			what = map[string]string{"playbook": "playbook ", "env": "env set "}[x.Target.Kind] + x.Target.Name
		} else if x.Object == "DEFAULTS" {
			what = "the defaults"
		} else if x.Object == "ACCOUNT" {
			what = "account " + strings.TrimPrefix(what, "ACCOUNT ")
		}
		say(v+" "+what+".", nil)
		for _, a := range x.Actions {
			switch a.Type {
			case "delete":
				t := "Deletes " + m.short(a.Path) + ", " + bytesWord(a.Bytes)
				if a.What == "playbook" {
					t += ", its history with it"
				}
				say(t+". This cannot be undone.", bad)
			case "skill":
				verb := "Links"
				if a.Op == "copy" {
					verb = "Copies"
				}
				say(verb+" the skill "+a.Name+" from "+m.short(maskURL(a.Source))+".", nil)
			case "fetch":
				say("Installs from "+maskURL(a.Source)+".", nil)
			case "command":
				t := "Runs " + strings.Join(a.Argv, " ") + "."
				if a.Network {
					t = strings.TrimSuffix(t, ".") + ", from the network."
				}
				say(maskText(t), nil)
			}
		}
	}
	for _, n := range s.notes {
		say(maskText(n), warn)
	}
	for _, p := range s.drops {
		if n := len(m.st.sessionsOf(p)); n > 0 {
			say(plural(n, "live session")+" of "+p+" would lose its files.", bad)
		}
	}
	if n := len(m.st.sessionsOf(s.c.launch)); s.c.launch != "" && n > 0 {
		say("Live sessions keep what they started with until relaunched ("+strconv.Itoa(n)+" now).", nil)
	}
	if len(s.drops) > 0 {
		out = append(out, "", "Type "+th.strong(s.phrase())+" to delete: "+s.in.view(max(10, w-30), nil))
	}
	return out
}
