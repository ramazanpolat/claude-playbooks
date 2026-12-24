package cmd

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/ramazanpolat/claude-playbooks/internal/config"
	"github.com/ramazanpolat/claude-playbooks/internal/grammar"
	"github.com/ramazanpolat/claude-playbooks/internal/launcher"
	"github.com/ramazanpolat/claude-playbooks/internal/manifest"
	"github.com/ramazanpolat/claude-playbooks/internal/shell"
)

// installLauncher writes the launcher command for a playbook and reports the
// outcome. The playbook itself is already on disk when this runs, so every
// failure is a warning with manual instructions, never a command failure.
func installLauncher(cmdName, playbookName, configDir string) {
	manual := func() {
		fmt.Printf("\nRun with:\n  cpb run %s\n", shell.QuoteArg(playbookName))
	}

	if !launcherOpsAllowed() {
		fmt.Fprintf(os.Stderr, "Note: launchers are managed only for the default playbooks root (%s); none written for custom root %s.\n", defaultPlaybooksRoot(), config.ResolvePlaybooksDir())
		fmt.Printf("\nRun with:\n  cpb --playbooks-dir %s run %s\n", shell.QuoteArg(config.ResolvePlaybooksDir()), shell.QuoteArg(playbookName))
		return
	}

	// The registry is the ownership authority: refuse a launcher name that
	// already addresses another playbook, or the shared name would resolve
	// to whichever playbook wins the registry scan.
	if owner, oerr := commandNameOwner(cmdName, playbookName); oerr == nil && owner != nil {
		fmt.Fprintf(os.Stderr, "Warning: launcher name %q already addresses playbook %q; no launcher written\n", cmdName, owner.Name)
		manual()
		return
	}

	dir, err := config.ResolveLauncherDir()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Warning: no launcher written: %v\n", err)
		manual()
		return
	}
	path, err := launcher.Write(dir, cmdName)
	if errors.Is(err, launcher.ErrTaken) {
		fmt.Fprintf(os.Stderr, "Warning: %v\n", err)
		fmt.Fprintf(os.Stderr, "Register a different launcher with: cpb ALTER PLAYBOOK %s SET launcher = <name> — rename the playbook (and its launcher) with: cpb ALTER PLAYBOOK %s RENAME TO <new-name> — or remove the conflicting file.\n", shell.QuoteArg(playbookName), shell.QuoteArg(playbookName))
		manual()
		return
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "Warning: no launcher written: %v\n", err)
		manual()
		return
	}

	fmt.Printf("Launcher: %s  (at %s)\n", cmdName, path)
	warnIfShadowedOrUnreachable(cmdName, path, configDir)
	fmt.Printf("\nRun it now:\n  %s\n", shell.QuoteArg(cmdName))
}

// warnIfShadowedOrUnreachable checks that typing cmdName will actually run
// the launcher just written: the launcher directory must be on PATH and no
// other executable may resolve first.
func warnIfShadowedOrUnreachable(cmdName, path, configDir string) {
	if resolved, err := exec.LookPath(cmdName); err != nil {
		dir, _ := config.ResolveLauncherDir()
		fmt.Fprintf(os.Stderr, "Warning: %s is not on your PATH. Add it with:\n  export PATH=%s:\"$PATH\"\n", dir, shell.QuoteArg(dir))
	} else if resolved != path {
		fmt.Fprintf(os.Stderr, "Warning: %q resolves to %s, which shadows the launcher at %s\n", cmdName, resolved, path)
	}
}

// defaultPlaybooksRoot is the root multicall dispatch resolves when neither
// flag nor environment applies.
func defaultPlaybooksRoot() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".claude-playbooks")
}

// checkLauncherConflict guards every registering statement's launcher and
// the empty launcher (none): given together, the launcher it asks for would
// be ambiguous.
func checkLauncherConflict(launcher string, noLauncher bool) error {
	if noLauncher && launcher != "" {
		return fmt.Errorf("launcher = '' (none) and a launcher name cannot be used together")
	}
	return nil
}

// resolveLauncherName resolves the launcher command a registration will
// actually write — the effective alias (an explicit --alias, or one imported
// with a manifest) falling back to the playbook's own name — and preflights
// it: an unwritable name (reserved, path-like) must fail BEFORE the playbook
// joins the registry, not as a post-registration warning, so the error
// carries the --no-alias escape hatch. The returned name is the one callers
// must write, so validation and registration cannot drift apart. Returns ""
// under --no-alias. verb names the command in the message (e.g. "install",
// "link", "create the playbook").
func resolveLauncherName(noAlias bool, effectiveAlias, fallbackName, verb string) (string, error) {
	return resolveLauncherNameKeeping(noAlias, effectiveAlias, fallbackName, verb, "")
}

// resolveLauncherNameKeeping is resolveLauncherName for a playbook that
// already has the launcher kept (its manifest alias, "" for none): a
// launcher it keeps across the change (a RENAME TO that restates or leaves
// its alias) is kept as it is, made under whatever rules it was made under;
// only a name that is new to the playbook must pass checkNewLauncher.
func resolveLauncherNameKeeping(noAlias bool, effectiveAlias, fallbackName, verb, kept string) (string, error) {
	if noAlias {
		return "", nil
	}
	name := effectiveAlias
	if name == "" {
		name = fallbackName
	}
	if kept != "" && name == kept {
		if err := launcher.ValidateName(name); err != nil {
			return "", err
		}
		return name, nil
	}
	if err := checkNewLauncher(name); err != nil {
		return "", fmt.Errorf("%w (add SET launcher = '<another name>', or SET launcher = '' to %s without a launcher)", err, verb)
	}
	return name, nil
}

