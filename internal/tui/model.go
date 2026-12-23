package tui

import (
	"errors"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// The TUI is a bubbletea program (charm.land/bubbletea/v2): Update gets a
// Msg, changes the model and returns a Cmd; a Cmd runs off the loop and its
// Msg comes back. render is a pure function of the model, which is what the
// golden tests compare.
type (
	Msg = tea.Msg
	Cmd = tea.Cmd
)

func batch(cmds ...Cmd) Cmd { return tea.Batch(cmds...) }

func quit() Msg { return tea.Quit() }

// Options are the TUI's connections to the world, all replaceable in tests.
type Options struct {
	Runner Runner
	// Clipboard receives copied text; nil sets the terminal's clipboard
	// with OSC 52 (tea.SetClipboard).
	Clipboard func(string) error
	Now       func() time.Time
	Home      string // for ~ in paths
	Cwd       string // where export writes
	Poll      time.Duration
}

// Model is the TUI's state.
type Model struct {
	o    Options
	w, h int
	th   theme
	now  time.Time

	st      State
	loaded  bool
	reading bool   // a read is under way: the poll waits for it
	err     string // the last read's failure
	partial bool   // err is a read that left a playbook out, not a failure

	view     view
	places   [nViews]place
	group    int // index in groupings
	folds    map[string]bool
	filter   string
	filterIn input
	typing   bool

	find *finder   // the finder, over everything
	flow *flow     // a change being made, in a box
	page *page     // one object, on the whole screen
	text *textPane // SHOW CREATE
	ask  *confirm  // replace a file?
	help bool

	explained struct {
		name string
		data *Explain
		err  string
	}

	msg     string // what just happened, in the footer
	msgAt   time.Time
	log     []entry
	planID  int
	goAfter obj // where to go once the state is read again
	leaving bool
	busy    *sync.WaitGroup // applies under way
}

// entry is one line of the log.
type entry struct {
	at         time.Time
	what, text string
}

type page struct {
	o      obj
	scroll int
}

type textPane struct {
	title, stmt, body string
	vp                viewport.Model
}

type confirm struct {
	path string
	data []byte
}

// Messages.
type (
	stateMsg struct {
		st  State
		err error
	}
	liveMsg struct {
		s   []Session
		u   []Usage
		err error
	}
	explainMsg struct {
		name string
		e    Explain
		err  error
	}
	textMsg struct {
		title, stmt, body string
		err               error
	}
	exportMsg struct {
		name, body string
		err        error
	}
	tickMsg time.Time
)

// New returns the model; Run starts it.
func New(o Options) *Model {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Poll == 0 {
		o.Poll = 5 * time.Second
	}
	return &Model{o: o, w: 80, h: 24, th: newTheme(true, false), now: o.Now(), folds: map[string]bool{stateNames[stQuiet]: true}, busy: &sync.WaitGroup{}}
}

// Init asks the terminal for its background, to pick colours that read on
// it; one that does not answer gets a selection in reverse video.
func (m *Model) Init() Cmd { return batch(tea.RequestBackgroundColor, m.loadAll(), m.tick()) }

func (m *Model) tick() Cmd {
	return tea.Tick(m.o.Poll, func(t time.Time) Msg { return tickMsg(t) })
}

func (m *Model) loadAll() Cmd {
	m.reading = true
	r := m.o.Runner
	return func() Msg {
		st, err := loadState(r)
		return stateMsg{st, err}
	}
}

func (m *Model) loadLive() Cmd {
	m.reading = true
	r := m.o.Runner
	return func() Msg {
		s, u, err := loadLive(r)
		return liveMsg{s, u, err}
	}
}

func (m *Model) loadExplain(name string) Cmd {
	m.explained.name, m.explained.data, m.explained.err = name, nil, ""
	r := m.o.Runner
	return func() Msg {
		e, err := loadExplain(r, name)
		return explainMsg{name, e, err}
	}
}

// polling: sessions and usage are read again only while a screen shows them.
func (m *Model) polling() bool {
	if !m.loaded || m.reading || m.text != nil || m.help {
		return false
	}
	return m.find != nil || m.page != nil || m.view == vSessions || m.view == vPlaybooks || m.view == vAccounts
}

func (m *Model) say(s string) { m.msg, m.msgAt = s, m.o.Now() }

func (m *Model) logAdd(what, text string) { m.log = append(m.log, entry{m.o.Now(), what, text}) }

// Update is tea.Model's; update is what the tests drive.
func (m *Model) Update(msg Msg) (tea.Model, Cmd) { return m, m.update(msg) }

func (m *Model) update(msg Msg) Cmd {
	m.now = m.o.Now()
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		// A pty with no size reports 0x0: keep 80x24 rather than draw
		// nothing.
		if msg.Width > 0 && msg.Height > 0 {
			m.w, m.h = msg.Width, msg.Height
		}
		if m.text != nil {
			m.text.vp.SetWidth(m.w)
			m.text.vp.SetHeight(m.textHeight())
		}
	case tea.BackgroundColorMsg:
		m.th = newTheme(msg.IsDark(), true)
	case stateMsg:
		m.gotState(msg)
	case liveMsg:
		m.gotLive(msg)
	case explainMsg:
		if m.explained.name == msg.name {
			if msg.err != nil {
				m.explained.err = msg.err.Error()
			} else {
				m.explained.data = &msg.e
			}
		}
	case planMsg:
		m.planned(msg)
	case applyMsg:
		cmd := m.applied(msg)
		if m.leaving {
			return quit
		}
		if m.page != nil && m.page.o.kind == kPlaybook {
			cmd = batch(cmd, m.loadExplain(m.page.o.id))
		}
		return cmd
	case textMsg:
		if msg.err != nil {
			m.say(msg.err.Error())
			return nil
		}
		vp := viewport.New(viewport.WithWidth(m.w), viewport.WithHeight(m.textHeight()))
		vp.SetContent(printable(strings.TrimRight(msg.body, "\n")))
		m.text = &textPane{title: msg.title, stmt: msg.stmt, body: msg.body, vp: vp}
	case exportMsg:
		m.export(msg)
	case tickMsg:
		if m.msg != "" && m.now.Sub(m.msgAt) > 6*time.Second {
			m.msg = ""
		}
		if m.polling() {
			return batch(m.tick(), m.loadLive())
		}
		return m.tick()
	case tea.PasteMsg:
		m.paste(msg.Content)
	case tea.KeyPressMsg:
		return m.key(msg)
	}
	return nil
}

