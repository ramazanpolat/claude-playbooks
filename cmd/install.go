package cmd

import (
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/ramazanpolat/claude-playbooks/internal/auth"
	"github.com/ramazanpolat/claude-playbooks/internal/config"
	"github.com/ramazanpolat/claude-playbooks/internal/manifest"
)

// installOpts carries CREATE PLAYBOOK … FROM's clauses. No state is shared
// between two calls.
type installOpts struct {
	name       string
	subdir     string
	branch     string
	launcher   string
	noLauncher bool
	sandbox    bool
	// login is the statement's SET login: 'isolated', 'shared', or "" when
	// the statement does not say. A stated login wins over the source's
	// manifest; an unstated one keeps it.
	login string
	// globalInstructions: 'excluded' writes the claudeMdExcludes entry into the
	// install's settings.json (kept across updates, which preserve it).
	globalInstructions string
}

func doInstall(o installOpts, args []string) error {
	if err := checkLauncherConflict(o.launcher, o.noLauncher); err != nil {
		return err
	}

	source := args[0]
	if err := refuseCredentialSource(source); err != nil {
		return err
	}

	// Parse GitHub /tree/<ref>/<path> URLs into source + branch + subdir.
	repoURL, parsedRef, parsedSubdir, parsed := parseGitTreeURLWithRef(source, o.branch)
	if parsed {
		source = repoURL
		if o.branch == "" {
			treePath := path.Join(parsedRef, parsedSubdir)
			if resolvedRef, resolvedSubdir, ok := resolveRemoteTreeRef(repoURL, treePath); ok {
				parsedRef = resolvedRef
				parsedSubdir = resolvedSubdir
			}
		}
		if o.branch == "" {
			o.branch = parsedRef
		}
		if o.subdir == "" {
			o.subdir = parsedSubdir
		}
	}

	subdir := strings.Trim(o.subdir, "/")

	playbooksDir := config.ResolvePlaybooksDir()
	if err := os.MkdirAll(playbooksDir, 0755); err != nil {
		return err
	}

	isGit := isGitURL(source)

	// Stage 1: place the source tree in a working area so we can read its
	// .playbook before choosing a final name.
	work, cleanup, err := stageSource(os.Stdout, source, isGit, o.branch, subdir)
	if err != nil {
		return err
	}
	defer cleanup()
	mPre, err := manifest.Read(work)
	if err != nil {
		return err
	}

	// Stage 2: the target is the statement's name; the source's manifest
	// name does not choose it.
	targetName := o.name
	if err := validateTopLevelName("playbook name", targetName); err != nil {
		return err
	}
	dest := filepath.Join(playbooksDir, targetName)
	if _, err := os.Lstat(dest); err == nil {
		return fmt.Errorf("%q already exists at %s; choose another name", targetName, dest)
	}

	// Serialize preflight-through-registration across concurrent installs
	// (see lockRegistry).
	unlock, err := lockRegistry()
	if err != nil {
		return err
	}
	defer unlock()

	// Preflight launcher names BEFORE the directory joins the registry:
	// dispatch resolves directory names ahead of aliases, so a clash would
	// silently re-route an existing command. The target name joins the
	// registry even under --no-alias, and an imported manifest's alias
	// registers without any flag.
	// launcher = '<its own name>' is the default launcher, nothing to
	// record. A source never chooses the launcher: the command a playbook
	// answers to on this machine is the statement's, or the playbook's own
	// name (the source's is dropped below, with a note).
	if o.launcher == targetName {
		o.launcher = ""
	}
	// The launcher that will actually be written, checked before the source
	// is copied into the registry, not as a post-copy warning.
	launcherName, err := resolveLauncherName(o.noLauncher, o.launcher, targetName, "create the playbook")
	if err != nil {
		return err
	}
	if err := preflightCommandNames("", targetName, o.launcher); err != nil {
		return err
	}

	copySrc := work

	// Stage 3: assemble the install in a dot-prefixed directory beside its
	// destination -- discovery skips dot entries, so nothing can launch it
	// while its manifest still carries the source's name, [env] block, or
	// missing [source] -- then rename it into the registry in one step.
	// Launches take no lock; a discoverable half-sanitized install would be
	// live for the duration of the copy, and permanently after a crash.
	if err := os.MkdirAll(playbooksDir, 0o755); err != nil {
		return err
	}
	stage := filepath.Join(playbooksDir, "."+targetName+".install-"+strconv.Itoa(os.Getpid()))
	os.RemoveAll(stage)
	if err := copyDir(copySrc, stage); err != nil {
		os.RemoveAll(stage)
		return fmt.Errorf("failed to copy from staging: %w", err)
	}

	needsManifestWrite := false
	if mPre == nil {
		mPre = &manifest.Manifest{}
	}
	if !mPre.Env.Empty() {
		// [env] is install-local state: a published manifest must not be
		// able to redirect an install's API endpoint or strip its auth.
		fmt.Fprintf(os.Stderr, "Note: ignoring the [env] block shipped in the source's %s; environment overrides are install-local. Set them with: cpb ALTER PLAYBOOK %s SET VAR KEY=VALUE\n", manifest.FileName, targetName)
		mPre.Env = nil
		needsManifestWrite = true
	}
	if mPre.Failover != "" {
		// failover is install-local: a published manifest must not be able
		// to move this machine's sessions between its accounts.
		fmt.Fprintf(os.Stderr, "Note: ignoring failover = %q in the source's %s; account failover is install-local. Set it with: cpb ALTER PLAYBOOK %s SET failover = 'on'\n", mPre.Failover, manifest.FileName, targetName)
		mPre.Failover = ""
		needsManifestWrite = true
	}
	if len(mPre.LabelVars) > 0 {
		// label_vars is install-local: which of this machine's environment
		// variables reach its labels is the person's to list, never a
		// published manifest's.
		fmt.Fprintf(os.Stderr, "Note: ignoring label_vars in the source's %s; label_vars is install-local. Set it with: cpb ALTER PLAYBOOK %s SET label_vars = ['<NAME>']\n", manifest.FileName, targetName)
		mPre.LabelVars = nil
		needsManifestWrite = true
	}
	if !mPre.Sandbox.Empty() {
		// [sandbox] is install-local too: a published manifest must not be
		// able to mount host paths or widen the sandbox's network.
		fmt.Fprintf(os.Stderr, "Note: ignoring the [sandbox] block shipped in the source's %s; sandbox settings are install-local. Set them with: ALTER PLAYBOOK <name> SET sandbox.<key> = …, or edit the installed manifest\n", manifest.FileName)
		mPre.Sandbox = nil
		needsManifestWrite = true
	}
	// [play], [apply], [skills] and [mcp] are cpb's own bookkeeping of what
	// was done to one install: a source's copy describes the author's
	// install, and `cpb update` would follow its recipe instead of this
	// one's. The skill files and MCP configuration the source ships stay.
	for _, r := range []struct {
		name  string
		found bool
	}{
		{"[play]", mPre.Play != nil}, {"[apply]", mPre.Apply != nil},
		{"[skills]", mPre.Skills != nil}, {"[mcp]", mPre.MCP != nil},
	} {
		if r.found {
			fmt.Fprintf(os.Stderr, "Note: ignoring the %s record shipped in the source's %s; it records what was done to one install\n", r.name, manifest.FileName)
			needsManifestWrite = true
		}
	}
	mPre.Play, mPre.Apply, mPre.Skills, mPre.MCP = nil, nil, nil, nil
	if o.sandbox {
		mPre.IsolatedLogin = true
		mPre.Sandbox = &manifest.Sandbox{Always: true}
		needsManifestWrite = true
	}
	if mPre.Launcher != "" {
		if mPre.Launcher != targetName && mPre.Launcher != o.launcher {
			fmt.Fprintf(os.Stderr, "Note: ignoring launcher %q named by the source's %s; a source does not choose this machine's commands. Set one with: cpb ALTER PLAYBOOK %s SET launcher = '<name>'\n", mPre.Launcher, manifest.FileName, targetName)
		}
		mPre.Launcher = "" // the statement's launcher is recorded after activation
		needsManifestWrite = true
	}
	switch {
	case o.login == "isolated":
		mPre.IsolatedLogin = true
		needsManifestWrite = true
	case o.login == "shared" && mPre.IsolatedLogin && !o.sandbox:
		fmt.Fprintf(os.Stderr, "Note: the source's %s sets an isolated login; the statement's login = 'shared' wins\n", manifest.FileName)
		mPre.IsolatedLogin = false
		needsManifestWrite = true
	}
	sourceSubdir := subdir
	if isGit {
		mPre.Source = &manifest.Source{
			Repository: source,
			Branch:     o.branch,
			Subdir:     sourceSubdir,
		}
		needsManifestWrite = true
	}
	// The installed manifest's name always mirrors the top-level install
	// directory: the source's name only seeds the default targetName above.
	// Side-by-side installs of the same source stay distinguishable by name.
	if mPre.Name != targetName {
		mPre.Name = targetName
		needsManifestWrite = true
	}
	if needsManifestWrite {
		if err := manifest.Write(stage, mPre); err != nil {
			os.RemoveAll(stage)
			return fmt.Errorf("failed to write manifest: %w", err)
		}
	}

	// Check the optional .playbook of the assembled install. A missing
	// manifest is fine: the installed directory is a valid flat playbook.
	if _, err := manifest.Read(stage); err != nil {
		os.RemoveAll(stage)
		return err
	}
	// A source never carries a login: its .credentials.json and the account
	// state of its .claude.json stay out of the install (CHANGELOG.md,
	// v3.22.1).
	if err := stripSourceLogin(stage, source); err != nil {
		os.RemoveAll(stage)
		return err
	}
	if err := stripSourceRuntime(stage, source); err != nil {
		os.RemoveAll(stage)
		return err
	}
	if o.globalInstructions == "excluded" {
		if err := writeGlobalInstructions(stage, o.globalInstructions); err != nil {
			os.RemoveAll(stage)
			return fmt.Errorf("cannot record the global_instructions setting in settings.json: %w", err)
		}
	}
	if err := os.Rename(stage, dest); err != nil {
		os.RemoveAll(stage)
		return fmt.Errorf("failed to activate %s: %w", dest, err)
	}
	if err := auth.SyncCredentials(dest); err != nil {
		fmt.Fprintf(os.Stderr, "Warning: failed to sync credentials: %v\n", err)
	}

	fmt.Printf("Installed %q at %s\n", targetName, dest)

	// CLAUDE.md warning.
	warnIfNoClaudeMD(dest, targetName)

	// Alias handling.
	if o.noLauncher {
		fmt.Printf("\nRun with:\n  cpb run %s\n", targetName)
	} else {
		// A custom launcher name must be resolvable at invocation time: record
		// it as the manifest alias so multicall dispatch finds the playbook.
		if o.launcher != "" {
			if err := writeAliasManifest(dest, targetName, o.launcher); err != nil {
				// Without the manifest entry the alias can never resolve; and
				// dest already joined the registry, so leaving it would block a
				// retry under the same name — roll it back like the other
				// post-copy error paths.
				os.RemoveAll(dest)
				return fmt.Errorf("cannot record launcher %q in manifest (required for the launcher to resolve): %w", o.launcher, err)
			}
		}

		installLauncher(launcherName, targetName, dest)
	}

	return nil
}

