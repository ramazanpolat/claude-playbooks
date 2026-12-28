// Package tui is `cpb tui`: a terminal UI over cpb's grammar (v3.25.0).
//
// It is a thin front-end. Every read is a cpb statement's --json output,
// run as a subprocess of cpb itself (see Runner); the package imports
// nothing of cpb's engine, so what it shows is exactly what the command
// line prints, and it can do nothing the grammar cannot. Every change is a
// statement too: shown, planned by APPLY --dry-run --json, and applied when
// the user confirms it.
//
// Secret values never reach it: cpb's --json prints references as
// references and plaintext credentials redacted, and SHOW CREATE is always
// run with --skip-secrets. What the user types is masked when it looks like
// a credential (mask.go), and statements go to cpb on stdin, never in argv
// or in a file.
package tui

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"unicode"
)

// Runner runs cpb.
type Runner interface {
	// Run runs one command and returns its stdout. A non-zero exit is an
	// error carrying cpb's stderr, which is where its refusals are.
	Run(args ...string) ([]byte, error)
	// Apply runs `APPLY /dev/stdin` with args after it and the statements on
	// stdin, and returns its stdout and stderr.
	Apply(statements string, args ...string) (out []byte, notes string, err error)
}

// applyArgs is the command Apply runs.
func applyArgs(args []string) []string { return append([]string{"APPLY", "/dev/stdin"}, args...) }

// ExecRunner runs cpb's own binary. Prefix goes before every command: the
// --playbooks-dir the TUI itself was started with, so both look at the
// same registry.
type ExecRunner struct {
	Bin    string
	Prefix []string
}

func (r ExecRunner) Run(args ...string) ([]byte, error) {
	c := exec.Command(r.Bin, append(append([]string{}, r.Prefix...), args...)...)
	var stderr bytes.Buffer
	c.Stderr = &stderr
	out, err := c.Output()
	if err != nil {
		msg := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(stderr.String()), "Error: "))
		if msg == "" {
			msg = err.Error()
		}
		return out, errors.New(msg)
	}
	return out, nil
}

// Apply runs in a session of its own, without a terminal: nothing it starts
// (git, a secret helper) can prompt over the screen, and a terminal that
// closes does not interrupt a write.
func (r ExecRunner) Apply(statements string, args ...string) ([]byte, string, error) {
	c := exec.Command(r.Bin, append(append([]string{}, r.Prefix...), applyArgs(args)...)...)
	c.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	c.Stdin = strings.NewReader(statements)
	var out, notes bytes.Buffer
	c.Stdout, c.Stderr = &out, &notes
	err := c.Run()
	return out.Bytes(), notes.String(), err
}

// The shapes below are the subset of cpb's --json objects the TUI shows
// (SPEC.md, "Output" and "Sessions"). Fields it does
// not show are not decoded.

type Var struct {
	Key       string  `json:"key"`
	Value     *string `json:"value"`
	Ref       *string `json:"ref"`
	Redacted  bool    `json:"redacted"`
	Plaintext bool    `json:"plaintext"`
	Blocked   bool    `json:"blocked"`
	Layer     *struct {
		Kind string `json:"kind"`
		Name string `json:"name"`
	} `json:"layer"`
}

// Shown is a variable as the TUI prints it: a reference as a reference, a
// redacted credential as "(redacted…)", never a secret value (cpb has
// already withheld it).
func (v Var) Shown() string {
	switch {
	case v.Blocked:
		return "blocked"
	case v.Ref != nil:
		return "FROM '" + *v.Ref + "'"
	case v.Redacted && v.Plaintext:
		return "(redacted, plaintext)"
	case v.Redacted:
		return "(redacted)"
	case v.Value != nil:
		return *v.Value
	}
	return "-"
}

// LayerName is where an effective variable comes from, as EXPLAIN says.
func (v Var) LayerName() string {
	if v.Layer == nil {
		return "-"
	}
	switch v.Layer.Kind {
	case "env", "defaults":
		return v.Layer.Kind + " " + v.Layer.Name
	case "playbook":
		return "playbook"
	}
	return v.Layer.Kind + " " + v.Layer.Name
}

