//go:build linux

package cmd

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// A stub secret-tool and Secret Service: items are files, secret-tool's
// argv goes to a log, and store reads the value from stdin as secret-tool
// does. Presence is the Secret Service's search (stubSearch), answered
// from the same files: STUB_NO_SERVICE is a reason from
// noSecretServiceMessages ("no keyring"), or any other text, which is a
// keyring that fails; STUB_LOOKUP_EXIT and STUB_LOOKUP_CRASH make the
// search fail outright, STUB_SLOW makes it time out, STUB_LOCKED makes the
// item locked. secret-tool's environment's LC_ALL goes to the log too.
func stubSecretTool(t *testing.T) (string, string) {
	t.Helper()
	dir := t.TempDir()
	items := filepath.Join(dir, "items")
	os.Mkdir(items, 0o700)
	log := filepath.Join(dir, "secret-tool.log")
	script := `#!/bin/sh
printf '%s\n' "$*" >> "` + log + `"
printf 'LC_ALL=%s HOME=%s BUS=%s\n' "$LC_ALL" "$HOME" "${DBUS_SESSION_BUS_ADDRESS-unset}" >> "` + log + `.env"
case "$1" in
  lookup) [ -n "$STUB_SLOW" ] && sleep 5
          [ -n "$STUB_LOOKUP_CRASH" ] && kill -KILL $$
          if [ -n "$STUB_LOOKUP_EXIT" ]; then [ -n "$STUB_LOOKUP_SAYS" ] && echo "secret-tool: $STUB_LOOKUP_SAYS" >&2; exit "$STUB_LOOKUP_EXIT"; fi
          if [ -n "$STUB_NO_SERVICE" ]; then echo "secret-tool: $STUB_NO_SERVICE" >&2; exit 1; fi
          [ -n "$STUB_LOCKED" ] && exit 1
          f="` + items + `/$5"; [ -f "$f" ] || exit 1; cat "$f"; exit 0 ;;
  store)  f="` + items + `/$7"; cat > "$f.part" && mv "$f.part" "$f"; exit 0 ;;
  search) [ -n "$STUB_SEARCH_FAIL" ] && { echo "secret-tool: search failed" >&2; exit 2; }
          if [ -n "$STUB_LOCKED" ]; then echo "[/7]"; echo "label = cpb $5"; echo "secret-tool: Cannot get secret of a locked object" >&2; exit 0; fi
          f="` + items + `/$5"; [ -f "$f" ] && { echo "[/8]"; echo "secret = $(cat "$f")"; }; exit 0 ;;
esac
exit 2
`
	path := filepath.Join(dir, "secret-tool")
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("STUB_NO_SERVICE", "")
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("STUB_LOCKED", "")
	t.Setenv("STUB_SLOW", "")
	t.Setenv("STUB_SEARCH_FAIL", "")
	t.Setenv("STUB_LOOKUP_EXIT", "")
	t.Setenv("STUB_LOOKUP_SAYS", "")
	t.Setenv("STUB_LOOKUP_CRASH", "")
	saved, savedSearch := lookSecretTool, secretSearch
	lookSecretTool = func() (string, error) { return path, nil }
	secretSearch = func(name string) (keyringAnswer, error) { return stubSearch(items, name) }
	t.Cleanup(func() { lookSecretTool, secretSearch = saved, savedSearch })
	return items, log
}

