package auth

import (
	"maps"
	"os"
	"path/filepath"
	"strings"

	"github.com/ramazanpolat/claude-playbooks/internal/config"
	"github.com/ramazanpolat/claude-playbooks/internal/envset"
	"github.com/ramazanpolat/claude-playbooks/internal/manifest"
)

// OAuthTokenEnv is the environment variable Claude Code reads for a long-lived
// OAuth token (produced by `claude setup-token`). When set, it takes precedence
// over stored subscription credentials, so no per-config-dir refresh/rotation
// happens and no interactive /login is triggered.
const OAuthTokenEnv = "CLAUDE_CODE_OAUTH_TOKEN"

// oauthTokenFileEnv lets callers/tests override the token file location.
const oauthTokenFileEnv = "CPB_OAUTH_TOKEN_FILE"

// OAuthTokenFile returns the path of the long-lived OAuth token file.
// Default: $HOME/.config/claude-code/oauth-token. Overridable via
// CPB_OAUTH_TOKEN_FILE (primarily for tests).
func OAuthTokenFile() string {
	touch(TouchTokenFile)
	if p := os.Getenv(oauthTokenFileEnv); p != "" {
		return p
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".config", "claude-code", "oauth-token")
}

// TokenActive reports whether the machine's long-lived OAuth token governs
// authentication for child claude processes: a non-empty token file. Then
// inject is the token to add to the child environment and active is true.
// A token exported in this process's environment never counts (v4.2.0): it
// is an account's variable, which every launch removes, so only the file
// and an account supply one.
//
// When no token is available, inject is "" and active is false.
func TokenActive() (inject string, active bool) {
	f := OAuthTokenFile()
	if f == "" {
		return "", false
	}
	data, err := os.ReadFile(f)
	if err != nil {
		return "", false
	}
	tok := strings.TrimSpace(string(data))
	if tok == "" {
		return "", false
	}
	return tok, true
}

// resolveToken is TokenActive with the install's manifest [env] block applied
// on top. The manifest is the per-install authority over the machine-global
// token file:
//
//   - env.block lists CLAUDE_CODE_OAUTH_TOKEN: the token is inactive here, no
//     matter what the file or the shell says. The launch then takes the
//     stored-credentials path. Stripping the variable alone would be the
//     worst of both worlds -- the quarantine would still wipe the stored
//     grant and nothing would authenticate the child.
//   - env.set supplies CLAUDE_CODE_OAUTH_TOKEN: that value is the token for
//     this install, injected in place of the file's. An empty value counts as
//     inactive, matching the file rule.
//   - env.refs supplies it: the token is active and nothing is injected here;
//     the secret helper sets it when it execs claude (cmd/secret.go), so cpb
//     never holds the value.
//   - otherwise TokenActive decides.
func resolveToken(menv *manifest.Env) (inject string, active bool) {
	if menv.Blocks(OAuthTokenEnv) {
		return "", false
	}
	if tokenRef(menv) {
		return "", true
	}
	if menv != nil {
		if _, ok := menv.Set[OAuthTokenEnv]; ok {
			tok := manifestToken(menv)
			return tok, tok != ""
		}
	}
	return TokenActive()
}

// manifestToken returns the token the flattened block sets, "" when it sets
// none or an empty value.
func manifestToken(menv *manifest.Env) string {
	if menv == nil {
		return ""
	}
	return strings.TrimSpace(menv.Set[OAuthTokenEnv])
}

// tokenRef reports whether the flattened block supplies the token by
// reference (CREATE ENV acct SET CLAUDE_CODE_OAUTH_TOKEN FROM '<ref>'). The
// value is resolved by the secret helper at exec and never reaches cpb.
func tokenRef(menv *manifest.Env) bool {
	return menv != nil && strings.TrimSpace(menv.Refs[OAuthTokenEnv]) != ""
}

// suppliesToken reports whether the block supplies this install's own token,
// by value or by reference: another account as far as the launch is concerned.
func suppliesToken(menv *manifest.Env) bool {
	return manifestToken(menv) != "" || tokenRef(menv)
}

