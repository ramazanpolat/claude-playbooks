package auth

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"runtime"
)

// KeychainState is what a presence-only Keychain probe found.
type KeychainState string

const (
	KeychainPresent KeychainState = "present"
	KeychainAbsent  KeychainState = "absent"
	// KeychainUnknown: the probe could not answer (no `security`, a locked
	// or unreadable Keychain, an exit other than "not found"), or the item's
	// name could not be derived with certainty. Never reported as absent.
	KeychainUnknown KeychainState = "unknown"
)

// KeychainProbe reports whether a generic-password item exists for account
// and service, never reading its secret: `security find-generic-password`
// without -w reads the item's attributes only and raises no password prompt.
// Exit 0 is present, 44 (errSecItemNotFound) is absent, anything else is
// unknown. Off darwin there is no Keychain: absent. Tests replace it; no test
// may reach a real Keychain.
var KeychainProbe = func(account, service string) KeychainState {
	if runtime.GOOS != "darwin" {
		return KeychainAbsent
	}
	err := exec.Command("security", "find-generic-password", "-a", account, "-s", service).Run()
	if err == nil {
		return KeychainPresent
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 44 {
		return KeychainAbsent
	}
	return KeychainUnknown
}

// machineKeychainService is the item Claude Code keeps the machine's login
// in (CLAUDE_CONFIG_DIR unset), which a shared-login launch materialises
// into ~/.claude/.credentials.json (EnsureGlobalCredentials).
const machineKeychainService = "Claude Code-credentials"

var keychainAccountRe = regexp.MustCompile(`^[a-zA-Z0-9._-]+$`)

// keychainAccount is the account Claude Code files its items under: $USER
// (else the OS user name) when it is a plain name, else "claude-code-user".
func keychainAccount() string {
	name := os.Getenv("USER")
	if name == "" {
		if u, err := user.Current(); err == nil {
			name = u.Username
		}
	}
	if !keychainAccountRe.MatchString(name) {
		return "claude-code-user"
	}
	return name
}

// configKeychainService is the item a config directory's own login lives
// in when Claude Code runs with CLAUDE_CONFIG_DIR set: the machine name plus
// "-" and the first 8 hex digits of the sha256 of the CLAUDE_CONFIG_DIR
// string exactly as passed (Claude Code 2.1.292; verified on a logged-in
// isolated playbook, 2026-10-07: a trailing "/" names another item). Claude
// Code NFC-normalises that string first; a non-ASCII path, where that could
// matter, gives ok=false and the caller answers unknown rather than guess.
func configKeychainService(configDir string) (service string, ok bool) {
	for i := 0; i < len(configDir); i++ {
		if configDir[i] >= 0x80 {
			return "", false
		}
	}
	sum := sha256.Sum256([]byte(configDir))
	return machineKeychainService + "-" + hex.EncodeToString(sum[:])[:8], true
}

// LaunchConfigDir is the CLAUDE_CONFIG_DIR a launch of the playbook at path
// passes Claude Code. Claude Code names a config directory's Keychain items
// by the CLAUDE_CONFIG_DIR string exactly as given, a link not resolved
// (Claude Code 2.1.332): a playbook linked into a root, <root>/<name> a link
// to its directory, launched as <root>/<name>, looks for its login under
// another name than its directory launched where it lives. So a linked
// playbook is launched as the directory its link names, spelled as the link
// spells it, and every registration of one directory finds one login. A
// login Claude Code holds only under the link's own path, from launches
// through the link before, is kept: while the directory's own name holds
// none and the link's does, the link's path is passed.
func LaunchConfigDir(path string) string {
	fi, err := os.Lstat(path)
	if err != nil || fi.Mode()&os.ModeSymlink == 0 {
		return path
	}
	target, err := os.Readlink(path)
	if err != nil || target == "" {
		return path
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(filepath.Dir(path), target)
	}
	target = filepath.Clean(target)
	if hostOS == "darwin" && ownKeychainLogin(target) != KeychainPresent && ownKeychainLogin(path) == KeychainPresent {
		return path
	}
	return target
}

// ownKeychainLogin probes the Keychain item Claude Code keeps a config
// directory's own login in, run with CLAUDE_CONFIG_DIR set to dir.
func ownKeychainLogin(dir string) KeychainState {
	service, ok := configKeychainService(dir)
	if !ok {
		return KeychainUnknown
	}
	return keychainProbe(keychainAccount(), service)
}

// keychainLogin probes the items a stored-login launch of configDir can
// authenticate from when the file store holds no grant: the playbook's own
// item, and for a shared login also the machine's item the launch
// materialises. The machine's own config dir (machine=true, CLAUDE_CONFIG_DIR
// unset) has only the machine's item. Present wins, then unknown; absent
// only when every probe answered absent.
func keychainLogin(configDir string, shared, machine bool) KeychainState {
	account := keychainAccount()
	states := []KeychainState{}
	if !machine {
		if service, ok := configKeychainService(configDir); ok {
			states = append(states, keychainProbe(account, service))
		} else if hostOS != "darwin" {
			// No Keychain to hold one, whatever its name would be.
			states = append(states, KeychainAbsent)
		} else {
			states = append(states, KeychainUnknown)
		}
	}
	if shared || machine {
		states = append(states, keychainProbe(account, machineKeychainService))
	}
	result := KeychainAbsent
	for _, s := range states {
		switch s {
		case KeychainPresent:
			return KeychainPresent
		case KeychainUnknown:
			result = KeychainUnknown
		}
	}
	return result
}

// Login is where a stored-login launch would find its login: "store" (the
// file store, or its link, holds a grant the launch keeps), "keychain" (the
// Keychain does), "none", or "unknown" when the Keychain or the store could
// not be read. An isolated playbook's link to the shared store is detached
// at launch, so a grant reached through it does not count. A token launch
// has no stored login to report: "".
func (r Report) Login() string {
	if !r.usesStoredLogin() {
		return ""
	}
	switch {
	case r.ownGrant():
		return "store"
	case r.Keychain == KeychainPresent:
		return "keychain"
	case r.Keychain == KeychainUnknown, r.storeUnknownCounts():
		return "unknown"
	}
	return "none"
}