// stubSearch answers secretSearch as stubSecretTool describes, and logs
// the session bus the real search would ask (sessionBusAddress of
// storeToolEnv) to secret-tool's .env log.
func stubSearch(items, name string) (keyringAnswer, error) {
	if f, err := os.OpenFile(filepath.Join(filepath.Dir(items), "secret-tool.log.env"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
		fmt.Fprintf(f, "search BUS=%s\n", sessionBusAddress(storeToolEnv()))
		f.Close()
	}
	if os.Getenv("STUB_SLOW") != "" {
		time.Sleep(min(toolTimeout, 5*time.Second))
		return keyringAnswer{}, keyringTimedOut(name)
	}
	if why := os.Getenv("STUB_NO_SERVICE"); why != "" {
		if slices.Contains(noSecretServiceMessages, why) {
			return keyringAnswer{noService: why}, nil
		}
		return keyringAnswer{}, keyringFailed(name, why)
	}
	if os.Getenv("STUB_LOOKUP_EXIT") != "" || os.Getenv("STUB_LOOKUP_CRASH") != "" || os.Getenv("STUB_SEARCH_FAIL") != "" {
		return keyringAnswer{}, keyringFailed(name, "the Secret Service could not search: failed")
	}
	if os.Getenv("STUB_LOCKED") != "" {
		return keyringAnswer{locked: true}, nil
	}
	if !fileExists(filepath.Join(items, name)) {
		return keyringAnswer{}, nil
	}
	return keyringAnswer{unlocked: true}, nil
}

func TestSecretServiceStoreKeepsTheValueOffArgv(t *testing.T) {
	_, log := stubSecretTool(t)
	st, err := osDefaultSecretStore()
	if err != nil {
		t.Fatal(err)
	}
	value := []byte("ss-Value 7 with spaces")
	if ok, err := st.exists("tok"); ok || err != nil {
		t.Fatalf("exists before: %v %v", ok, err)
	}
	if err := st.write("tok", value, ""); err != nil {
		t.Fatalf("write: %v", err)
	}
	if ok, err := st.exists("tok"); !ok || err != nil {
		t.Fatalf("exists after: %v %v", ok, err)
	}
	got, err := st.read("tok")
	if err != nil || string(got) != string(value) {
		t.Fatalf("read %q %v", got, err)
	}
	if argv := readLog(t, log); strings.Contains(argv, string(value)) {
		t.Fatal("the value reached secret-tool's argv")
	}
	if !strings.Contains(st.where("tok"), "cpb tok") {
		t.Fatalf("where: %s", st.where("tok"))
	}
}

// With no secret-tool the store is the file store, never a refusal.
func TestNoSecretToolUsesTheFileStore(t *testing.T) {
	dir := fileStoreHome(t)
	noSecretTool(t)
	st, err := osDefaultSecretStore()
	if err != nil {
		t.Fatalf("no secret-tool: %v", err)
	}
	if tg, _ := st.target("tok"); tg.kind != storeFile || tg.path != filepath.Join(dir, "tok") {
		t.Fatalf("target: %+v", tg)
	}
}

// A missing item is "not there"; no reachable Secret Service, or one that
// fails, is a store that cannot answer, named with its reason and the fix.
func TestSecretServiceUnreachableIsNotNotStored(t *testing.T) {
	stubSecretTool(t)
	tool, _ := lookSecretTool()
	st := secretServiceStore{tool: tool}
	if ok, err := st.exists("tok"); ok || err != nil {
		t.Fatalf("a missing item: %v %v", ok, err)
	}
	// No bus, or no Secret Service on it, says none can be reached; any
	// other failure is one that cannot answer. Neither is "not stored".
	for reason, says := range map[string]string{
		noServiceOnTheBus:                        "no Secret Service can be reached",
		noSessionBus:                             "no Secret Service can be reached",
		"some error a later Secret Service says": "could not answer",
	} {
		t.Setenv("STUB_NO_SERVICE", reason)
		ok, err := st.exists("tok")
		if ok || err == nil {
			t.Fatalf("%q read as %v %v", reason, ok, err)
		}
		for _, want := range []string{says, reason, "secret_helper"} {
			if !strings.Contains(err.Error(), want) {
				t.Fatalf("the error does not say %q: %v", want, err)
			}
		}
		if strings.Contains(err.Error(), "secret-tool: secret-tool") {
			t.Fatalf("the tool's prefix is doubled: %v", err)
		}
	}
}

// With the Secret Service out of reach, the default store falls back to
// the file store instead of failing: not there, and a new value goes to
// the file, named with the reason.
func TestUnreachableSecretServiceFallsBackToTheFile(t *testing.T) {
	stubSecretTool(t) // sets a data home of its own: replaced below
	dir := fileStoreHome(t)
	t.Setenv("STUB_NO_SERVICE", noSessionBus)
	st, err := osDefaultSecretStore()
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := st.exists("tok"); ok || err != nil {
		t.Fatalf("exists: %v %v", ok, err)
	}
	if tg, _ := st.target("tok"); tg.kind != storeFile || tg.path != filepath.Join(dir, "tok") {
		t.Fatalf("target: %+v", tg)
	}
	if w := st.where("tok"); !strings.Contains(w, "no keyring can be reached") || !strings.Contains(w, "root") {
		t.Fatalf("where: %s", w)
	}
}

// The Secret Service's search lists a locked item without unlocking it, and
// secret-tool store would replace it once unlocked: a locked item is a
// store that cannot answer, and --store never runs over it.
func TestSecretServiceLockedItemIsNotNotStored(t *testing.T) {
	_, log := stubSecretTool(t)
	st, err := osDefaultSecretStore()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("STUB_LOCKED", "1")
	ok, err := st.exists("tok")
	if ok || err == nil || !strings.Contains(err.Error(), "locked") || !strings.Contains(err.Error(), "cpb:tok") {
		t.Fatalf("a locked item: %v %v", ok, err)
	}
	locks := t.TempDir()
	savedLocks, savedStore := secretLockDir, defaultSecretStore
	secretLockDir = func() (string, error) { return locks, nil }
	defaultSecretStore = func() (osSecretStore, error) { return st, nil }
	t.Cleanup(func() { secretLockDir, defaultSecretStore = savedLocks, savedStore })
	var herr error
	captureStderr(t, func() { herr = runSecretHelper([]string{"--store", "cpb:tok"}, strings.NewReader("new-value")) })
	if code, ok := exitCode(herr); !ok || code != unavailableExit {
		t.Fatalf("--store over a locked item: %v", herr)
	}
	if strings.Contains(readLog(t, log), "store --label") {
		t.Fatal("secret-tool store ran over a locked item")
	}
	if dir, _ := secretsDir(); fileExists(filepath.Join(dir, "tok")) {
		t.Fatal("the value went to the file store beside a locked item")
	}
}

func fileExists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

// A secret-tool that does not answer in time is a store that cannot
// answer, never a reason to use the file store: --store writes nothing.
func TestSecretServiceTimeoutNeverFallsBackToTheFile(t *testing.T) {
	stubSecretTool(t)
	dir := fileStoreHome(t)
	saved := toolTimeout
	toolTimeout = 300 * time.Millisecond
	t.Cleanup(func() { toolTimeout = saved })
	t.Setenv("STUB_SLOW", "1")
	locks := t.TempDir()
	savedLocks := secretLockDir
	secretLockDir = func() (string, error) { return locks, nil }
	t.Cleanup(func() { secretLockDir = savedLocks })
	var herr error
	captureStderr(t, func() { herr = runSecretHelper([]string{"--store", "cpb:tok"}, strings.NewReader("v-1")) })
	if code, ok := exitCode(herr); !ok || code != unavailableExit {
		t.Fatalf("--store with a keyring that does not answer: %v", herr)
	}
	if fileExists(filepath.Join(dir, "tok")) {
		t.Fatal("the value went to the file store")
	}
}

// A presence check runs no secret-tool at all: no lookup, which unlocks a
// locked item through the desktop's prompter, and no search, which prints
// the values of unlocked matches. Only a read and a store run it.
func TestPresenceRunsNoSecretTool(t *testing.T) {
	items, log := stubSecretTool(t)
	fileStoreHome(t)
	st, _ := osDefaultSecretStore()
	if err := os.WriteFile(filepath.Join(items, "tok"), []byte("v"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, locked := range []string{"", "1"} {
		t.Setenv("STUB_LOCKED", locked)
		st.target("tok")
		st.where("tok")
		st.exists("tok")
		st.readyToStore("tok")
		ok, err := secretServiceStore{tool: "unused"}.exists("tok")
		if locked == "" && (!ok || err != nil) || locked != "" && (ok || err == nil || !strings.Contains(err.Error(), "locked")) {
			t.Fatalf("locked=%q: %v %v", locked, ok, err)
		}
	}
	if l := readLog(t, log); l != "" {
		t.Fatalf("secret-tool ran for a presence check: %q", l)
	}
}

// The file store keeps no more than the Secret Service does.
func TestFileStoreLimit(t *testing.T) {
	dir := fileStoreHome(t)
	noSecretTool(t)
	st, _ := osDefaultSecretStore()
	if st.maxValue() != 4096 {
		t.Fatalf("maxValue %d", st.maxValue())
	}
	f := fileStore{dir: dir}
	if err := f.write("big", make([]byte, 4097)); err == nil || fileExists(filepath.Join(dir, "big")) {
		t.Fatalf("a value over the limit: %v", err)
	}
	if err := f.write("fits", []byte(strings.Repeat("a", 4096))); err != nil {
		t.Fatalf("a value at the limit: %v", err)
	}
}

// A secret-tool that does not answer is not waited on: the store cannot
// answer, after toolTimeout.
func TestSecretServiceToolTimeout(t *testing.T) {
	stubSecretTool(t)
	saved := toolTimeout
	toolTimeout = 300 * time.Millisecond
	t.Cleanup(func() { toolTimeout = saved })
	t.Setenv("STUB_SLOW", "1")
	st, _ := osDefaultSecretStore()
	start := time.Now()
	ok, err := st.exists("tok")
	var ue *unavailableError
	if ok || !errors.As(err, &ue) || time.Since(start) > 4*time.Second {
		t.Fatalf("after %s: %v %v", time.Since(start), ok, err)
	}
}

// The Secret Service keeps 4096 bytes whole here; secret-tool itself cuts
// stdin at 8192 bytes without saying so (measured).
func TestSecretServiceLimit(t *testing.T) {
	stubSecretTool(t)
	st, _ := osDefaultSecretStore()
	if st.maxValue() != 4096 || st.maxValue() >= 8192 {
		t.Fatalf("maxValue %d", st.maxValue())
	}
}

// A search that fails is a store that cannot answer, never "not stored".
func TestSecretServiceSearchFailureIsChecked(t *testing.T) {
	stubSecretTool(t)
	st, _ := osDefaultSecretStore()
	if ok, err := st.exists("tok"); ok || err != nil {
		t.Fatalf("a missing item: %v %v", ok, err)
	}
	t.Setenv("STUB_SEARCH_FAIL", "1")
	if ok, err := st.exists("tok"); ok || err == nil {
		t.Fatalf("a failed search read as %v %v", ok, err)
	}
}

// A read secret-tool does not answer in time is a store that cannot
// answer, to errors.As as well (a launch then exits 5).
func TestSecretServiceReadTimeoutIsUnavailable(t *testing.T) {
	stubSecretTool(t)
	saved := toolTimeout
	toolTimeout = 300 * time.Millisecond
	t.Cleanup(func() { toolTimeout = saved })
	t.Setenv("STUB_SLOW", "1")
	tool, _ := lookSecretTool()
	_, err := secretServiceStore{tool: tool}.read("tok")
	var ue *unavailableError
	if !errors.As(err, &ue) {
		t.Fatalf("a read that timed out: %v", err)
	}
}