// applyManifestEnv overlays the manifest [env] block on environ: set entries
// replace any inherited value, unset entries are dropped. The token variable
// is excluded from BOTH directions here because resolveToken has already
// folded it into the token decision and PrepareLaunchEnv places it itself.
// A reserved key is never set, and one that cannot be blocked
// (manifest.IsUnblockableEnvKey) is never dropped, whatever put it in the
// block: what the environment holds for it stays (CPB_SECRET_HELPER, the
// person's own), and bindOwnEnv decides the rest.
func applyManifestEnv(environ []string, menv *manifest.Env) []string {
	if menv.Empty() {
		return environ
	}
	keys := make([]string, 0, len(menv.Set)+len(menv.Block))
	for key := range menv.Set {
		if key != OAuthTokenEnv && !manifest.IsReservedEnvKey(key) {
			keys = append(keys, key)
		}
	}
	for _, key := range menv.Block {
		if key != OAuthTokenEnv && !manifest.IsUnblockableEnvKey(key) {
			keys = append(keys, key)
		}
	}
	out := removeEnv(environ, keys...)
	for _, key := range keys {
		if value, ok := menv.Set[key]; ok {
			out = append(out, key+"="+value)
		}
	}
	return out
}

// removeEnv returns a copy of environ with every entry for key dropped.
//
// Dropping is deliberate rather than overriding with an empty value: an empty
// CLAUDE_CODE_OAUTH_TOKEN is not documented to mean "no token", and appending an
// override would rely on exec taking the last duplicate — true on Unix, not a
// guarantee worth depending on. The result never aliases environ's backing
// array, so callers may keep using the original slice.
func removeEnv(environ []string, keys ...string) []string {
	out := make([]string, 0, len(environ))
	for _, kv := range environ {
		drop := false
		for _, key := range keys {
			if strings.HasPrefix(kv, key+"=") {
				drop = true
				break
			}
		}
		if !drop {
			out = append(out, kv)
		}
	}
	return out
}

// PrepareLaunchEnv builds the environment for a child claude process bound to
// configDir and returns it along with a non-fatal sync warning (nil on success).
//
// Authentication isolation is checked FIRST and wins over everything below,
// with one install-local exception: a CLAUDE_CODE_OAUTH_TOKEN the manifest
// itself sets is that playbook's own token and is honoured (see the branch).
// isAuthIsolated is consulted only inside SyncCredentials, so any branch that
// skips that call also silently skips the isolated_login contract — which
// SPEC.md defines as "detach shared credentials and do not copy global
// credentials or account metadata into this playbook". An isolated playbook
// therefore takes the full SyncCredentials path (which detaches), syncs no
// account metadata, and has any inherited token stripped from its environment:
// a token left in place would authenticate the child as the global account,
// defeating the documented different-accounts-concurrently workflow. The plan
// descriptors are stripped for the same reason — they describe the global
// account, and leaking them would tell an isolated playbook's session the plan
// of an account it is deliberately not using.
//
// Otherwise, when a long-lived OAuth token is active, the token supersedes
// stored credentials, so credential-file syncing is SKIPPED — this avoids
// recreating the shared-symlink / refresh-rotation hazards that cause repeated
// /login prompts across config dirs. Non-secret account metadata is still
// synced so a fresh config dir presents as logged in. The token is injected into
// the returned environment when it is not already present, alongside the plan
// descriptors the token path drops (see subscription.go).
//
// Without a token, the full credential sync runs, preserving prior behavior —
// including leaving the plan descriptors alone, since stored credentials carry
// them natively and Claude Code reads them from there.
//
// The manifest's [env] block is the per-install override layer. Whether the
// token is active is decided with it applied (see resolveToken), and its
// set/unset entries are overlaid last, after the auth branches, so a
// declared value is what the child sees regardless of what the shell
// exported. CLAUDE_CONFIG_DIR is bound after that: manifest validation
// refuses it, and the binding here is what makes the refusal unnecessary
// to trust. A manifest that cannot be read is reported through the advisory
// error and treated as having no [env] block; the launch still proceeds --
// except for a profile that cannot be resolved, which callers refuse to
// launch over.
//
// The returned error is advisory: env is always usable, and callers should warn
// (not abort) on a non-nil error, matching the previous SyncCredentials call
// sites.
func PrepareLaunchEnv(configDir string) ([]string, error) {
	return PrepareLaunchEnvWith(configDir, nil)
}

// PrepareLaunchEnvWith is PrepareLaunchEnv with one-off layers applied on top
// of the playbook's own block, in order: the launch flags (--env-set,
// --env, --block, --env-file). Each layer may name profiles, which are
// resolved from the same root as the manifest's. The flattened result drives
// the token decision exactly as the manifest block alone would, so a one-off
// unset of CLAUDE_CODE_OAUTH_TOKEN takes the stored-credentials path for
// this launch only. Nothing is written to disk.
func PrepareLaunchEnvWith(configDir string, layers []*manifest.Env) ([]string, error) {
	return PrepareLaunchEnvFor(configDir, layers, "")
}