func (m *Model) gotState(msg stateMsg) {
	m.reading = false
	// A read that left a playbook out still shows the rest, and says so.
	var partial *PartialRead
	if msg.err != nil && !errors.As(msg.err, &partial) {
		m.err, m.partial = msg.err.Error(), false
		return
	}
	m.st, m.loaded, m.err, m.partial = msg.st, true, "", false
	if partial != nil {
		m.err, m.partial = partial.Error(), true
	}
	if o := m.goAfter; o.kind != kNone {
		m.goAfter = obj{}
		m.reveal(o)
	}
}

func (m *Model) gotLive(msg liveMsg) {
	m.reading = false
	// The poll says so too when a playbook is left out, and a clean poll
	// takes that warning back; any other error stays as it was.
	var partial *PartialRead
	if msg.err != nil && !errors.As(msg.err, &partial) {
		return
	}
	m.st.Sessions, m.st.Usage = msg.s, msg.u
	switch {
	case partial != nil:
		m.err, m.partial = partial.Error(), true
	case m.partial:
		m.err, m.partial = "", false
	}
}

func (m *Model) paste(s string) {
	switch {
	case m.ask != nil || m.help || m.text != nil:
	case m.flow != nil:
		m.flow.top().paste(s)
	case m.find != nil:
		m.find.in.insert(s)
		m.find.pos, m.find.on = 0, hit{}
	case m.typing:
		m.filterIn.insert(s)
		m.setFilter()
	}
}

// setFilter takes what is typed: the list starts at its first match, and
// with nothing typed the cursor stays on what it is on.
func (m *Model) setFilter() {
	was := m.filter
	if m.filter = strings.TrimSpace(m.filterIn.String()); m.filter != "" && m.filter != was {
		m.places[m.view] = place{}
	}
}

func (m *Model) applying() bool {
	if m.flow == nil {
		return false
	}
	s, ok := m.flow.top().(*planStep)
	return ok && s.applying
}