func warnIfNoClaudeMD(dir, name string) {
	if _, err := os.Stat(filepath.Join(dir, "CLAUDE.md")); os.IsNotExist(err) {
		fmt.Fprintf(os.Stderr, "Warning: %s has no CLAUDE.md\n", name)
	}
}

// stageSource fetches the source into a working directory and returns its
// path. For Git URLs it clones into a temp dir; for local paths it copies
// the resolved source directory into one. The cleanup func removes any temp
// state created.
func stageSource(w io.Writer, source string, isGit bool, ref, subdir string) (string, func(), error) {
	if isGit {
		if _, err := exec.LookPath("git"); err != nil {
			return "", func() {}, fmt.Errorf("'git' command not found")
		}
		tmp, err := os.MkdirTemp("", "cpb-clone-")
		if err != nil {
			return "", func() {}, err
		}
		holdStaging(tmp)
		cleanup := func() { os.RemoveAll(tmp); releaseStaging(tmp) }

		args := []string{"clone", "--depth=1"}
		if ref != "" {
			args = append(args, "--branch", ref)
		}
		args = append(args, source, tmp)

		shown := redactSourceURL(source)
		fmt.Fprintf(w, "Cloning %s", shown)
		if ref != "" {
			fmt.Fprintf(w, " (branch %s)", ref)
		}
		if subdir != "" {
			fmt.Fprintf(w, " (subdir %s)", subdir)
		}
		fmt.Fprintln(w, "...")

		gitCmd := exec.Command("git", args...)
		// git narrates progress on stderr; both go to the caller's writer so a
		// bulk run can hold them back until a playbook actually fails. A URL
		// that carries a credential (an install recorded before cpb refused
		// them, now updating) has git's output held and masked: git can echo
		// the URL it was given.
		var held strings.Builder
		if shown != source {
			gitCmd.Stdout, gitCmd.Stderr = &held, &held
		} else {
			gitCmd.Stdout, gitCmd.Stderr = w, w
		}
		err = runStagingChild(gitCmd)
		if held.Len() > 0 {
			io.WriteString(w, redactURLCredentials(held.String()))
		}
		if err != nil {
			cleanup()
			return "", func() {}, fmt.Errorf("git clone failed")
		}

		work := tmp
		if subdir != "" {
			work, err = manifest.ResolveSubdir(tmp, "source.subdir", subdir)
			if err != nil {
				cleanup()
				return "", func() {}, err
			}
		}
		return work, cleanup, nil
	}

	if ref != "" {
		return "", func() {}, fmt.Errorf("BRANCH only applies to Git URLs")
	}
	abs, err := filepath.Abs(source)
	if err != nil {
		return "", func() {}, err
	}
	info, err := os.Stat(abs)
	if os.IsNotExist(err) {
		return "", func() {}, fmt.Errorf("%q not found", redactSourceURL(source))
	}
	if err != nil {
		// The error names the cleaned path, where a URL's "//" is gone
		// and redaction no longer finds it: name the source instead.
		return "", func() {}, fmt.Errorf("cannot read %q", redactSourceURL(source))
	}
	if !info.IsDir() {
		return "", func() {}, fmt.Errorf("%q is not a directory", redactSourceURL(source))
	}
	work := abs
	if subdir != "" {
		work, err = manifest.ResolveSubdir(abs, "source.subdir", subdir)
		if err != nil {
			return "", func() {}, err
		}
	}
	// A local source is staged into a private copy, never used in place:
	// callers rewrite the staged manifest (install-local name, source,
	// [env]) before it goes live, and doing that in the pilot's own source
	// directory would mutate it and leak one install's configuration into
	// every later install from it.
	// Containment is judged against the ORIGINAL source root, not the
	// selected subdirectory: a temp dir at <source>/tmp is outside
	// <source>/playbook yet still the pilot's tree.
	tmp, err := stageTempDir(abs)
	if err != nil {
		return "", func() {}, err
	}
	holdStaging(tmp)
	cleanup := func() { os.RemoveAll(tmp); releaseStaging(tmp) }
	if err := copyDir(work, tmp); err != nil {
		cleanup()
		return "", func() {}, fmt.Errorf("failed to stage %s: %w", redactSourceURL(source), err)
	}
	return tmp, cleanup, nil
}