type Playbook struct {
	Name        string  `json:"name"`
	Description *string `json:"description"`
	Version     *string `json:"version"`
	Path        string  `json:"path"`
	Source      *struct {
		URL    string  `json:"url"`
		Branch *string `json:"branch"`
	} `json:"source"`
	Linked   *string  `json:"linked"`
	Launcher *string  `json:"launcher"`
	Envs     []string `json:"envs"`
	Vars     []Var    `json:"vars"`
	Sandbox  struct {
		Always bool `json:"always"`
	} `json:"sandbox"`
	// LoginProperty is the login property: "isolated" or "shared".
	LoginProperty string `json:"login"`
	// Accounts is USE ACCOUNT's list, Account what a launch runs on.
	Accounts           []string `json:"accounts"`
	Account            *string  `json:"account"`
	GlobalInstructions string   `json:"global_instructions"`
	Failover           string   `json:"failover"`
	Marketplaces       []struct {
		Name string `json:"name"`
	} `json:"marketplaces"`
	Plugins []struct {
		ID      string `json:"id"`
		Enabled bool   `json:"enabled"`
	} `json:"plugins"`
	Agent      *string `json:"agent"`
	MCPServers []struct {
		Name      string  `json:"name"`
		Transport string  `json:"transport"`
		Command   *string `json:"command"`
		URL       *string `json:"url"`
		Env       []Var   `json:"env"`
		Headers   []Var   `json:"headers"`
	} `json:"mcp_servers"`
	Tools struct {
		Allow []string `json:"allow"`
		Deny  []string `json:"deny"`
	} `json:"tools"`
	Skills []struct {
		Name   string `json:"name"`
		Source string `json:"source"`
		Mode   string `json:"mode"`
	} `json:"skills"`
	Statusline struct {
		Command *string `json:"command"`
		Refresh *int    `json:"refresh"`
	} `json:"statusline"`
	Model       *string `json:"model"`
	ModelPicker *struct {
		Mode    string `json:"mode"`
		Options []struct {
			Model string  `json:"model"`
			Label *string `json:"label"`
		} `json:"options"`
	} `json:"model_picker"`
}

// Login is the kind of login the playbook has: never a value.
func (p Playbook) Login() string {
	switch {
	case p.Sandbox.Always:
		return "sandbox"
	case p.LoginProperty == "isolated":
		return "isolated"
	}
	return "shared"
}

type Session struct {
	Playbook   string  `json:"playbook"`
	ConfigDir  string  `json:"config_dir"`
	PID        int     `json:"pid"`
	SessionID  string  `json:"session_id"`
	Cwd        string  `json:"cwd"`
	Kind       string  `json:"kind"`
	Status     *string `json:"status"`
	Name       *string `json:"name"`
	StartedAt  string  `json:"started_at"`
	LastActive *string `json:"last_active"`
	Model      *string `json:"model"`
	Launcher   *string `json:"launcher"`
	Resume     string  `json:"resume"`
	TTY        *string `json:"tty"` // v3.25.0; nil from an older cpb
	// Account and AtLimit (v4.8.0): nil from an older cpb.
	Account *string       `json:"account"`
	AtLimit *SessionLimit `json:"at_limit"`
	// AccountAtLimit (v4.8.0): the limit the session's account is at.
	AccountAtLimit *SessionLimit `json:"account_at_limit"`
	// Labels (v4.9.0) and Worktree (v4.13.0): nil from an older cpb.
	Labels   *SessionLabels   `json:"labels"`
	Worktree *SessionWorktree `json:"worktree"`
}

// SessionLabels are a session's labels, by who set them.
type SessionLabels struct {
	Launch  map[string]string `json:"launch"`
	Session map[string]string `json:"session"`
}

// SessionWorktree is the linked git worktree a session works in.
type SessionWorktree struct {
	Path   string  `json:"path"`
	Branch *string `json:"branch"`
}

// Usage is one row of SHOW USAGE --json (v4.8.0).
type Usage struct {
	Account         string       `json:"account"`
	Accounts        []string     `json:"accounts"`
	LiveSessions    int          `json:"live_sessions"`
	SessionsAtLimit int          `json:"sessions_at_limit"`
	State           string       `json:"state"`
	FiveHour        *UsageWindow `json:"five_hour"`
	SevenDay        *UsageWindow `json:"seven_day"`
	SeenAt          *string      `json:"seen_at"`
}

// UsageWindow is one window of a usage row.
type UsageWindow struct {
	UsedPercentage float64 `json:"used_percentage"`
	ResetsAt       string  `json:"resets_at"`
	Reset          bool    `json:"reset"`
}

// SessionLimit is the usage limit a session is stopped at.
type SessionLimit struct {
	Window   string `json:"window"`
	ResetsAt string `json:"resets_at"`
}

// name is the limit in words: weekly, 5-hour, or cpb's name for the window.
func (l SessionLimit) name() string {
	switch l.Window {
	case "five_hour":
		return "5-hour"
	case "seven_day":
		return "weekly"
	}
	return l.Window
}

// Account is one row of SHOW ACCOUNTS --json. Its identity label is not
// decoded: it may be an e-mail address, and the screen may be shared.
type Account struct {
	Name          string            `json:"name"`
	Description   *string           `json:"description"`
	Provider      string            `json:"provider"`
	BaseURL       *string           `json:"base_url"`
	Auth          string            `json:"auth"`
	AuthRef       *string           `json:"auth_ref"`
	AuthPlaintext bool              `json:"auth_plaintext"`
	Access        string            `json:"access"`
	Models        map[string]string `json:"models"`
	UsableModels  []string          `json:"usable_models"`
	UsedBy        []string          `json:"used_by"`
	Default       bool              `json:"default"`
}

type EnvSet struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Vars        []Var    `json:"vars"`
	UsedBy      []string `json:"used_by"`
	Default     bool     `json:"default"`
}

