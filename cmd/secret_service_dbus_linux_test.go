//go:build linux

package cmd

import (
	"bufio"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

// privateBus starts a session bus of its own for the test, with no service
// files (nothing can be started on it), and returns its address. A machine
// without dbus-daemon skips, unless CPB_TEST_DBUS=required (CI's Linux
// step sets it, and checks the test ran).
func privateBus(t *testing.T) string {
	t.Helper()
	// The tests' PATH is hermetic (TestMain): the system's folders too.
	daemon, err := exec.LookPath("dbus-daemon")
	for _, p := range []string{"/usr/bin/dbus-daemon", "/bin/dbus-daemon", "/usr/local/bin/dbus-daemon"} {
		if err == nil {
			break
		}
		if fi, serr := os.Stat(p); serr == nil && fi.Mode()&0o111 != 0 {
			daemon, err = p, nil
		}
	}
	if err != nil {
		if os.Getenv("CPB_TEST_DBUS") == "required" {
			t.Fatal("dbus-daemon is not installed here, and CPB_TEST_DBUS=required")
		}
		t.Skip("dbus-daemon is not installed")
	}
	dir := t.TempDir()
	conf := filepath.Join(dir, "bus.conf")
	sock := filepath.Join(dir, "bus")
	cfg := `<!DOCTYPE busconfig PUBLIC "-//freedesktop//DTD D-Bus Bus Configuration 1.0//EN" "http://www.freedesktop.org/standards/dbus/1.0/busconfig.dtd">
<busconfig>
  <type>session</type>
  <listen>unix:path=` + sock + `</listen>
  <auth>EXTERNAL</auth>
  <policy context="default">
    <allow send_destination="*" eavesdrop="true"/>
    <allow eavesdrop="true"/>
    <allow own="*"/>
  </policy>
</busconfig>
`
	if err := os.WriteFile(conf, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	c := exec.Command(daemon, "--config-file="+conf, "--nofork", "--nopidfile", "--print-address=1")
	out, err := c.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Process.Kill(); c.Wait() })
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatalf("dbus-daemon: %v", err)
	}
	return strings.TrimSpace(line)
}

// fakeSecretService answers SearchItems from its items (name -> locked) and
// records every method it is asked for.
type fakeSecretService struct {
	mu     sync.Mutex
	items  map[string]bool
	called []string
}

func (f *fakeSecretService) SearchItems(attrs map[string]string) ([]dbus.ObjectPath, []dbus.ObjectPath, *dbus.Error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.called = append(f.called, "SearchItems")
	var unlocked, locked []dbus.ObjectPath
	if attrs["service"] == "cpb" {
		if l, ok := f.items[attrs["name"]]; ok {
			p := dbus.ObjectPath("/org/freedesktop/secrets/collection/login/" + attrs["name"])
			if l {
				locked = append(locked, p)
			} else {
				unlocked = append(unlocked, p)
			}
		}
	}
	return unlocked, locked, nil
}

func (f *fakeSecretService) GetSecrets(items []dbus.ObjectPath, session dbus.ObjectPath) (map[dbus.ObjectPath]any, *dbus.Error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.called = append(f.called, "GetSecrets")
	return nil, dbus.NewError("org.freedesktop.Secret.Error.IsLocked", nil)
}

func (f *fakeSecretService) Unlock(objects []dbus.ObjectPath) ([]dbus.ObjectPath, dbus.ObjectPath, *dbus.Error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.called = append(f.called, "Unlock")
	return nil, "/", nil
}