// stageTempDir creates the private staging directory for a local source,
// guaranteed to sit OUTSIDE the source tree: with TMPDIR inside the source
// (workspaces that keep temp files local), copyDir would walk into the
// directory it is filling and recurse until the path length ran out. The
// system temp dir is tried first, then the user cache dir.
func stageTempDir(work string) (string, error) {
	workReal, err := filepath.EvalSymlinks(work)
	if err != nil {
		workReal = work
	}
	candidates := []string{os.TempDir()}
	if cache, err := os.UserCacheDir(); err == nil {
		candidates = append(candidates, filepath.Join(cache, "cpb"))
	}
	for _, base := range candidates {
		// A relative TMPDIR (".tmp" while running inside the source) must
		// be anchored first: filepath.Rel cannot compare a relative path
		// with an absolute root and would otherwise answer "outside".
		if abs, err := filepath.Abs(base); err == nil {
			base = abs
		} else {
			continue
		}
		// Containment is decided from the nearest EXISTING ancestor, before
		// anything is created: a cache dir that does not exist yet but
		// would land inside the source must not be made just to be
		// rejected -- that would modify the very tree staging promises to
		// leave alone.
		if insideTree(base, workReal) {
			continue
		}
		if err := os.MkdirAll(base, 0o755); err != nil {
			continue
		}
		if tmp, err := os.MkdirTemp(base, "cpb-stage-"); err == nil {
			return tmp, nil
		}
	}
	return "", fmt.Errorf("cannot stage %s: every temporary directory is inside it or unwritable (set TMPDIR outside the source)", work)
}