func (m *Model) key(k tea.KeyPressMsg) Cmd {
	s := k.String()
	if s == "ctrl+c" {
		if m.applying() {
			m.leaving = true // once the statement is through
			return nil
		}
		return quit
	}
	switch {
	case m.ask != nil:
		m.answer(s == "y")
	case m.help:
		m.help = false
	case m.text != nil:
		return m.textKey(k)
	case m.flow != nil:
		if s == "esc" {
			if !m.applying() {
				m.back()
			}
			return nil
		}
		return m.flow.top().key(m, k)
	case m.find != nil:
		return m.findKey(k)
	case m.typing:
		switch s {
		case "enter":
			m.typing = false
		case "esc":
			m.typing, m.filterIn = false, input{}
			m.setFilter()
		case "up", "down":
			return m.boardKey(s)
		default:
			if m.filterIn.key(k) {
				m.setFilter()
			}
		}
	case m.page != nil:
		return m.pageKey(s)
	default:
		return m.boardKey(s)
	}
	return nil
}

// common are the keys the board and a page share, for the object they are on.
func (m *Model) common(s string, o obj) (Cmd, bool) {
	switch s {
	case "q":
		return quit, true
	case "?":
		m.help = true
	case "enter":
		return m.act(o), true
	case "f", "ctrl+k":
		m.find = &finder{}
	case ":":
		m.push(&typeStep{in: newInput(statementStart(o))})
	case "c":
		return m.showCreate(o), true
	case "e":
		return m.exportCmd(o), true
	case "y":
		return m.copyObject(o), true
	case "r":
		m.say("Reading again…")
		return m.loadAll(), true
	default:
		return nil, false
	}
	return nil, true
}

func (m *Model) boardKey(s string) Cmd {
	its := m.items()
	p := &m.places[m.view]
	p.settle(its)
	show := func(v view) {
		m.view, m.filter, m.filterIn = v, "", input{}
	}
	switch s {
	case "1", "2", "3", "4", "5", "6":
		show(view(s[0] - '1'))
	case "tab", "right", "l":
		show((m.view + 1) % nViews)
	case "shift+tab", "left", "h":
		show((m.view + nViews - 1) % nViews)
	case "up", "k":
		p.move(its, -1)
	case "down", "j":
		p.move(its, 1)
	case "pgup", "ctrl+u":
		p.move(its, -10)
	case "pgdown", "ctrl+d":
		p.move(its, 10)
	case "home":
		p.move(its, -len(its))
	case "end", "G":
		p.move(its, len(its))
	case "/":
		m.typing, m.filterIn = true, input{}
		m.setFilter()
	case "esc":
		m.filterIn = input{}
		m.setFilter()
	case "g":
		if m.view == vSessions {
			m.group = (m.group + 1) % len(groupings)
		}
	case "space":
		m.toggleFold(its, p)
	case "o":
		if o := p.on; o.kind != kNone && o.kind != kGroup && o.kind != kDefaults && o.kind != kLog {
			m.page = &page{o: o}
			if o.kind == kPlaybook {
				return m.loadExplain(o.id)
			}
		}
	case "n":
		news := m.newActions()
		if i, ok := map[view]int{vPlaybooks: 0, vAccounts: 1, vEnvs: 2}[m.view]; ok {
			return news[i].run(m)
		}
		return m.push(&menu{title: "New", as: news})
	default:
		if s == "enter" && p.on.kind == kGroup {
			m.toggleFold(its, p)
			return nil
		}
		cmd, _ := m.common(s, p.on)
		return cmd
	}
	return nil
}

// toggleFold folds the group the cursor is in, or opens a folded one.
func (m *Model) toggleFold(its []item, p *place) {
	if p.at >= len(its) || its[p.at].group == "" {
		return
	}
	g := its[p.at].group
	m.folds[g] = !m.folds[g]
	now := m.items()
	for i, it := range now {
		if it.head && it.group == g {
			// On the heading when it folded, on its first session when not.
			p.at, p.on = i, obj{}
			if !it.folded {
				p.at = min(i+1, len(now)-1)
			}
		}
	}
	p.settle(now)
}