// Defaults is SHOW DEFAULTS --json: its env sets and its property,
// secret_helper, with where it is set beside it.
type Defaults struct {
	Envs             []string `json:"envs"`
	SecretHelper     *string  `json:"secret_helper"`
	SecretHelperFrom *string  `json:"secret_helper_from"`
	Account          *string  `json:"account"`
	Failover         string   `json:"failover"`
	FailoverAccounts []string `json:"failover_accounts"`
	MachineModels    []string `json:"machine_models"`
}

type Explain struct {
	Vars []Var `json:"vars"`
}

// State is everything the TUI shows, as read from cpb.
type State struct {
	Playbooks []Playbook
	Sessions  []Session
	Usage     []Usage
	Accounts  []Account
	Envs      []EnvSet
	Defaults  Defaults
}

// PartialRead is a list read that printed the rows it could read and left
// out playbooks whose manifests cannot be read, exiting 1: the rows are
// kept, and the message (cpb's stderr) says which were left out.
type PartialRead struct{ Msg string }

func (p *PartialRead) Error() string { return p.Msg }

// printableJSON is JSON whose strings hold no control characters: a session
// can be named anything, and a name must not move the cursor or break a line.
func printableJSON(b []byte) []byte {
	out := make([]byte, 0, len(b))
	for i := 0; i < len(b); i++ {
		if b[i] != '\\' || i+1 >= len(b) {
			out = append(out, b[i])
			continue
		}
		n := 2
		control := bytes.IndexByte([]byte("nrtbf"), b[i+1]) >= 0
		if b[i+1] == 'u' && i+5 < len(b) {
			n = 6
			c, err := strconv.ParseUint(string(b[i+2:i+6]), 16, 16)
			control = err == nil && unicode.IsControl(rune(c))
		}
		if control {
			out = append(out, ' ')
		} else {
			out = append(out, b[i:i+n]...)
		}
		i += n - 1
	}
	return bytes.Map(func(r rune) rune {
		if r != '\n' && unicode.IsControl(r) { // a newline here is between values
			return ' '
		}
		return r
	}, out)
}

// printable is text for the screen, which may have several lines.
func printable(s string) string {
	return strings.Map(func(r rune) rune {
		if r != '\n' && unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
}

func readJSON(r Runner, v any, args ...string) error {
	out, err := r.Run(args...)
	if err != nil {
		if len(bytes.TrimSpace(out)) > 0 && json.Unmarshal(printableJSON(out), v) == nil {
			return &PartialRead{Msg: strings.Join(strings.Fields(strings.ReplaceAll(err.Error(), "\n", "; ")), " ")}
		}
		return fmt.Errorf("cpb %s: %w", strings.Join(args, " "), err)
	}
	if err := json.Unmarshal(printableJSON(out), v); err != nil {
		return fmt.Errorf("cpb %s: %v", strings.Join(args, " "), err)
	}
	return nil
}

// The statements behind each read, shown in the status bar.
var (
	readPlaybooks = []string{"SHOW", "PLAYBOOKS", "--json"}
	readSessions  = []string{"SHOW", "SESSIONS", "--json"}
	readEnvs      = []string{"SHOW", "ENVS", "--json"}
	readDefaults  = []string{"SHOW", "DEFAULTS", "--json"}
	readUsage     = []string{"SHOW", "USAGE", "--json"}
	readAccounts  = []string{"SHOW", "ACCOUNTS", "--json"}
)

// loadState reads everything the screens show, side by side. A read that
// left playbooks out keeps its rows; the state comes back with that
// PartialRead.
func loadState(r Runner) (State, error) {
	var s State
	err := readAll(r, []read{{&s.Playbooks, readPlaybooks}, {&s.Sessions, readSessions}, {&s.Usage, readUsage},
		{&s.Accounts, readAccounts}, {&s.Envs, readEnvs}, {&s.Defaults, readDefaults}})
	return s, err
}

// loadLive reads what changes by itself: the sessions and the usage.
func loadLive(r Runner) ([]Session, []Usage, error) {
	var s []Session
	var u []Usage
	err := readAll(r, []read{{&s, readSessions}, {&u, readUsage}})
	return s, u, err
}

type read struct {
	v    any
	args []string
}

// readAll runs the reads at once. The first failure, in their order, is the
// error; without one, the first PartialRead.
func readAll(r Runner, reads []read) error {
	errs := make([]error, len(reads))
	var wg sync.WaitGroup
	for i, x := range reads {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = readJSON(r, x.v, x.args...)
		}()
	}
	wg.Wait()
	var partial error
	for _, err := range errs {
		var p *PartialRead
		switch {
		case errors.As(err, &p):
			if partial == nil {
				partial = p
			}
		case err != nil:
			return err
		}
	}
	return partial
}

func loadExplain(r Runner, name string) (Explain, error) {
	var e Explain
	return e, readJSON(r, &e, "EXPLAIN", "PLAYBOOK", name, "--json")
}

// showCreate is SHOW CREATE for one object, always without secrets.
func showCreate(r Runner, object, name string) (string, error) {
	out, err := r.Run("SHOW", "CREATE", object, name, "--skip-secrets")
	if err != nil {
		return "", fmt.Errorf("cpb SHOW CREATE %s %s: %w", object, name, err)
	}
	return string(out), nil
}
