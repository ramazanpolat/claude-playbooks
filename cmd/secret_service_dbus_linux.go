//go:build linux

package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/godbus/dbus/v5"
)

// keyringAnswer is what the Secret Service says about a name: whether an
// unlocked and whether a locked item carries it, or, in noService, why no
// Secret Service can be reached at all (noSecretServiceMessages), which lets
// the file store answer.
type keyringAnswer struct {
	unlocked, locked bool
	noService        string
}

// The two answers that mean "no keyring" and let the file store answer: no
// session bus to ask, and a bus on which no Secret Service runs or can be
// started. Anything else that goes wrong is a store that cannot answer.
const (
	noSessionBus      = "no session bus: DBUS_SESSION_BUS_ADDRESS is not set and $XDG_RUNTIME_DIR/bus does not exist"
	noServiceOnTheBus = "no Secret Service on the session bus: org.freedesktop.secrets is not provided by any program or .service file"
)

var noSecretServiceMessages = []string{noSessionBus, noServiceOnTheBus}

// secretSearch asks the Secret Service whether it holds an item with the
// attributes service=cpb and name=<name>. It is a variable for tests.
var secretSearch = dbusSearchItems

// dbusSearchItems asks over D-Bus, in the store's environment (storeToolEnv:
// cpb's own session bus, in helper mode), with
// org.freedesktop.Secret.Service.SearchItems. That returns the paths of the
// unlocked and of the locked items that match, and nothing else: no secret
// is read, nothing is unlocked, and no prompt can come up, on a desktop or
// off one. The answer is bounded by toolTimeout.
func dbusSearchItems(name string) (keyringAnswer, error) {
	addr := sessionBusAddress(storeToolEnv())
	if addr == "" {
		return keyringAnswer{noService: noSessionBus}, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), toolTimeout)
	defer cancel()
	type result struct {
		a   keyringAnswer
		err error
	}
	done := make(chan result, 1)
	go func() {
		// The connection is this goroutine's own, closed on its way out,
		// also when the answer came too late to be used.
		c, err := dbus.Dial(addr, dbus.WithContext(ctx))
		if err == nil {
			defer c.Close()
			if err = c.Auth(nil); err == nil {
				err = c.Hello()
			}
		}
		if err != nil {
			done <- result{err: keyringFailed(name, "the session bus at "+busShown(addr)+" did not answer: "+err.Error())}
			return
		}
		var unlocked, locked []dbus.ObjectPath
		call := c.Object("org.freedesktop.secrets", "/org/freedesktop/secrets").CallWithContext(ctx,
			"org.freedesktop.Secret.Service.SearchItems", 0, map[string]string{"service": "cpb", "name": name})
		err = call.Store(&unlocked, &locked)
		var de dbus.Error
		switch {
		case err == nil:
			done <- result{a: keyringAnswer{unlocked: len(unlocked) > 0, locked: len(locked) > 0}}
		case errors.As(err, &de) && de.Name == "org.freedesktop.DBus.Error.ServiceUnknown":
			done <- result{a: keyringAnswer{noService: noServiceOnTheBus}}
		default:
			done <- result{err: keyringFailed(name, "the Secret Service could not search: "+err.Error())}
		}
	}()
	select {
	case r := <-done:
		if r.err != nil && ctx.Err() == context.DeadlineExceeded {
			return keyringAnswer{}, keyringTimedOut(name)
		}
		return r.a, r.err
	case <-ctx.Done():
		return keyringAnswer{}, keyringTimedOut(name)
	}
}

// sessionBusAddress is the session bus an environment names, as libsecret
// finds it: DBUS_SESSION_BUS_ADDRESS, else the socket $XDG_RUNTIME_DIR/bus
// when it exists; "" when there is none. A bus is never started for it.
func sessionBusAddress(env []string) string {
	get := func(k string) string {
		for i := len(env) - 1; i >= 0; i-- {
			if v, ok := strings.CutPrefix(env[i], k+"="); ok {
				return v
			}
		}
		return ""
	}
	if a := get("DBUS_SESSION_BUS_ADDRESS"); a != "" {
		return a
	}
	if dir := get("XDG_RUNTIME_DIR"); dir != "" {
		p := filepath.Join(dir, "bus")
		if fi, err := os.Stat(p); err == nil && fi.Mode()&os.ModeSocket != 0 {
			return "unix:path=" + p
		}
	}
	return ""
}

// busShown names a bus address without anything after its first ',' (a
// guid, a nonce file).
func busShown(addr string) string {
	a, _, _ := strings.Cut(addr, ",")
	return a
}

// keyringFailed is a keyring that failed outright: a store that cannot
// answer, the one failure CPB_SECRET_FILE_STORE=1 turns into "use the file
// store".
func keyringFailed(name, why string) error {
	return &unavailableError{keyringFailed: true, msg: fmt.Sprintf("the Secret Service could not answer about cpb:%s (%s); nothing was read or stored, in the keyring or in a file. Check your keyring, then run this again; or, on a machine whose keyring cannot be used, set %s=1 in your own shell and run cpb from there (a launched session does not pass it on, and a playbook cannot set it), and cpb keeps cpb:<name> values in the file store instead (plaintext, readable by you and root); or configure a helper of your own (ALTER DEFAULTS SET secret_helper = '<command>')", name, why, fileStoreOptInEnv)}
}

// keyringTimedOut is a Secret Service that did not answer in time: a store
// that cannot answer, never a reason to use the file store.
func keyringTimedOut(name string) error {
	return unavailable("the Secret Service did not answer within %s about cpb %s", toolTimeout, name)
}