// PrepareLaunchEnvFor is PrepareLaunchEnvWith for a launch on an account
// that uses no Claude login (noLoginAccount is its name; "" for an account
// that does): no Claude login may be reachable for the run. The caller has
// refused a shared playbook already (AccountLoginRefusal); an isolated
// playbook's own login is kept aside for the run as for a token run, and on
// macOS a login that arrived since that check refuses the launch.
func PrepareLaunchEnvFor(configDir string, layers []*manifest.Env, noLoginAccount string) ([]string, error) {
	env := os.Environ()
	refuse := func(err error) ([]string, error) {
		// The launch will be refused on this error (see cmd/run.go), so
		// stop HERE, before credential sync or quarantine touches the
		// config dir: a broken profile meant to unset the token must not
		// cost the playbook its stored grant on a launch that never
		// happens. The returned env is still well-formed.
		return bindOwnEnv(env, configDir), err
	}

	// The block is resolved with its profiles flattened in. Any profile
	// resolution failure satisfies errors.Is(err, envset.ErrProfile);
	// callers that launch treat it as fatal (see cmd/run.go), everything
	// else stays advisory.
	menv, merr, perr := effectiveBlock(configDir, layers)
	if perr != nil {
		return refuse(perr)
	}

	if isAuthIsolated(configDir) {
		// The machine-global token and the plan descriptors describe the
		// global account and never apply here, DEFAULTS included. A token
		// the playbook supplies itself is honoured: injected, with the
		// playbook's own login kept out of the run (the adoption hazard of
		// the non-isolated token path): refused on macOS, before anything
		// is changed, and set aside elsewhere (own_login.go).
		own, ownRef, oerr := ownToken(configDir, layers)
		if oerr != nil {
			return refuse(oerr)
		}
		// keepOut: no login of the playbook's own may be reachable for the
		// run, under a token or on an account that uses no login.
		keepOut := own != "" || ownRef || noLoginAccount != ""
		// On macOS a launch on an account that uses no login shadows the
		// playbook's own login instead of setting it aside (ShadowsLogin):
		// nothing moves, and no run holds it.
		// A token run does the same (since v4.3.2): the token outranks the
		// login, which stays where it is.
		shadow := keepOut && ShadowsLogin() && ownLoginWhere(configDir) != ""
		refusal := func() error {
			if noLoginAccount != "" {
				return accountOwnLoginRefusal(configDir, "<playbook>", noLoginAccount)
			}
			return ownLoginRefusal(configDir, "")
		}
		if keepOut {
			if err := refusal(); err != nil {
				return refuse(err)
			}
		} else if err := loginHeldAside(configDir); err != nil {
			// This launch uses the playbook's login, which a live run keeps
			// aside: a /login or a refresh here would put one back under it.
			return refuse(err)
		}
		env = removeEnv(env, OAuthTokenEnv, SubscriptionTypeEnv, RateLimitTierEnv)
		// A login an earlier token run set aside comes back first, unless
		// that run is still live: a killed run's is recovered here.
		restoreErr := restoreOwnLogin(configDir)
		syncErr := firstErr(SyncCredentials(configDir), restoreErr)
		if keepOut {
			// On macOS a login that arrived since the check above (a /login
			// in a session of this playbook) is refused too, never stripped.
			if err := refusal(); err != nil {
				return refuse(err)
			}
			var qErr error
			if !shadow {
				qErr = setAsideForTokenRun(configDir)
			}
			if shadow {
				// Nothing set aside: the placeholder below outranks any login.
			} else if noLoginAccount != "" {
				// On an account that uses no Claude login nothing outranks a
				// login left in place (auth = 'none', a reference the helper
				// fails to set): it would go to the account's address. So the
				// login must be gone, not merely attempted.
				if err := loginLeftReachable(configDir, noLoginAccount, qErr); err != nil {
					return refuse(err)
				}
			} else if syncErr == nil {
				syncErr = qErr
			}
			// By reference, the secret helper sets it when it execs claude.
			if own != "" {
				env = append(env, OAuthTokenEnv+"="+own)
			}
		}
		// A token is a Claude account of its own; an account that uses no
		// login is not, and, logged in nowhere, nothing may keep presenting
		// this directory as one.
		if !keepOut || noLoginAccount != "" {
			if absent, aErr := storeGrantAbsent(StorePath(configDir)); aErr != nil {
				// Cannot tell whether this playbook is logged in: leave its
				// state alone and say so. An unreadable store may hold a login.
				if syncErr == nil {
					syncErr = aErr
				}
			} else if absent && !loginAside(configDir) {
				// Isolated and logged in nowhere: nothing may keep presenting
				// this directory as the global account. See QuarantineAccountState.
				// A login a live token run holds aside is still the playbook's.
				if _, qErr := QuarantineAccountState(configDir); qErr != nil && syncErr == nil {
					syncErr = qErr
				}
			}
		}
		env = applyManifestEnv(env, menv)
		if shadow && noLoginAccount != "" {
			// After the account's layer, which blocks the variable.
			env = append(removeEnv(env, OAuthTokenEnv), OAuthTokenEnv+"="+NoLoginPlaceholder)
		}
		return bindOwnEnv(env, configDir), firstErr(merr, syncErr)
	}

	inject, active := resolveToken(menv)

	var syncErr error
	if active {
		// Order matters: quarantine first, so a launch that fails afterwards
		// still leaves the config dir without the stale grant that would
		// hijack the token. Its error is reported only if metadata sync had
		// none of its own -- both are advisory, and the sync warning is the
		// more actionable of the two. A grant the quarantine would strip is
		// kept first, or the strip waits: see keepStoreGrant.
		qErr := keepStoreGrant(configDir)
		if qErr == nil {
			qErr = QuarantineStoredOAuth(configDir)
		}
		syncErr = SyncAccountMetadata(configDir)
		if syncErr == nil {
			syncErr = qErr
		}
	} else {
		syncErr = SyncCredentials(configDir)
	}

	if inject != "" {
		// Strip first: an inherited entry can exist even though TokenActive
		// chose the file, because `export CLAUDE_CODE_OAUTH_TOKEN=` is present
		// in the environment yet indistinguishable from unset to os.Getenv.
		// Appending alone would leave two entries for the key, and removeEnv's
		// own comment rejects relying on exec preferring the last duplicate.
		env = removeEnv(env, OAuthTokenEnv)
		env = append(env, OAuthTokenEnv+"="+inject)
	} else if !active || tokenRef(menv) {
		// By reference, the helper sets the token at exec: an inherited one
		// must not stand in if it fails. Inactive by manifest decision (unset, or set to empty): an inherited
		// token would otherwise still reach the child and re-arm the very
		// adoption hazard the stored-credentials path exists to avoid.
		env = removeEnv(env, OAuthTokenEnv)
	}
	if active {
		switch {
		case suppliesToken(menv):
			// An OWN token (manifest or profile, a value or a reference) is another account as far
			// as this launch is concerned: the plan descriptors read from
			// the global store describe the wrong account, and an inherited
			// pair does too. The block may set its own via [env.set].
			env = removeEnv(env, SubscriptionTypeEnv, RateLimitTierEnv)
		case inject != "":
			// The machine-global token file: the descriptors in the global
			// store describe the account that minted it. Only the MISSING
			// ones are filled in: a descriptor the shell exported is the
			// pilot's deliberate override (a Team seat needs exactly
			// that) and outranks what is inferred from disk, see
			// appendSubscriptionEnv.
			env = appendSubscriptionEnv(env)
		default:
			// A token inherited from the shell is of unknown provenance:
			// the global store's descriptors may describe another account.
			// Whatever descriptors the shell exported alongside it stay.
		}
	}
	env = applyManifestEnv(env, menv)
	return bindOwnEnv(env, configDir), firstErr(merr, syncErr)
}