// serveSecretService puts f on the bus at addr as org.freedesktop.secrets.
func serveSecretService(t *testing.T, addr string, f *fakeSecretService) {
	t.Helper()
	c, err := dbus.Dial(addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	if err := c.Auth(nil); err != nil {
		t.Fatal(err)
	}
	if err := c.Hello(); err != nil {
		t.Fatal(err)
	}
	if err := c.Export(f, "/org/freedesktop/secrets", "org.freedesktop.Secret.Service"); err != nil {
		t.Fatal(err)
	}
	if r, err := c.RequestName("org.freedesktop.secrets", dbus.NameFlagDoNotQueue); err != nil || r != dbus.RequestNameReplyPrimaryOwner {
		t.Fatalf("own org.freedesktop.secrets: %v %v", r, err)
	}
}

// withStoreEnv makes storeToolEnv the given environment, as the helper
// hand-over does.
func withStoreEnv(t *testing.T, env ...string) {
	t.Helper()
	saved := helperToolEnv
	helperToolEnv = env
	t.Cleanup(func() { helperToolEnv = saved })
}

// The Secret Service is asked over a session bus with SearchItems only: an
// unlocked item is found, a locked one is locked, a missing one is absent,
// and no secret is asked for and nothing is unlocked, whatever the answer.
func TestSecretSearchOverTheBus(t *testing.T) {
	addr := privateBus(t)
	withStoreEnv(t, "DBUS_SESSION_BUS_ADDRESS="+addr)

	// A bus with no Secret Service on it, and nothing that could start one:
	// no keyring.
	if a, err := dbusSearchItems("tok"); err != nil || a.noService != noServiceOnTheBus {
		t.Fatalf("no service on the bus: %+v %v", a, err)
	}

	f := &fakeSecretService{items: map[string]bool{"open": false, "shut": true}}
	serveSecretService(t, addr, f)
	for name, want := range map[string]keyringAnswer{
		"open":    {unlocked: true},
		"shut":    {locked: true},
		"missing": {},
	} {
		if a, err := dbusSearchItems(name); err != nil || a != want {
			t.Errorf("%s: %+v %v, want %+v", name, a, err, want)
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, m := range f.called {
		if m != "SearchItems" {
			t.Fatalf("the Secret Service was asked %s: %v", m, f.called)
		}
	}
	if len(f.called) != 3 {
		t.Fatalf("calls: %v", f.called)
	}
}

// No session bus at all is "no keyring"; a bus address that answers
// nothing is a keyring that fails, never "no keyring"; a bus that does not
// answer in time is a store that cannot answer, never a failure the file
// store may take.
func TestSecretSearchWithoutABus(t *testing.T) {
	withStoreEnv(t, "XDG_RUNTIME_DIR="+t.TempDir())
	if a, err := dbusSearchItems("tok"); err != nil || a.noService != noSessionBus {
		t.Fatalf("no bus: %+v %v", a, err)
	}

	withStoreEnv(t, "DBUS_SESSION_BUS_ADDRESS=unix:path="+filepath.Join(t.TempDir(), "gone"))
	_, err := dbusSearchItems("tok")
	var ue *unavailableError
	if !errors.As(err, &ue) || !ue.keyringFailed || !strings.Contains(err.Error(), "did not answer") {
		t.Fatalf("a stale bus address: %v", err)
	}

	// A socket that takes the connection and never answers.
	sock := filepath.Join(t.TempDir(), "mute")
	l, lerr := netListenUnix(sock)
	if lerr != nil {
		t.Fatal(lerr)
	}
	defer l.Close()
	saved := toolTimeout
	toolTimeout = 300 * time.Millisecond
	t.Cleanup(func() { toolTimeout = saved })
	withStoreEnv(t, "DBUS_SESSION_BUS_ADDRESS=unix:path="+sock)
	start := time.Now()
	_, err = dbusSearchItems("tok")
	if !errors.As(err, &ue) || ue.keyringFailed || time.Since(start) > 3*time.Second {
		t.Fatalf("a bus that does not answer, after %s: %v", time.Since(start), err)
	}
}

// The session bus is found as libsecret finds it, and never started.
func TestSessionBusAddress(t *testing.T) {
	run := t.TempDir()
	if got := sessionBusAddress([]string{"XDG_RUNTIME_DIR=" + run}); got != "" {
		t.Fatalf("no bus socket: %q", got)
	}
	l, err := netListenUnix(filepath.Join(run, "bus"))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if got := sessionBusAddress([]string{"XDG_RUNTIME_DIR=" + run}); got != "unix:path="+filepath.Join(run, "bus") {
		t.Fatalf("the runtime dir's socket: %q", got)
	}
	if got := sessionBusAddress([]string{"XDG_RUNTIME_DIR=" + run, "DBUS_SESSION_BUS_ADDRESS=unix:path=/x,guid=1"}); got != "unix:path=/x,guid=1" {
		t.Fatalf("the address wins: %q", got)
	}
	if got := busShown("unix:path=/x,guid=abc"); got != "unix:path=/x" {
		t.Fatalf("busShown: %q", got)
	}
	if got := sessionBusAddress(nil); got != "" {
		t.Fatalf("an empty environment: %q", got)
	}
}

func netListenUnix(path string) (net.Listener, error) { return net.Listen("unix", path) }