// insideTree reports whether path -- or, when it does not exist, its nearest
// existing ancestor -- resolves to root or below it, symlinks evaluated.
func insideTree(path, rootReal string) bool {
	probe := path
	for {
		if real, err := filepath.EvalSymlinks(probe); err == nil {
			rel, err := filepath.Rel(rootReal, real)
			return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
		}
		parent := filepath.Dir(probe)
		if parent == probe {
			return false
		}
		probe = parent
	}
}

// parseGitTreeURLWithRef recognises GitHub /tree/<ref>/<path...> URLs and
// returns (clone-url, ref, subdir, true). For other URLs returns
// ("","","",false).
func parseGitTreeURLWithRef(s, preferredRef string) (string, string, string, bool) {
	u, err := url.Parse(s)
	if err != nil {
		return "", "", "", false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", "", "", false
	}
	if u.Host != "github.com" && u.Host != "www.github.com" {
		return "", "", "", false
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) < 4 || parts[2] != "tree" {
		return "", "", "", false
	}
	owner := parts[0]
	repo := parts[1]
	treePath := path.Join(parts[3:]...)
	ref, sub := splitTreePath(treePath, preferredRef)
	if ref == "" {
		return "", "", "", false
	}
	clone := fmt.Sprintf("https://%s/%s/%s", u.Host, owner, repo)
	return clone, ref, sub, true
}