// checkNewLauncher refuses a name a NEW launcher may not take: an invalid
// or reserved one (cpb, claude), a keyword, or one that collides with a
// command already on PATH or a file in the launcher directory that cpb did
// not write. A launcher named after an existing command hides it from
// every shell, cpb's own subprocesses included (a `git` launcher
// re-dispatches cpb's clone into a playbook). The collision checks run
// only where cpb writes launchers; elsewhere no launcher is written.
func checkNewLauncher(name string) error {
	if err := launcher.CheckNew(name); err != nil {
		return err
	}
	if grammar.IsKeyword(name) {
		return fmt.Errorf("launcher name %q is a keyword", name)
	}
	if !launcherOpsAllowed() {
		return nil
	}
	ldir, err := config.ResolveLauncherDir()
	if err != nil {
		return nil // no launcher can be written; the write reports it
	}
	if p := launcher.Shadowed(ldir, name); p == filepath.Join(ldir, name) {
		return fmt.Errorf("launcher name %q is taken by a file cpb did not generate", name)
	} else if p != "" {
		return fmt.Errorf("launcher name %q is taken: %s is not a cpb launcher, and a launcher of that name would hide it or be hidden by it", name, p)
	}
	return nil
}

// checkLauncherKept is checkNewLauncher for a launcher that may already be
// in place: a launcher cpb wrote under that name is kept as it is, so only
// a name that would be written anew is checked.
func checkLauncherKept(name string) error {
	if launcherOpsAllowed() {
		if ldir, err := config.ResolveLauncherDir(); err == nil {
			if _, exists, foreign := launcher.Lookup(ldir, name); exists && !foreign {
				return nil
			}
		}
	}
	return checkNewLauncher(name)
}

// writeAliasManifest records alias in the playbook's manifest so multicall
// dispatch can resolve the command at invocation time, bootstrapping a
// minimal manifest when the playbook has none. Failures are returned to the
// caller, whose rollback differs by command (a created directory is removed;
// an external target's manifest is left to its own cleanup).
func writeAliasManifest(dir, name, alias string) error {
	m, err := manifest.Read(dir)
	if err != nil {
		return err
	}
	if m == nil {
		// manifest.Write defaults an empty version, so the bootstrap needs
		// only the name.
		m = &manifest.Manifest{Name: name}
	}
	if m.Launcher == alias {
		return nil
	}
	m.Launcher = alias
	return manifest.Write(dir, m)
}

// captureManifestRestore snapshots the manifest at dir and returns a func
// restoring it byte-for-byte — or removing it when it did not exist, e.g.
// when this command bootstrapped it. Mutating commands wrap their
// follow-ups (directory rename, launcher writes) with it so a failure
// leaves the manifest exactly as it started. A manifest that exists but
// cannot be read is an error up front: treating a read failure as "did not
// exist" would arm the restore to DELETE a file this command never read.
func captureManifestRestore(dir string) (func(), error) {
	manifestFile := filepath.Join(dir, manifest.FileName)
	origBytes, rerr := os.ReadFile(manifestFile)
	if rerr != nil && !errors.Is(rerr, os.ErrNotExist) {
		return nil, fmt.Errorf("cannot read manifest: %w", rerr)
	}
	origExisted := rerr == nil
	return func() {
		var err error
		if origExisted {
			err = restoreFile(manifestFile, origBytes)
		} else {
			err = os.Remove(manifestFile)
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "Warning: could not restore manifest: %v\n", err)
		}
	}, nil
}

// restoreFile puts data at path through a temporary file and a rename, so a
// session reading the file never sees a part of it. The file keeps its mode,
// and a link at path stays: the file it names is replaced.
func restoreFile(path string, data []byte) error {
	if dest, err := filepath.EvalSymlinks(path); err == nil {
		path = dest
	}
	perm := os.FileMode(0o644)
	if info, err := os.Stat(path); err == nil {
		perm = info.Mode().Perm()
	}
	return manifest.WritePrivate(path, data, perm)
}

// launcherOpsAllowed gates EVERY launcher mutation (create, delete, rename)
// on operating against the default playbooks root. A symlink carries no
// root identity, so a launcher can only ever mean "this name in the default
// registry": a --playbooks-dir flag exists just for the current process,
// and an environment override naming a NON-default root cannot be
// distinguished from the documented one-shot assignment — mutating links
// for either would corrupt the default registry's commands. How the default
// root was expressed does not matter: an exported
// CPB_PLAYBOOKS_DIR=$HOME/.claude-playbooks resolves to the same
// registry dispatch will see and is allowed.
func launcherOpsAllowed() bool {
	return samePath(config.ResolvePlaybooksDir(), defaultPlaybooksRoot())
}

// samePath compares canonicalized paths: ~/.claude-playbooks may itself be
// a symlink, and an override naming its physical target addresses the same
// registry dispatch resolves.
func samePath(a, b string) bool {
	return canonPath(a) == canonPath(b)
}

func canonPath(p string) string {
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	if resolved, err := filepath.EvalSymlinks(p); err == nil {
		p = resolved
	}
	return p
}