func (m *Model) pageKey(s string) Cmd {
	switch s {
	case "esc", "o", "left", "h", "backspace":
		m.page = nil
	case "up", "k":
		m.page.scroll--
	case "down", "j":
		m.page.scroll++
	case "pgup", "ctrl+u":
		m.page.scroll -= m.h / 2
	case "pgdown", "ctrl+d", "space":
		m.page.scroll += m.h / 2
	case "home":
		m.page.scroll = 0
	case "end", "G":
		m.page.scroll = 1 << 20
	default:
		cmd, _ := m.common(s, m.page.o)
		if s == "r" && m.page.o.kind == kPlaybook {
			cmd = batch(cmd, m.loadExplain(m.page.o.id))
		}
		return cmd
	}
	if m.page != nil {
		n := len(m.detail(m.page.o, m.w-4, true)) - max(1, m.h-4)
		m.page.scroll = max(0, min(m.page.scroll, n))
	}
	return nil
}

func (m *Model) textKey(k tea.KeyPressMsg) Cmd {
	switch k.String() {
	case "esc", "q", "c":
		m.text = nil
		return nil
	case "y":
		return m.copy(m.text.body, m.text.stmt)
	}
	var cmd Cmd
	m.text.vp, cmd = m.text.vp.Update(k)
	return cmd
}

// statementStart is what a statement about an object begins with.
func statementStart(o obj) string {
	switch o.kind {
	case kPlaybook:
		return "ALTER PLAYBOOK " + name(o.id) + " "
	case kAccount:
		return "ALTER ACCOUNT " + name(o.id) + " "
	case kEnv:
		return "ALTER ENV " + name(o.id) + " "
	case kDefaults:
		return "ALTER DEFAULTS "
	}
	return ""
}

// createObject is an object as SHOW CREATE names it; "" when it has none.
func (m *Model) createObject(o obj) string {
	switch {
	case o.kind == kPlaybook:
		return "PLAYBOOK"
	case o.kind == kEnv:
		return "ENV"
	case o.kind == kAccount && m.st.account(o.id) != nil:
		return "ACCOUNT"
	}
	return ""
}

func (m *Model) showCreate(o obj) Cmd {
	object := m.createObject(o)
	if object == "" {
		return nil
	}
	r := m.o.Runner
	return func() Msg {
		body, err := showCreate(r, object, o.id)
		if object == "ACCOUNT" {
			body = withoutIdentity(body)
		}
		return textMsg{title: "SHOW CREATE " + object + " " + o.id, stmt: "SHOW CREATE " + object + " " + o.id + " --skip-secrets", body: body, err: err}
	}
}

func (m *Model) exportCmd(o obj) Cmd {
	object := m.createObject(o)
	if object == "" {
		return nil
	}
	r := m.o.Runner
	return func() Msg {
		body, err := showCreate(r, object, o.id)
		return exportMsg{name: o.id, body: body, err: err}
	}
}

// export writes <name>.cpb in the working folder, never over an existing
// file without a typed y.
func (m *Model) export(e exportMsg) {
	if e.err != nil {
		m.say(e.err.Error())
		return
	}
	path := filepath.Join(m.o.Cwd, e.name+".cpb")
	err := createFile(path, []byte(e.body))
	switch {
	case errors.Is(err, fs.ErrExist):
		m.ask = &confirm{path: path, data: []byte(e.body)}
	case err != nil:
		m.say("Export failed: " + err.Error())
	default:
		m.say("Exported " + m.short(path))
		m.logAdd("exported", m.short(path))
	}
}

// answer is the reply to "replace the file?": only y replaces it.
func (m *Model) answer(yes bool) {
	c := m.ask
	m.ask = nil
	if !yes {
		m.say("Not exported: " + m.short(c.path) + " left as it was")
		return
	}
	if err := replaceFile(c.path, c.data); err != nil {
		m.say("Export failed: " + err.Error())
		return
	}
	m.say("Exported " + m.short(c.path) + " (replaced)")
	m.logAdd("exported", m.short(c.path)+" (replaced)")
}