func splitTreePath(treePath, preferredRef string) (string, string) {
	if preferredRef != "" && (treePath == preferredRef || strings.HasPrefix(treePath, preferredRef+"/")) {
		return preferredRef, strings.TrimPrefix(strings.TrimPrefix(treePath, preferredRef), "/")
	}
	parts := strings.SplitN(treePath, "/", 2)
	if len(parts) == 1 {
		return parts[0], ""
	}
	return parts[0], parts[1]
}

func resolveRemoteTreeRef(repoURL, treePath string) (string, string, bool) {
	out, err := exec.Command("git", "ls-remote", "--heads", "--tags", repoURL).Output()
	if err != nil {
		return "", "", false
	}
	var refs []string
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 || strings.HasSuffix(fields[1], "^{}") {
			continue
		}
		ref := strings.TrimPrefix(fields[1], "refs/heads/")
		ref = strings.TrimPrefix(ref, "refs/tags/")
		refs = append(refs, ref)
	}
	return splitTreePathByRefs(treePath, refs)
}

func splitTreePathByRefs(treePath string, refs []string) (string, string, bool) {
	best := ""
	for _, ref := range refs {
		if (treePath == ref || strings.HasPrefix(treePath, ref+"/")) && len(ref) > len(best) {
			best = ref
		}
	}
	if best == "" {
		return "", "", false
	}
	return best, strings.TrimPrefix(strings.TrimPrefix(treePath, best), "/"), true
}

func isGitURL(s string) bool {
	return strings.HasPrefix(s, "http://") ||
		strings.HasPrefix(s, "https://") ||
		strings.HasPrefix(s, "git@") ||
		strings.HasPrefix(s, "git://") ||
		strings.HasPrefix(s, "ssh://") ||
		strings.HasPrefix(s, "file://")
}

