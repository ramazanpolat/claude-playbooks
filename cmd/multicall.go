package cmd

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/ramazanpolat/claude-playbooks/internal/config"
	"github.com/ramazanpolat/claude-playbooks/internal/launcher"
	"github.com/ramazanpolat/claude-playbooks/internal/playbook"
)

// multicallPlaybook resolves argv[0] against the live playbook registry.
// When the binary is invoked through a launcher symlink, the link's name is
// a playbook name or manifest alias; the CLI's own names never dispatch.
// A playbook whose manifest cannot be read is contained: every other
// launcher still resolves. Its own name is its read error, and a name no
// readable playbook claims, while some cannot be read, is an error naming
// them rather than a stale launcher: the owner may be one of them.
func multicallPlaybook() (string, bool, error) {
	base := filepath.Base(os.Args[0])
	if launcher.ReservedNames[base] {
		return "", false, nil
	}
	root := config.ResolvePlaybooksDir()
	pbs, bad, err := playbook.Scan(root)
	if err != nil {
		return "", false, fmt.Errorf("cannot resolve %q: reading the playbook registry failed: %w", base, err)
	}
	for _, u := range bad {
		if u.Name == base {
			return "", false, fmt.Errorf("cannot run %q: %w", base, u.Err)
		}
	}
	// A directory name resolves first, so no manifest can take one over.
	for _, pb := range pbs {
		if pb.Name == base {
			return pb.Name, true, nil
		}
	}
	for _, pb := range pbs {
		if pb.Manifest != nil && pb.Manifest.Launcher == base {
			return pb.Name, true, nil
		}
	}
	if len(bad) > 0 {
		return "", false, fmt.Errorf("cannot resolve %q: no readable playbook claims it, and these cannot be read: %w", base, &playbook.UnreadableError{List: bad})
	}
	return "", false, nil
}

// launcherNamesFor returns the launcher names that may address a playbook:
// its directory name and, when set, its manifest alias.
func launcherNamesFor(pb *playbook.Playbook) []string {
	names := []string{pb.Name}
	if pb.Manifest != nil && pb.Manifest.Launcher != "" && pb.Manifest.Launcher != pb.Name {
		names = append(names, pb.Manifest.Launcher)
	}
	return names
}

// commandNameOwner reports which other playbook (by name or alias) already
// claims cmdName, if any. Launcher symlinks carry no ownership of their own
// — the registry is the single source of truth — so collisions are checked
// here rather than parsed out of files. It reads every manifest: one that
// cannot be read may claim the name, so the check is refused, naming it.
func commandNameOwner(cmdName, exceptName string) (*playbook.Playbook, error) {
	pbs, err := playbook.Discover(config.ResolvePlaybooksDir())
	if err != nil {
		return nil, err
	}
	return nameOwnerAmong(pbs, cmdName, exceptName), nil
}

// readableNameOwner is commandNameOwner over the playbooks whose manifests
// read. It decides the fate of a launcher being given up (DROP): another
// claim on that name in a manifest that cannot be read could only come from
// a hand edit, which is not guarded against.
func readableNameOwner(cmdName, exceptName string) (*playbook.Playbook, error) {
	pbs, _, err := playbook.Scan(config.ResolvePlaybooksDir())
	if err != nil {
		return nil, err
	}
	return nameOwnerAmong(pbs, cmdName, exceptName), nil
}

func nameOwnerAmong(pbs []*playbook.Playbook, cmdName, exceptName string) *playbook.Playbook {
	for _, pb := range pbs {
		if pb.Name == exceptName {
			continue
		}
		for _, n := range launcherNamesFor(pb) {
			if n == cmdName {
				return pb
			}
		}
	}
	return nil
}

// preflightCommandNames errors when any candidate name already addresses
// another playbook. Callers run this BEFORE registering a playbook: once the
// directory exists it joins the registry, and since dispatch resolves
// directory names ahead of aliases, a clashing registration would silently
// re-route an existing command.
func preflightCommandNames(exceptName string, names ...string) error {
	for _, n := range names {
		if n == "" {
			continue
		}
		owner, err := commandNameOwner(n, exceptName)
		if err != nil {
			// Dispatch relies on the same discovery call: registering a
			// name it cannot verify would advertise a command that cannot
			// resolve.
			return fmt.Errorf("cannot check launcher name %q against every playbook: %w", n, err)
		}
		if owner != nil {
			return fmt.Errorf("launcher name %q already addresses playbook %q. Pick another name", n, owner.Name)
		}
	}
	return nil
}

