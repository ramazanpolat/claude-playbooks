package cmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Claude Code on Linux (seen on 2.1.358) writes linux:<machine id>:pid:[<n>]
// as a session's pid domain. The value is built here from the machine's own
// files, not by cpb's code: one written on this machine is this machine's,
// so a killed session is over and a running one is live. On a machine with no
// id both stay unknown: another one without an id writes the same.
func TestLinuxSessionOfThisMachine(t *testing.T) {
	ns, err := os.Readlink("/proc/self/ns/pid")
	if err != nil {
		t.Skip(err)
	}
	id, _ := os.ReadFile("/etc/machine-id")
	here := "linux:" + strings.TrimSpace(string(id)) + ":" + ns

	root, _, _ := sessionFixture(t)
	d := sessionDir{label: "box", path: filepath.Join(root, "box")}
	write := func(pid int, sid, domain string) {
		t.Helper()
		b, _ := json.Marshal(map[string]any{
			"pid": pid, "sessionId": sid, "cwd": "/w", "startedAt": time.Now().UnixMilli(), "procStart": liveStart,
			"version": "2.1.358", "kind": "interactive", "pidDomain": domain, "status": "idle",
		})
		if err := os.MkdirAll(filepath.Join(d.path, "sessions"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d.path, "sessions", sid+".json"), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	fakeProcs(t, map[int]string{901: liveStart})
	write(901, sidLive, here)
	write(902, sidDead, here)
	write(903, sidReuse, "linux:ffffffffffffffffffffffffffffffff:"+ns)
	write(904, sidOld, "linux::pid:[1]")
	noID := len(strings.TrimSpace(string(id))) == 0
	got := map[string]liveState{}
	for _, s := range readSessionFiles([]sessionDir{d}) {
		got[s.f.SessionID] = s.state
	}
	others := []string{sidReuse, sidOld}
	if noID {
		others = append(others, sidLive, sidDead)
	} else {
		if s, ok := got[sidLive]; !ok || s != live {
			t.Errorf("running here: %v %v", s, ok)
		}
		if s, ok := got[sidDead]; ok {
			t.Errorf("killed here, still listed: %v", s)
		}
	}
	for _, id := range others {
		if got[id] != liveUnknown {
			t.Errorf("%s: another machine or container: %v", id, got[id])
		}
	}
}