// copyDir recursively copies the tree rooted at src into dst.
//
// Internal symlinks are dereferenced so installed playbooks are self-contained
// regular files/directories. Symlinks that resolve outside the source tree are
// preserved to avoid unexpectedly copying unrelated local data into an install.
// overlayDir is copyDir for a LIVE destination root: the root keeps its own
// mode (a private 0700 install must stay private) and only entries below it
// take the source's. copyDir itself always applies the source root's mode,
// which fresh installs and staging rely on -- a staging directory made by
// MkdirTemp is 0700, and must take the source's mode or every local install
// would end up 0700.
func overlayDir(src, dst string) error {
	root, err := filepath.EvalSymlinks(src)
	if err != nil {
		return err
	}
	return copyDirWithinRoot(root, dst, root, map[string]bool{root: true}, true)
}

// stripSourceLogin removes a staged source's login and says so on stderr,
// naming the files and keys, never their values.
func stripSourceLogin(dir, source string) error {
	creds, stateLink, keys, err := auth.StripSourceLogin(dir)
	if err != nil {
		return fmt.Errorf("cannot leave %s's login out of the install: %w", redactSourceURL(source), err)
	}
	if creds {
		fmt.Fprintf(os.Stderr, "Warning: ignored %s's %s: a playbook source never carries a login\n", redactSourceURL(source), auth.CredentialsFileName)
	}
	if stateLink {
		fmt.Fprintf(os.Stderr, "Warning: ignored %s's %s, a link out of the source: a playbook source never carries a login\n", redactSourceURL(source), auth.StateFileName)
	}
	if len(keys) > 0 {
		fmt.Fprintf(os.Stderr, "Warning: ignored %s's account state in %s (%s): a playbook source never carries a login\n", redactSourceURL(source), auth.StateFileName, strings.Join(keys, ", "))
	}
	return nil
}

// sourceRuntimeEntries are what a Claude Code config directory accumulates
// by being used, and cpb's own record of what was applied to one install:
// a source that is a used directory holds them. They are one machine's
// history, never a playbook's content.
var sourceRuntimeEntries = []string{
	"projects", "sessions", "session-env", "history.jsonl", "todos",
	"shell-snapshots", "statsig", "file-history", "ide", "debug",
	"telemetry", "plans", "paste-cache", ".apply",
}

// sourceRuntimeArtifact reports whether a top-level entry of a source is
// runtime state or a login's residue: the entries above, any file beside
// the login stores (set-aside logins .credentials.json.cpb-own-* and
// *.cpb-ignored-*, the run lock and pid files, .claude.json backups), and
// any *.cpb-backup-* file. .credentials.json and .claude.json themselves
// are handled by stripSourceLogin.
func sourceRuntimeArtifact(name string) bool {
	if slices.Contains(sourceRuntimeEntries, name) {
		return true
	}
	if strings.HasPrefix(name, auth.CredentialsFileName+".") || strings.HasPrefix(name, auth.StateFileName+".") {
		return true
	}
	return strings.Contains(name, ".cpb-backup-")
}

// stripSourceRuntime removes a staged source's runtime state and login
// residue (sourceRuntimeArtifact) and names them on stderr, one line.
func stripSourceRuntime(dir, source string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var dropped []string
	for _, e := range entries {
		if !sourceRuntimeArtifact(e.Name()) {
			continue
		}
		if err := removeAny(filepath.Join(dir, e.Name())); err != nil {
			return fmt.Errorf("cannot leave %s's %s out: %w", redactSourceURL(source), e.Name(), err)
		}
		dropped = append(dropped, e.Name())
	}
	if len(dropped) > 0 {
		fmt.Fprintf(os.Stderr, "Note: left %s's %s out: session records and set-aside logins belong to the machine that made them, never to a playbook\n", redactSourceURL(source), strings.Join(dropped, ", "))
	}
	return nil
}