// bindOwnEnv is the LAST thing every path does, after the authentication
// branch and after every override layer: the tool's own variables win over all
// of them.
//
// CLAUDE_CONFIG_DIR is bound to the directory this launch decided.
// CPB_CONFIG_DIR is consumed -- the request has been read, and the
// child must not see it, or an agent inside the session running
// `cpb run other-playbook` would have that launch redirected into
// this one's directory: the wrong playbook writing into the wrong state.
//
// Both happen HERE rather than earlier because applyManifestEnv runs above and
// applies manifest, profile and launch-flag entries: a strip before it could
// be undone by a layer that names the variable. Manifest validation also
// refuses both keys (see manifest.ReservedEnvKeys), and doing it again here is
// what makes that refusal unnecessary to trust.
//
// Consuming is an omission while building the child's env array, not a
// mutation with a matching restore: a process environment is copied at spawn,
// is private to that process, and dies with it, so no signal, kill or crash
// can leave it half-done, and the tool cannot alter its parent's environment
// at all.
//
// cpb's secret-store variables (manifest.SecretFileStoreEnv and the
// manifest.SecretStoreEnvPrefix family) go too: they are cpb's own, never
// the launched program's, and a helper gets only what cpb hands it.
func bindOwnEnv(env []string, configDir string) []string {
	env = removeEnv(env, "CLAUDE_CONFIG_DIR", config.ConfigDirOverrideEnv, manifest.SecretFileStoreEnv)
	env = removeEnvPrefix(env, manifest.SecretStoreEnvPrefix)
	return append(env, "CLAUDE_CONFIG_DIR="+configDir)
}