func (m *Model) copyObject(o obj) Cmd {
	switch o.kind {
	case kSession:
		// The command that resumes the session once it ends, as SHOW
		// SESSIONS prints it: a live one is refused.
		if s := m.st.session(o.id); s != nil {
			return m.copy(s.Resume, "")
		}
	case kPlaybook:
		return m.copy("cpb SHOW PLAYBOOK "+name(o.id), "")
	case kEnv:
		return m.copy("cpb SHOW ENV "+name(o.id), "")
	case kDefaults:
		return m.copy("cpb SHOW DEFAULTS", "")
	case kAccount:
		if m.st.account(o.id) != nil {
			return m.copy("cpb SHOW ACCOUNT "+name(o.id), "")
		}
		return m.copy("cpb SHOW USAGE", "")
	case kLog:
		if i, err := strconv.Atoi(o.id); err == nil && i < len(m.log) {
			return m.copy(m.log[i].text, "")
		}
	}
	return nil
}

// copy puts text on the clipboard; what names it when it is long.
func (m *Model) copy(text, what string) Cmd {
	var cmd Cmd
	if clip := m.o.Clipboard; clip != nil {
		if err := clip(text); err != nil {
			m.say("Copy failed: " + err.Error())
			return nil
		}
	} else {
		cmd = tea.SetClipboard(text)
	}
	if what == "" {
		what = text
	}
	m.say("Copied: " + what)
	m.logAdd("copied", what)
	return cmd
}

// short writes a path under home with ~.
func (m *Model) short(p string) string {
	if m.o.Home != "" && (p == m.o.Home || strings.HasPrefix(p, m.o.Home+"/")) {
		return "~" + strings.TrimPrefix(p, m.o.Home)
	}
	return p
}

// textHeight is SHOW CREATE's: title and rule above, footer under.
func (m *Model) textHeight() int { return max(1, m.h-3) }

// View is the program's view: render on the alternate screen.
func (m *Model) View() tea.View {
	v := tea.NewView(m.render())
	v.AltScreen = true
	v.WindowTitle = "cpb"
	return v
}

// render is the screen as text, a pure function of the model.
func (m *Model) render() string {
	foot := []string{m.footer()}
	if m.err != "" && m.loaded {
		foot = append([]string{fit(" "+fg(m.th.warn).Render(truncate(m.err, m.w-2)), m.w)}, foot...)
	}
	h := max(1, m.h-len(foot))
	var body []string
	switch {
	case !m.loaded && m.err != "":
		body = []string{"", "  cpb could not be read:"}
		for _, l := range wrap(m.err, m.w-4) {
			body = append(body, "  "+l)
		}
	case !m.loaded:
		body = []string{"", "  Reading cpb…"}
	case m.text != nil:
		body = append([]string{" " + m.th.strong(m.text.title), m.th.rule(m.w)}, strings.Split(m.text.vp.View(), "\n")...)
	case m.find != nil:
		body = m.findView(h)
	case m.page != nil:
		body = m.pageView(h)
	default:
		body = m.board(h)
	}
	screen := strings.Join(append(block(body, m.w, h), foot...), "\n")
	switch {
	case m.help:
		screen = m.over(screen, m.helpBox())
	case m.flow != nil:
		screen = m.over(screen, m.flowBox())
	}
	// On a tiny terminal a box, or a warning over the footer, is too large.
	l := strings.Split(screen, "\n")
	for i := range l {
		l[i] = ansi.Truncate(l[i], m.w, "")
	}
	return strings.Join(l[:min(len(l), m.h)], "\n")
}

func (m *Model) pageView(h int) []string {
	l := m.detail(m.page.o, m.w-4, true)
	from := max(0, min(m.page.scroll, len(l)-max(1, h-2)))
	out := []string{""}
	for _, x := range l[from:] {
		out = append(out, "  "+x)
	}
	return out
}

type hint struct{ k, t string }