// invokedViaLauncher reports whether this process was started through a
// launcher symlink (argv[0] reaches a symlink resolving to this binary).
// Needed to fail loudly on STALE launchers: a link whose playbook no longer
// exists must not fall through to the CLI overview and exit 0 — scripts
// would mistake that for a successful playbook run.
func invokedViaLauncher() bool {
	argv0 := os.Args[0]
	var path string
	if strings.ContainsRune(argv0, os.PathSeparator) {
		path = argv0
	} else if lp, err := exec.LookPath(argv0); err == nil {
		path = lp
	} else {
		return false
	}
	info, err := os.Lstat(path)
	if err != nil || info.Mode()&os.ModeSymlink == 0 {
		return false
	}
	bin, err := launcher.BinPath()
	if err != nil {
		return false
	}
	resolved, err := filepath.EvalSymlinks(path)
	return err == nil && resolved == bin
}

// lockRegistry takes an exclusive advisory lock serializing
// preflight-through-registration across concurrent processes: without it,
// two creates can both pass the ownership check before either playbook is
// visible and register duplicate owners for one launcher name. The lock is
// machine-user-global and lives OUTSIDE every registry root (user cache
// dir, tmp as fallback): commands under different --playbooks-dir roots
// contend for shared resources (a linked target's external manifest, the
// launcher directory), so per-root locks would not exclude each other —
// and a lock inside any root would mutate registries the command was told
// to stay away from, or fail when that root is read-only. flock releases
// automatically when the process dies, so a crashed holder never wedges
// the registry.
// registryLockPath is the machine-user-global lock file lockRegistry flocks.
func registryLockPath() string {
	if cache, cerr := os.UserCacheDir(); cerr == nil {
		dir := filepath.Join(cache, "cpb")
		if merr := os.MkdirAll(dir, 0o755); merr == nil {
			return filepath.Join(dir, "registry.lock")
		}
	}
	return filepath.Join(os.TempDir(), fmt.Sprintf("cpb-registry-%d.lock", os.Getuid()))
}

func lockRegistry() (unlock func(), err error) {
	f, err := os.OpenFile(registryLockPath(), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}
	err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		fmt.Fprintln(os.Stderr, "Waiting for another cpb to finish.")
		err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX)
	}
	if err != nil {
		f.Close()
		return nil, fmt.Errorf("cannot lock registry: %w", err)
	}
	return func() {
		syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		f.Close()
	}, nil
}

// scanGlobalFlags removes the root command's two global flags,
// --playbooks-dir and --launcher-dir (both the `--flag X` and `--flag=X`
// forms), from args and returns the remaining arguments plus each flag's
// last value ("" when absent). run and start parse no flags of their own
// through cobra, so they keep the global ones out of what they read as the
// name or path and out of what they pass on to `claude`. A valueless
// trailing flag is an error, as it would be for cobra. A bare `--` ends the
// scan: everything after it is forwarded verbatim, never intercepted.
func scanGlobalFlags(args []string) (rest []string, playbooksDir, launcherDir string, err error) {
	dirs := map[string]*string{"--playbooks-dir": &playbooksDir, "--launcher-dir": &launcherDir}
	for i := 0; i < len(args); i++ {
		if args[i] == "--" {
			return append(rest, args[i:]...), playbooksDir, launcherDir, nil
		}
		flag, value, inline := strings.Cut(args[i], "=")
		dst, ok := dirs[flag]
		if !ok {
			rest = append(rest, args[i])
			continue
		}
		if !inline {
			if i+1 >= len(args) {
				return nil, "", "", fmt.Errorf("flag needs an argument: %s", flag)
			}
			i++
			value = args[i]
		}
		*dst = value
	}
	return rest, playbooksDir, launcherDir, nil
}

// takeGlobalFlags scans like scanGlobalFlags and applies the values to this
// process (last value wins, empty ignored), so run and start resolve the
// same registry multicall dispatch did.
func takeGlobalFlags(args []string) ([]string, error) {
	rest, playbooksDir, launcherDir, err := scanGlobalFlags(args)
	if err != nil {
		return nil, err
	}
	if playbooksDir != "" {
		config.PlaybooksDir = playbooksDir
	}
	if launcherDir != "" {
		config.LauncherDir = launcherDir
	}
	return rest, nil
}

// restRequestsHelp reports whether the remaining args ask for the command's
// own help: --help BEFORE the playbook name (or start's path) prints the
// command's usage; after it, the flag belongs to claude or the playbook's
// update script.
func restRequestsHelp(rest []string) bool {
	return len(rest) > 0 && (rest[0] == "--help" || rest[0] == "-h")
}

// applyRegistryOverrides pre-scans forwarded arguments for the registry
// flags `run` supports and applies them to the process config, so multicall
// resolution and the subsequent run agree on the registry.
func applyRegistryOverrides(args []string) {
	// The scan error is ignored here on purpose: dispatch only needs the
	// value when present, and the command's own authoritative scan reports
	// the malformed form.
	if _, dir, _, _ := scanGlobalFlags(args); dir != "" {
		config.PlaybooksDir = dir
	}
}