// removeEnvPrefix drops every variable whose name starts with prefix.
func removeEnvPrefix(environ []string, prefix string) []string {
	out := make([]string, 0, len(environ))
	for _, kv := range environ {
		if !strings.HasPrefix(kv, prefix) {
			out = append(out, kv)
		}
	}
	return out
}

// EffectiveBlock is the flattened [env] block a launch of configDir applies:
// the registry default profile, the governing manifest's block with its
// profiles expanded, then the one-off layers in order. The error satisfies
// errors.Is(err, envset.ErrProfile) when a profile cannot be resolved,
// the same condition on which a launch is refused. A manifest that cannot
// be read is not an error here: the launch treats it as declaring nothing.
//
// An isolated playbook's token comes only from what it supplies itself
// (ownToken): a token that only DEFAULTS sets, by value or by reference, is
// left out, as the launch leaves it out. So the secret helper never sets the
// machine layer's token there, and no account check counts it.
func EffectiveBlock(configDir string, layers []*manifest.Env) (*manifest.Env, error) {
	menv, _, perr := effectiveBlock(configDir, layers)
	if perr != nil || menv == nil || !isAuthIsolated(configDir) {
		return menv, perr
	}
	_, inSet := menv.Set[OAuthTokenEnv]
	if !inSet && !tokenRef(menv) {
		return menv, nil
	}
	own, ownRef, err := ownToken(configDir, layers)
	if err != nil {
		return nil, err
	}
	if inSet && own == "" {
		menv.Set = maps.Clone(menv.Set)
		delete(menv.Set, OAuthTokenEnv)
	}
	if !ownRef {
		menv.Refs = maps.Clone(menv.Refs)
		delete(menv.Refs, OAuthTokenEnv)
	}
	return menv, nil
}

// effectiveBlock builds EffectiveBlock and also returns the manifest read
// error, which PrepareLaunchEnv reports as advisory.
func effectiveBlock(configDir string, layers []*manifest.Env) (menv *manifest.Env, merr, perr error) {
	// The registry default profile is the bottom layer of every playbook,
	// manifest or not.
	profilesDir := envset.Dir(config.ResolvePlaybooksDir())
	m, mdir, merr := manifest.NearestPath(configDir)
	var block *manifest.Env
	if m != nil {
		block = m.Env
	}
	// A reserved key the manifest sets or references (written by hand, or
	// before it was reserved) refuses the launch, naming the file and the
	// statement that removes it; the file itself still reads.
	if found := manifest.DeclaredReservedAll(block); len(found) > 0 {
		r := &envset.ReservedError{File: filepath.Join(mdir, manifest.FileName), Prefix: "env.", Found: found}
		keys := strings.Join(r.Keys(), " ")
		// A playbook in the registry is repaired by name; one outside it
		// (cpb start <dir>) has no name a statement takes: edit the file.
		if filepath.Clean(filepath.Dir(mdir)) == filepath.Clean(config.ResolvePlaybooksDir()) {
			r.Fix = "cpb ALTER PLAYBOOK " + filepath.Base(mdir) + " UNSET VAR " + keys
		} else {
			r.Fix = "delete " + keys + " from that file's [env.set] or [env.refs]"
		}
		return nil, merr, r
	}
	menv, perr = envset.ExpandWithDefault(profilesDir, block)
	if perr != nil {
		return nil, merr, perr
	}
	if len(layers) > 0 {
		flat := make([]*manifest.Env, 0, len(layers)+1)
		flat = append(flat, menv)
		for _, layer := range layers {
			expanded, perr := envset.Expand(profilesDir, layer)
			if perr != nil {
				return nil, merr, perr
			}
			flat = append(flat, expanded)
		}
		menv = manifest.MergeEnv(flat...)
	}
	return menv, merr, nil
}

// firstErr returns the first non-nil error.
func firstErr(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}
