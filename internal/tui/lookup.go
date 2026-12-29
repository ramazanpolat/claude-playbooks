package tui

import (
	"sort"
	"strings"
	"time"
)

// kind is what an object on screen is.
type kind int

const (
	kNone kind = iota
	kSession
	kPlaybook
	kAccount
	kEnv
	kDefaults
	kGroup // a heading of the sessions list
	kLog
)

// obj names one object: a session by its id, the rest by name.
type obj struct {
	kind kind
	id   string
}

// The states a session is sorted into. Working is whatever Claude Code does
// not call idle; the idle ones are told apart by how long they have been.
const (
	stLimit = iota
	stWork
	stRecent
	stToday
	stQuiet
)

var (
	stateNames = []string{"Stopped at a limit", "Working", "Idle under an hour", "Idle today", "Quiet for a day or more"}
	stateMarks = []string{"■", "●", "○", "○", "·"}
)

func parseTime(s string) time.Time {
	t, _ := time.Parse(time.RFC3339, s)
	return t
}

// active is when a session last did something: its start, before a message.
func (s Session) active() time.Time {
	if s.LastActive != nil {
		if t := parseTime(*s.LastActive); !t.IsZero() {
			return t
		}
	}
	return parseTime(s.StartedAt)
}

func (s Session) state(now time.Time) int {
	idle := now.Sub(s.active())
	switch {
	case s.AtLimit != nil:
		return stLimit
	case s.Status != nil && *s.Status != "idle":
		return stWork
	case idle < time.Hour:
		return stRecent
	case idle < 24*time.Hour:
		return stToday
	}
	return stQuiet
}

// title is a session's name, or its folder's when it has none.
func (s Session) title() string {
	if s.Name != nil && *s.Name != "" {
		return *s.Name
	}
	return base(s.Cwd)
}

// worktree names the git worktree a session works in: what a label
// "worktree" says, else the branch cpb found there, else its folder's name;
// "" when none is known.
func (s Session) worktree() string {
	if l := s.Labels; l != nil {
		if v := orWord(l.Session["worktree"], l.Launch["worktree"]); v != "" {
			return v
		}
	}
	if s.Worktree == nil {
		return ""
	}
	return orWord(deref(s.Worktree.Branch), base(s.Worktree.Path))
}

// worktreePath is that worktree's folder, "" when cpb did not find it.
func (s Session) worktreePath() string {
	if s.Worktree == nil {
		return ""
	}
	return s.Worktree.Path
}

func base(p string) string {
	p = strings.TrimRight(p, "/")
	return p[strings.LastIndexByte(p, '/')+1:]
}

func (s *State) playbook(name string) *Playbook {
	for i := range s.Playbooks {
		if s.Playbooks[i].Name == name {
			return &s.Playbooks[i]
		}
	}
	return nil
}

func (s *State) account(name string) *Account {
	for i := range s.Accounts {
		if s.Accounts[i].Name == name {
			return &s.Accounts[i]
		}
	}
	return nil
}

func (s *State) env(name string) *EnvSet {
	for i := range s.Envs {
		if s.Envs[i].Name == name {
			return &s.Envs[i]
		}
	}
	return nil
}

func (s *State) session(id string) *Session {
	for i := range s.Sessions {
		if s.Sessions[i].SessionID == id {
			return &s.Sessions[i]
		}
	}
	return nil
}

// usage is the allowance an account draws on.
func (s *State) usage(account string) *Usage {
	for i := range s.Usage {
		if s.Usage[i].Account == account || has(s.Usage[i].Accounts, account) {
			return &s.Usage[i]
		}
	}
	return nil
}

func (s *State) sessions(keep func(*Session) bool) []*Session {
	var out []*Session
	for i := range s.Sessions {
		if keep(&s.Sessions[i]) {
			out = append(out, &s.Sessions[i])
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].active().After(out[j].active()) })
	return out
}

func (s *State) sessionsOf(playbook string) []*Session {
	return s.sessions(func(x *Session) bool { return x.Playbook == playbook })
}

func (s *State) sessionsOn(account string) []*Session {
	return s.sessions(func(x *Session) bool { return deref(x.Account) == account })
}

// accountNames are the stored accounts and the allowances no stored account
// draws on (the machine's login, a playbook's own), the busiest first.
func (s *State) accountNames() []string {
	var out []string
	for _, a := range s.Accounts {
		out = append(out, a.Name)
	}
	for _, u := range s.Usage {
		known := has(out, u.Account)
		for _, a := range u.Accounts {
			known = known || has(out, a)
		}
		if !known {
			out = append(out, u.Account)
		}
	}
	n := map[string]int{}
	for _, x := range s.Sessions {
		n[deref(x.Account)]++
	}
	sort.SliceStable(out, func(i, j int) bool { return n[out[i]] > n[out[j]] })
	return out
}

func has(l []string, x string) bool {
	for _, v := range l {
		if v == x {
			return true
		}
	}
	return false
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// matches is whether every word of the filter is somewhere in the fields.
func matches(filter string, fields ...string) bool {
	hay := strings.ToLower(strings.Join(fields, "\n"))
	for _, w := range strings.Fields(strings.ToLower(filter)) {
		if !strings.Contains(hay, w) {
			return false
		}
	}
	return true
}

// modelName is a Claude model id as people say it: Opus 5.6. Any other id,
// or one with more in it than a version, stays as it is.
func modelName(id string) string {
	p := strings.Split(strings.TrimPrefix(id, "claude-"), "-")
	if !strings.HasPrefix(id, "claude-") || len(p) != 3 || p[0] == "" || len(p[1]) > 2 || len(p[2]) > 2 {
		return id
	}
	return strings.ToUpper(p[0][:1]) + p[0][1:] + " " + p[1] + "." + p[2]
}

const (
	fiveHours = 5 * time.Hour
	oneWeek   = 7 * 24 * time.Hour
)

// pace says when a window runs out if it goes on being used as it has been
// since it opened: "" when it lasts until its reset, or when too little of
// it has passed to say. An estimate, and written as one.
func pace(w *UsageWindow, length time.Duration, now time.Time) string {
	if w == nil || w.Reset || w.UsedPercentage <= 0 {
		return ""
	}
	if w.UsedPercentage >= 100 {
		return "used up"
	}
	left := parseTime(w.ResetsAt).Sub(now)
	gone := length - left
	if gone < length/20 || left <= 0 {
		return ""
	}
	if out := time.Duration(float64(gone) * (100 - w.UsedPercentage) / w.UsedPercentage); out < left {
		return "runs out in ~" + until(out)
	}
	return ""
}