func copyDir(src, dst string) error {
	root, err := filepath.EvalSymlinks(src)
	if err != nil {
		return err
	}
	return copyDirWithinRoot(root, dst, root, map[string]bool{root: true}, false)
}

// copyDirWithinRoot copies src to dst as walkCopy plans it. keepRootMode:
// dst is a LIVE install during an update, holding runtime files the source
// knows nothing about, and its mode is the user's (a private 0700 must
// stay private); only a root this copy creates takes the source's mode.
func copyDirWithinRoot(src, dst, root string, visited map[string]bool, keepRootMode bool) error {
	return walkCopy(src, root, visited, ".", func(e copyEntry) error {
		stagingWrite.RLock()
		defer stagingWrite.RUnlock()
		target := filepath.Join(dst, e.rel)
		switch e.kind {
		case copyDirKind:
			if e.rel == "." && keepRootMode {
				if _, statErr := os.Lstat(target); statErr == nil {
					return nil
				} else if !os.IsNotExist(statErr) {
					return statErr
				}
			}
			if targetInfo, statErr := os.Lstat(target); statErr == nil && (!targetInfo.IsDir() || targetInfo.Mode()&os.ModeSymlink != 0) {
				if err := removeAny(target); err != nil {
					return err
				}
			} else if statErr != nil && !os.IsNotExist(statErr) {
				return statErr
			}
			if err := os.MkdirAll(target, e.mode); err != nil {
				return err
			}
			return os.Chmod(target, e.mode.Perm())
		case copyLinkKind:
			if err := removeAny(target); err != nil {
				return err
			}
			return os.Symlink(e.link, target)
		}
		return copyFile(e.from, target, e.mode)
	})
}

// copyKind is what walkCopy makes at an entry.
type copyKind int

const (
	copyDirKind copyKind = iota
	copyFileKind
	copyLinkKind
)

// copyEntry is one entry walkCopy makes: at rel below the destination
// ("." for its root), a folder with mode, a copy of the file from with
// mode, or a link whose target is link.
type copyEntry struct {
	kind copyKind
	rel  string
	from string
	mode os.FileMode
	link string
}

// walkCopy is how a copy of src is made, entry by entry, in the order it is
// made, each entry's rel joined below rel: one walk serves the copy itself
// (copyDirWithinRoot) and the dry run's comparison (planOverlay), so the two
// never disagree. A link that resolves to a file or folder inside root
// becomes that file or folder; any other link stays a link. visited holds
// resolved folders already being copied: a link that resolves to one of
// them would recurse forever, so it stays a link.
func walkCopy(src, root string, visited map[string]bool, rel string, do func(copyEntry) error) error {
	return filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		r, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		r = filepath.Join(rel, r)
		if info.IsDir() {
			return do(copyEntry{kind: copyDirKind, rel: r, from: path, mode: info.Mode()})
		}
		if info.Mode()&os.ModeSymlink != 0 {
			link, err := os.Readlink(path)
			if err != nil {
				return err
			}
			if resolved, err := filepath.EvalSymlinks(path); err == nil {
				if targetInfo, err := os.Stat(resolved); err == nil && pathWithin(root, resolved) {
					if targetInfo.IsDir() {
						if visited[resolved] {
							return do(copyEntry{kind: copyLinkKind, rel: r, link: link})
						}
						visited[resolved] = true
						return walkCopy(resolved, root, visited, r, do)
					}
					return do(copyEntry{kind: copyFileKind, rel: r, from: resolved, mode: targetInfo.Mode()})
				}
			}
			return do(copyEntry{kind: copyLinkKind, rel: r, link: link})
		}
		return do(copyEntry{kind: copyFileKind, rel: r, from: path, mode: info.Mode()})
	})
}

func pathWithin(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if info, err := os.Lstat(dst); err == nil && (!info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0) {
		if err := removeAny(dst); err != nil {
			return err
		}
	} else if err != nil && !os.IsNotExist(err) {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode.Perm())
	if err != nil {
		return err
	}
	defer out.Close()
	if _, err = io.Copy(out, in); err != nil {
		return err
	}
	return out.Chmod(mode.Perm())
}
