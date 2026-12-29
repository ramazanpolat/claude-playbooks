package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"

	"github.com/ramazanpolat/claude-playbooks/internal/config"
	"github.com/ramazanpolat/claude-playbooks/internal/grammar"
	"github.com/ramazanpolat/claude-playbooks/internal/manifest"
	"github.com/ramazanpolat/claude-playbooks/internal/shell"
)

// CREATE SECRET (SPEC.md, "CREATE SECRET") is the store step of cpb play
// (play_store.go) called alone: the step asks for the value, and nothing
// here reads, holds or writes one. What the step does not do is said there.

// secretJSON is CREATE SECRET … --json: never a value, or its length.
type secretJSON struct {
	Reference string `json:"reference"`
	Store     string `json:"store"`
	Stored    bool   `json:"stored"`
}

// secretInteractive reports whether a person can be asked here: standard
// input is a terminal, and so is where the step's words go. A variable, so
// a test on a pseudo-terminal of its own can say so.
var secretInteractive = func(out *os.File) bool { return isTerminal(os.Stdin) && isTerminal(out) }

func createSecretStatement(st *grammar.Stmt) error {
	ref := st.Name
	x, err := resolveHelperFor([]string{ref})
	if err != nil {
		if errors.Is(err, errNoHelper) {
			return fmt.Errorf("%w; cpb's default helper keeps 'cpb:<name>' references only. Nothing was asked for or stored", err)
		}
		return err
	}

	// The helper is asked before the person is. Only its notStoredExit
	// means "not stored": a helper that cannot answer never counts as one
	// that holds the reference, nor as one that does not.
	var said limitedBuffer
	var ee *exec.ExitError
	stored := false
	switch err := helperCheck(x, "CPB_SECRET", ref, &said); {
	case err == nil:
		stored = true
	case errors.As(err, &ee) && ee.ExitCode() == notStoredExit:
	default:
		why := err.Error()
		if line := firstLine(said.String()); line != "" {
			why += ": " + line
		}
		return fmt.Errorf("secret helper %s could not say whether %s is stored (%s); nothing was asked for or stored", x.name, ref, why)
	}

	kind, where := "helper", "the store of your secret helper "+x.name
	if x.def {
		s, err := defaultSecretStore()
		if err != nil {
			return err
		}
		name := strings.TrimPrefix(ref, manifest.CPBRefPrefix)
		t, err := s.target(name)
		if err != nil {
			return fmt.Errorf("where %s is kept cannot be said now: %w; nothing was asked for or stored", ref, err)
		}
		kind, where = t.kind, s.describe(name, t)
	}

	if stored {
		if !st.IfNotExists {
			return fmt.Errorf("%s is stored already, and cpb never replaces a stored secret: store the new value under a new name, then point to that one. Nothing was asked for", ref)
		}
		return reportSecret(st, secretJSON{ref, kind, true}, ref+" is stored already; unchanged")
	}
	if st.DryRun {
		return reportSecret(st, secretJSON{ref, kind, false}, fmt.Sprintf("%s is not stored on this machine yet. Its value would be asked for at your terminal and written to %s.", ref, where))
	}

	// With --json the answer alone goes to standard output, and the step
	// speaks on standard error.
	out := os.Stdout
	if st.JSON {
		out = os.Stderr
	}
	if why := storeStepRefusal(ref, secretInteractive(out), false, nil); why != "" {
		return fmt.Errorf("cpb asks for a value only from your own terminal (%s); nothing was asked for or stored. Run this there yourself: %s", why, createSecretCommand(ref))
	}
	if st.JSON {
		stepOut = os.Stderr
		defer func() { stepOut = nil }()
	}
	if err := storeSecret(ref); err != nil {
		return err
	}
	if !st.JSON {
		return nil // the step said "Stored <ref>."
	}
	return reportSecret(st, secretJSON{ref, kind, true}, "")
}

func reportSecret(st *grammar.Stmt, r secretJSON, line string) error {
	if !st.JSON {
		fmt.Println(line)
		return nil
	}
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	fmt.Println(string(b))
	return nil
}

// stepOut is where the store step's words go; nil is standard output.
var stepOut io.Writer

func stepWriter() io.Writer {
	if stepOut != nil {
		return stepOut
	}
	return os.Stdout
}

// createSecretCommand is the command that stores ref, to paste into bash or
// zsh as it stands. Double quotes around the statement read best, but a
// shell still acts on $, `, \, " and (when interactive) ! inside them, so a
// reference that holds one gets single quotes instead.
func createSecretCommand(ref string) string {
	s := (&grammar.Stmt{Verb: grammar.Create, Object: grammar.Secret, Name: ref}).String()
	cpb := "cpb "
	// The secret helper is the registry's: the command names the one in
	// use, or the value could go to another registry's helper. A launch
	// hands its own to the default helper in the environment.
	if config.PlaybooksDir != "" || os.Getenv(config.PlaybooksDirEnv) != "" {
		cpb += "--playbooks-dir " + shellWord(absPath(config.ResolvePlaybooksDir())) + " "
	}
	if strings.ContainsAny(s, "$`\\\"!") {
		return cpb + shell.QuoteArg(s)
	}
	return cpb + `"` + s + `"`
}

// storeItHint says how to store a cpb: reference that is not stored.
func storeItHint(ref string) string {
	return "Store it from your own terminal: " + createSecretCommand(ref)
}