func (m *Model) hints() []hint {
	switch {
	case m.text != nil:
		return []hint{{"↑↓", "scroll"}, {"y", "copy"}, {"esc", "close"}}
	case m.help:
		return []hint{{"any key", "closes help"}}
	case m.flow != nil:
		return nil // the box has its own
	case m.find != nil:
		return []hint{{"enter", "go"}, {"↑↓", "choose"}, {"tab", "kind"}, {"is:working @account", "narrow"}, {"esc", "close"}}
	case m.typing:
		return []hint{{"enter", "keep"}, {"esc", "clear"}, {"↑↓", "move"}}
	case m.page != nil:
		return []hint{{"enter", "act"}, {"↑↓", "scroll"}, {"c", "as statements"}, {"y", "copy"}, {"esc", "back"}}
	}
	switch m.view {
	case vSessions:
		return []hint{{"enter", "act"}, {"f", "find"}, {"g", "group"}, {"space", "fold"}, {"y", "copy resume"}, {"o", "open"}, {"?", "help"}, {"q", "quit"}}
	case vDefaults:
		return []hint{{"enter", "act"}, {"f", "find"}, {":", "statement"}, {"?", "help"}, {"q", "quit"}}
	case vLog:
		return []hint{{"y", "copy"}, {"f", "find"}, {"?", "help"}, {"q", "quit"}}
	}
	return []hint{{"enter", "act"}, {"n", "new"}, {"o", "open"}, {"f", "find"}, {"/", "filter"}, {"c", "as statements"}, {"?", "help"}, {"q", "quit"}}
}

// reads is the statement the screen shows the output of, so what is on it
// can be had in a script.
func (m *Model) reads() string {
	switch {
	case m.text != nil:
		return m.text.stmt
	case m.find != nil || m.flow != nil:
		return ""
	case m.page != nil:
		o := m.page.o
		if o.kind == kPlaybook {
			return "EXPLAIN PLAYBOOK " + o.id
		}
		return map[kind]string{kSession: "SHOW SESSIONS", kAccount: "SHOW ACCOUNT " + o.id, kEnv: "SHOW ENV " + o.id}[o.kind]
	}
	return []string{"SHOW SESSIONS", "SHOW PLAYBOOKS", "SHOW ACCOUNTS", "SHOW ENVS", "SHOW DEFAULTS", ""}[m.view]
}

func (m *Model) footer() string {
	if m.ask != nil {
		// The question first, whole; the folder after it, shortened to what
		// is left, so a deep folder or a narrow terminal never hides it.
		q := " Replace " + filepath.Base(m.ask.path) + "? Type y to replace; any other key keeps it."
		if room := m.w - width(q) - 3; room >= 8 {
			q += " (" + midTruncate(m.short(filepath.Dir(m.ask.path)), room) + ")"
		}
		return fit(fg(m.th.warn).Render(q), m.w)
	}
	if m.leaving {
		return fit(" Quitting once the statement is through…", m.w)
	}
	if m.msg != "" {
		return fit(" "+fg(m.th.accent).Render(truncate(m.msg, m.w-2)), m.w)
	}
	right := ""
	if r := m.reads(); r != "" && m.loaded {
		right = m.th.dim("cpb " + r + " ")
	}
	left := " "
	for i, x := range m.hints() {
		n := m.th.strong(x.k) + " " + m.th.dim(x.t) + "  "
		if width(left+n) > m.w {
			break
		}
		if width(left+n)+width(right) > m.w && i > 3 {
			break // the first keys matter more than the statement
		}
		left += n
	}
	if width(left)+width(right) > m.w {
		right = ""
	}
	return fit(left, m.w-width(right)) + right
}

func (m *Model) helpBox() string {
	k := func(k, t string) string { return m.th.strong(pad(k, 9)) + t }
	left := []string{
		k("↑↓ j k", "move"), k("1-6 tab", "views"), k("enter", "act on it"), k("o", "open all of it"),
		k("n", "new"), k(":", "type a statement"), k("f", "find anything"), k("/", "filter this list"),
		k("g", "group sessions"), k("space", "fold a group"), k("y", "copy"), k("c", "as statements"),
		k("e", "export as .cpb"), k("r", "read again"), k("q", "quit"),
	}
	right := []string{m.th.dim("Sessions")}
	for i, n := range stateNames {
		right = append(right, fg(m.stateColor(i)).Render(pad(stateMarks[i], 3))+n)
	}
	right = append(right, fg(m.th.bad).Render(pad("□", 3))+"Idle, account at a limit", "",
		m.th.dim("Every change is a cpb"), m.th.dim("statement: you see it and"), m.th.dim("its plan before it runs."), "",
		m.th.dim("Past sessions:"), m.th.dim("<launcher> --resume"))
	var l []string
	for i := range left {
		r := ""
		if i < len(right) {
			r = right[i]
		}
		l = append(l, pad(left[i], 29)+r)
	}
	return m.th.box(l, min(64, m.w-2))
}
