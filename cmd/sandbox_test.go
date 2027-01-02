package cmd

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/ramazanpolat/claude-playbooks/internal/account"
	"github.com/ramazanpolat/claude-playbooks/internal/auth"
	"github.com/ramazanpolat/claude-playbooks/internal/config"
	"github.com/ramazanpolat/claude-playbooks/internal/manifest"
)

// stubSbx puts a fake `sbx` first on PATH. Every invocation appends its
// arguments (space-joined) to the log file; `ls -q` prints the names in
// SBX_STUB_LS (one per line). Returns the log path.
func stubSbx(t *testing.T, existing ...string) string {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "sbx.log")
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> \"$SBX_STUB_LOG\"\n" +
		"if [ \"$1\" = ls ] && [ \"$2\" = --json ]; then J=\"$SBX_STUB_LSJSON\"; [ -n \"$J\" ] || J='{\"sandboxes\":[]}'; printf '%s' \"$J\"; exit 0; fi\n" +
		"if [ \"$1\" = ls ]; then printf '%s\\n' $SBX_STUB_LS; fi\n" +
		"if [ \"$1\" = exec ] && [ -n \"$SBX_STUB_STORE\" ]; then readlink \"$SBX_STUB_STORE\" > \"$(dirname \"$SBX_STUB_LOG\")/store-during-attach\" 2>/dev/null; fi\n" +
		"if [ \"$1\" = exec ]; then case \"$*\" in *'cat ~/.cpb-sandbox'*) [ \"$SBX_STUB_MARKER\" = none ] || printf '%s' \"${SBX_STUB_MARKER:-skills=private}\";; esac; fi\n" +
		"if [ \"$1\" = secret ] && [ \"$2\" = ls ]; then printf 'CUSTOM SECRETS\\nSCOPE TARGETS ENV PLACEHOLDER SECRET\\n%s\\n' \"$SBX_STUB_SECRETS\"; exit 0; fi\n" +
		"if [ \"$1\" = \"$SBX_STUB_FAIL\" ]; then echo \"stub failure: $*\" >&2; exit 1; fi\nexit 0\n"
	if err := os.WriteFile(filepath.Join(dir, "sbx"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("SBX_STUB_LOG", log)
	t.Setenv("SBX_STUB_LS", strings.Join(existing, " "))
	return log
}

// canon is the symlink-resolved absolute path, the form the sandbox mounts
// (t.TempDir lives under a symlink on macOS).
func canon(t *testing.T, p string) string {
	t.Helper()
	r, err := filepath.EvalSymlinks(p)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func sbxCalls(t *testing.T, log string) []string {
	t.Helper()
	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatalf("stub sbx was never called: %v", err)
	}
	return strings.Split(strings.TrimSpace(string(data)), "\n")
}

func TestTakeRunFlagsMixesLaunchAndSandboxFlags(t *testing.T) {
	var o sandboxOpts
	rest, tokens, err := takeRunFlags([]string{"--sandbox", "--env", "K=V", "--workdir", "/w", "--mount=/m:ro", "--clone", "pb", "--sandbox-fresh", "-p", "hi"}, &o, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !o.enabled || !o.clone || o.fresh || o.workdir != "/w" || len(o.mounts) != 1 || o.mounts[0] != "/m:ro" {
		t.Fatalf("opts before the name: %+v", o)
	}
	if len(tokens) != 1 || tokens[0] != (launchToken{flag: "--env", value: "K=V"}) {
		t.Fatalf("tokens: %#v", tokens)
	}
	layers, err := launchLayers(tokens)
	if err != nil || len(layers) != 1 || layers[0].Set["K"] != "V" {
		t.Fatalf("layers: %#v %v", layers, err)
	}
	if len(rest) != 4 || rest[0] != "pb" {
		t.Fatalf("rest: %q", rest)
	}
	rest, _, err = takeRunFlags(rest[1:], &o, nil)
	if err != nil || !o.fresh || len(rest) != 2 || rest[0] != "-p" {
		t.Fatalf("after the name: fresh=%v rest=%q err=%v", o.fresh, rest, err)
	}
	for _, bad := range [][]string{{"--workdir"}, {"--mount="}, {"--workdir", ""}} {
		if _, _, err := takeRunFlags(bad, &sandboxOpts{}, nil); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestSandboxHelpers(t *testing.T) {
	if got := sandboxName("my pb/x_1.2"); got != "cpb-my-pb-x-1.2" {
		t.Fatalf("sandboxName: %q", got)
	}
	env := []string{"HOME=/h", "SECRET=1", "CLAUDE_CONFIG_DIR=/c", "MODEL=glm", "CLAUDE_CODE_OAUTH_TOKEN=t", "ANTHROPIC_BASE_URL=http://buildbox:8080/v1"}
	got := sandboxEnv(env, &manifest.Env{Set: map[string]string{"MODEL": "glm", "ANTHROPIC_BASE_URL": "x"}})
	want := "CLAUDE_CONFIG_DIR=/c MODEL=glm CLAUDE_CODE_OAUTH_TOKEN=t ANTHROPIC_BASE_URL=http://buildbox:8080/v1"
	if strings.Join(got, " ") != want {
		t.Fatalf("sandboxEnv: %q", got)
	}
	if h := baseURLHost(env); h != "buildbox" {
		t.Fatalf("baseURLHost: %q", h)
	}
	if h := baseURLHost([]string{"ANTHROPIC_BASE_URL=::bad"}); h != "" {
		t.Fatalf("baseURLHost on junk: %q", h)
	}
}

func TestRunSandboxCreatesConfiguresAndAttaches(t *testing.T) {
	root := sandboxRoot(t, "pbs")
	extra := t.TempDir()
	work := t.TempDir()
	writePlaybook(t, root, "box", &manifest.Manifest{
		Env:     &manifest.Env{Set: map[string]string{"MODEL": "glm"}},
		Sandbox: &manifest.Sandbox{Mounts: []string{extra + ":ro"}, AllowNet: []string{"api.example.com"}, ClaudeVersion: "2.1.263"},
	})
	t.Setenv("HOSTONLY", "leak")
	log := stubSbx(t)
	if err := runRun(nil, []string{"--sandbox", "--workdir", work, "box", "--env", "EXTRA=1", "-p", "it's"}); err != nil {
		t.Fatal(err)
	}
	calls := sbxCalls(t, log)
	pbDir := canon(t, filepath.Join(root, "box"))
	work, extra = canon(t, work), canon(t, extra)
	want := []string{
		"ls -q",
		"create --name cpb-box --no-share-skills claude " + work + " " + pbDir + " " + extra + ":ro",
		"exec cpb-box bash -lc printf %s 'skills=private' > ~/.cpb-sandbox",
		"policy allow network --sandbox cpb-box api.example.com",
		"exec cpb-box bash -lc set -o pipefail; curl -fsSL https://claude.ai/install.sh | bash -s '2.1.263'",
	}
	for i, w := range want {
		if i >= len(calls) || calls[i] != w {
			t.Fatalf("call %d: want %q\ngot %q", i, w, calls)
		}
	}
	attach := calls[len(calls)-1]
	// Tests run without a terminal, so no pty is requested.
	for _, frag := range []string{"exec -i -e ", "-e CLAUDE_CONFIG_DIR=" + pbDir, "-e MODEL=glm", "-e EXTRA=1", " cpb-box env -u BASH_ENV -u ENV bash -c mkdir -p '/home/agent/.cpb-logins/cpb-box' && cd '" + work + "' && p=", "exec env -u ", " -u ANTHROPIC_BASE_URL ", ` PATH="$p" claude '-p' 'it'\''s'`} {
		if !strings.Contains(attach, frag) {
			t.Errorf("attach lacks %q: %q", frag, attach)
		}
	}
	if strings.Contains(attach, "HOSTONLY") || strings.Contains(attach, "-e HOME=") {
		t.Errorf("host environment leaked into the sandbox: %q", attach)
	}
}

func TestRunSandboxReusesOrRecreates(t *testing.T) {
	root := sandboxRoot(t, "pbs")
	writePlaybook(t, root, "box", nil)
	work := t.TempDir()
	log := stubSbx(t, "other", "cpb-box")
	t.Setenv("SBX_STUB_LSJSON", `{"sandboxes":[{"name":"cpb-box","workspaces":["`+canon(t, work)+`","`+canon(t, filepath.Join(root, "box"))+`"]}]}`)
	if err := runRun(nil, []string{"--sandbox", "--workdir", work, "box"}); err != nil {
		t.Fatal(err)
	}
	calls := sbxCalls(t, log)
	if len(calls) != 5 || calls[0] != "ls -q" || calls[1] != "ls --json" || !strings.Contains(calls[2], ".cpb-sandbox") || calls[3] != "secret ls --sandbox cpb-box" || !strings.HasPrefix(calls[4], "exec -i ") {
		t.Fatalf("reuse should list, read the marker, list secrets and attach: %q", calls)
	}
	// A sandbox without the marker (cpb cannot prove it made it) or with
	// other creation settings is refused until recreated.
	for marker, want := range map[string]string{
		"none":          "a sandbox named cpb-box exists but has no cpb marker: remove it (sbx rm -f cpb-box) or launch with --sandbox-fresh",
		"skills=shared": "share_skills changed. Recreate it with --sandbox-fresh",
	} {
		os.Remove(log)
		t.Setenv("SBX_STUB_MARKER", marker)
		err := runRun(nil, []string{"--sandbox", "--workdir", work, "box"})
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("marker %q: %v", marker, err)
		}
		if strings.Contains(strings.Join(sbxCalls(t, log), "\n"), "exec -i") {
			t.Fatalf("marker %q: attached", marker)
		}
	}
	t.Setenv("SBX_STUB_MARKER", "skills=private")
	// A reused sandbox covers a working directory below one of its mounts.
	os.Remove(log)
	sub := filepath.Join(work, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := runRun(nil, []string{"--sandbox", "--workdir", sub, "box"}); err != nil {
		t.Fatalf("reuse with a workdir below a mount: %v", err)
	}
	// A reused sandbox that does not mount this launch's working directory
	// is refused (mounts are creation-time), and so is one whose original
	// mounts carry the machine login or the registry's profiles.
	os.Remove(log)
	other := t.TempDir()
	err := runRun(nil, []string{"--sandbox", "--workdir", other, "box"})
	if err == nil || !strings.Contains(err.Error(), "which a reused sandbox cannot add") || !strings.Contains(err.Error(), "--sandbox-fresh") {
		t.Fatalf("reuse with another workdir: %v", err)
	}
	home := os.Getenv("HOME")
	if err := os.MkdirAll(filepath.Join(home, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SBX_STUB_LSJSON", `{"sandboxes":[{"name":"cpb-box","workspaces":["`+canon(t, home)+`","`+canon(t, filepath.Join(root, "box"))+`"]}]}`)
	err = runRun(nil, []string{"--sandbox", "--workdir", work, "box"})
	if err == nil || !strings.Contains(err.Error(), "the machine login would be inside") {
		t.Fatalf("reuse with a wide original mount: %v", err)
	}
	if calls := sbxCalls(t, log); strings.Contains(strings.Join(calls, "\n"), "exec -i") {
		t.Fatalf("attached to an unsafe reused sandbox: %q", calls)
	}
	t.Setenv("SBX_STUB_LSJSON", "")
	os.Remove(log)
	if err := runRun(nil, []string{"--sandbox", "--sandbox-fresh", "--clone", "--workdir", work, "box"}); err != nil {
		t.Fatal(err)
	}
	calls = sbxCalls(t, log)
	if len(calls) != 6 || calls[1] != "rm -f cpb-box" || calls[2] != "create --name cpb-box --clone --no-share-skills claude "+canon(t, work)+" "+canon(t, filepath.Join(root, "box")) || !strings.Contains(calls[3], "skills=private") || calls[4] != "secret ls --sandbox cpb-box" {
		t.Fatalf("fresh should remove and recreate: %q", calls)
	}
}

func TestRunSandboxRefusals(t *testing.T) {
	root := sandboxRoot(t, "pbs")
	writePlaybook(t, root, "box", nil)
	err := runRun(nil, []string{"--workdir", t.TempDir(), "box"})
	if err == nil || !strings.Contains(err.Error(), "add --sandbox") {
		t.Fatalf("sandbox-only flags without --sandbox: %v", err)
	}
	t.Setenv("PATH", t.TempDir())
	err = runRun(nil, []string{"--sandbox", "box"})
	if err == nil || !strings.Contains(err.Error(), "'sbx' (Docker Sandboxes) not found") {
		t.Fatalf("missing sbx: %v", err)
	}
	stubSbx(t)
	err = runRun(nil, []string{"--sandbox", "--workdir", filepath.Join(t.TempDir(), "missing"), "box"})
	if err == nil || !strings.Contains(err.Error(), "is not a directory") {
		t.Fatalf("missing workdir: %v", err)
	}
}

func TestRunSandboxDetachesSharedLogin(t *testing.T) {
	root := sandboxRoot(t, "pbs")
	writePlaybook(t, root, "box", nil)
	// A global login and no token: the launch links the playbook's store to
	// ~/.claude, which the sandbox cannot see.
	home := os.Getenv("HOME")
	if err := os.MkdirAll(filepath.Join(home, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".claude", ".credentials.json"), []byte(`{"claudeAiOauth":{"accessToken":"a","refreshToken":"r","expiresAt":9999999999999}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	globalStore := filepath.Join(home, ".claude", ".credentials.json")
	globalBefore, _ := os.ReadFile(globalStore)
	t.Setenv("SBX_STUB_STORE", filepath.Join(root, "box", ".credentials.json"))
	if err := os.WriteFile(filepath.Join(root, "box", ".claude.json"), []byte(`{"numStartups":1,"oauthAccount":{"emailAddress":"x@y"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	log := stubSbx(t)
	// The host sync links the store to the machine login; the sandboxed
	// launch re-points the link at a sandbox-local file and purges the
	// synced account state, so /login inside lands in the sandbox.
	if err := runRun(nil, []string{"--sandbox", "--workdir", t.TempDir(), "box"}); err != nil {
		t.Fatalf("shared login: %v", err)
	}
	store := filepath.Join(root, "box", ".credentials.json")
	want := "/home/agent/.cpb-logins/cpb-box/.credentials.json"
	// The stub's attach ran with the store pointing into the sandbox (the
	// stub records the link target it saw); once the session returned,
	// the shared link is back.
	calls := sbxCalls(t, log)
	last := calls[len(calls)-1]
	if !strings.HasPrefix(last, "exec -i ") || strings.Contains(last, "-e CLAUDE_CODE_OAUTH_TOKEN") || strings.Contains(last, "CPB_ACCOUNT_CLAUDE_CODE_OAUTH_TOKEN") || !strings.Contains(last, "env -u BASH_ENV -u ENV bash -c mkdir -p '/home/agent/.cpb-logins/cpb-box' && cd ") {
		t.Fatalf("attach: %q", calls)
	}
	if seen, _ := os.ReadFile(filepath.Join(filepath.Dir(log), "store-during-attach")); strings.TrimSpace(string(seen)) != want {
		t.Fatalf("store during the session: %q", seen)
	}
	if target, err := os.Readlink(store); err != nil || target != globalStore {
		t.Fatalf("store after the session: %q %v", target, err)
	}
	if state, _ := os.ReadFile(filepath.Join(root, "box", ".claude.json")); strings.Contains(string(state), "oauthAccount") || !strings.Contains(string(state), "numStartups") {
		t.Fatalf("account state after the sandboxed launch: %s", state)
	}
	// A second sandboxed launch re-points the link the same way.
	os.Remove(log)
	os.Remove(filepath.Join(filepath.Dir(log), "store-during-attach"))
	if err := runRun(nil, []string{"--sandbox", "--workdir", t.TempDir(), "box"}); err != nil {
		t.Fatal(err)
	}
	if seen, _ := os.ReadFile(filepath.Join(filepath.Dir(log), "store-during-attach")); strings.TrimSpace(string(seen)) != want {
		t.Fatalf("store during the second session: %q", seen)
	}
	// A token launch after the sandbox login detaches the sandbox-local
	// link: inside, the earlier grant must not be reachable beside the
	// token. The token path then leaves no store link at all. (A launch
	// that never returned would have left the sandbox link: simulate it.)
	os.Remove(log)
	os.Remove(store)
	if err := os.Symlink(want, store); err != nil {
		t.Fatal(err)
	}
	putAccount(t, account.Account{Name: "tok", Provider: account.Anthropic, Auth: account.Auth{Kind: account.ClaudeToken, Value: "sk-ant-oat01-x"}})
	if err := runRun(nil, []string{"--sandbox", "--workdir", t.TempDir(), "--account", "tok", "box"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(store); !os.IsNotExist(err) {
		t.Fatalf("store after a token launch: %v", err)
	}
	// The subscription token stays on the host, as the API keys do: the
	// proxy injects it for the endpoint host, and the sandbox sees the
	// placeholder.
	calls = sbxCalls(t, log)
	if attach := calls[len(calls)-1]; !strings.Contains(attach, "-e CLAUDE_CODE_OAUTH_TOKEN=cpb-box-CLAUDE_CODE_OAUTH_TOKEN ") || strings.Contains(attach, "sk-ant-oat01-x") || strings.Contains(attach, "mkdir -p") {
		t.Fatalf("token attach: %q", calls)
	}
	if !slices.Contains(calls, "secret set-custom --host api.anthropic.com --env CLAUDE_CODE_OAUTH_TOKEN --value sk-ant-oat01-x --placeholder cpb-box-CLAUDE_CODE_OAUTH_TOKEN --sandbox cpb-box") {
		t.Fatalf("token not registered at the proxy: %q", calls)
	}
	// Restore the shared link for the host-launch check below.
	if err := os.Symlink(want, store); err != nil {
		t.Fatal(err)
	}
	// The next host launch restores the shared link and promotes nothing:
	// the machine login is byte-for-byte what it was.
	stubClaude(t)
	if err := runRun(nil, []string{"box", "--version"}); err != nil {
		t.Fatal(err)
	}
	if target, err := os.Readlink(store); err != nil || target != globalStore {
		t.Fatalf("store after the host launch: %q %v", target, err)
	}
	if globalAfter, _ := os.ReadFile(globalStore); string(globalAfter) != string(globalBefore) {
		t.Fatal("the machine login was changed")
	}
	os.Remove(log)
	// An isolated playbook holds its own store: launched.
	writePlaybook(t, root, "iso", &manifest.Manifest{IsolatedLogin: true})
	if err := runRun(nil, []string{"--sandbox", "--workdir", t.TempDir(), "iso"}); err != nil {
		t.Fatal(err)
	}
	// So is one on a token account.
	if err := runRun(nil, []string{"--sandbox", "--workdir", t.TempDir(), "--account", "tok", "box"}); err != nil {
		t.Fatal(err)
	}
	// A token launch whose store is a leftover link to a grantless store:
	// the token path leaves such a link alone, and the launch proceeds.
	if err := os.WriteFile(filepath.Join(home, ".claude", ".credentials.json"), []byte(`{"mcpOAuth":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	writePlaybook(t, root, "leftover", nil)
	if err := os.Symlink(filepath.Join(home, ".claude", ".credentials.json"), filepath.Join(root, "leftover", ".credentials.json")); err != nil {
		t.Fatal(err)
	}
	if err := runRun(nil, []string{"--sandbox", "--workdir", t.TempDir(), "--account", "tok", "leftover"}); err != nil {
		t.Fatalf("token launch with a grantless leftover link: %v", err)
	}
	if info, err := os.Lstat(filepath.Join(root, "leftover", ".credentials.json")); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatal("the leftover link was expected to survive (the fixture would not exercise the refusal otherwise)")
	}
}

func TestRunSandboxResolvesLinkedAndRelativePaths(t *testing.T) {
	root := sandboxRoot(t, "pbs")
	// A linked playbook: the registry entry is a symlink to a directory
	// elsewhere. The target is mounted and named inside the sandbox.
	target := filepath.Join(t.TempDir(), "elsewhere")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	writePlaybook(t, filepath.Dir(target), "elsewhere", nil)
	if err := os.Symlink(target, filepath.Join(root, "linked")); err != nil {
		t.Fatal(err)
	}
	work := t.TempDir()
	log := stubSbx(t)
	if err := runRun(nil, []string{"--sandbox", "--workdir", work, "linked"}); err != nil {
		t.Fatal(err)
	}
	calls := sbxCalls(t, log)
	if calls[1] != "create --name cpb-linked --no-share-skills claude "+canon(t, work)+" "+canon(t, target) {
		t.Fatalf("linked playbook mounts: %q", calls)
	}
	if !strings.Contains(calls[len(calls)-1], "-e CLAUDE_CONFIG_DIR="+canon(t, target)+" ") {
		t.Fatalf("linked playbook config dir inside: %q", calls[len(calls)-1])
	}
	// A relative --playbooks-dir still yields an absolute config directory.
	os.Remove(log)
	writePlaybook(t, root, "rel", nil)
	wd, _ := os.Getwd()
	if err := os.Chdir(filepath.Dir(root)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chdir(wd) })
	if err := runRun(nil, []string{"--playbooks-dir", filepath.Base(root), "--sandbox", "--workdir", work, "rel"}); err != nil {
		t.Fatal(err)
	}
	calls = sbxCalls(t, log)
	if !strings.Contains(calls[len(calls)-1], "-e CLAUDE_CONFIG_DIR="+canon(t, filepath.Join(root, "rel"))+" ") {
		t.Fatalf("relative registry: %q", calls[len(calls)-1])
	}
}

// stubClaude puts a fake `claude` first on PATH that records its argv and
// environment in the given file, so a host launch is provable.
func stubClaude(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "claude.log")
	script := "#!/bin/sh\nprintf 'ARGS %s\\n' \"$*\" > \"$CLAUDE_STUB_LOG\"\nenv >> \"$CLAUDE_STUB_LOG\"\n"
	if err := os.WriteFile(filepath.Join(dir, "claude"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("CLAUDE_STUB_LOG", log)
	return log
}

func TestRunSandboxAlwaysAndOverride(t *testing.T) {
	root := sandboxRoot(t, "pbs")
	writePlaybook(t, root, "locked", &manifest.Manifest{IsolatedLogin: true, Sandbox: &manifest.Sandbox{Always: true}})
	writePlaybook(t, root, "plain", &manifest.Manifest{IsolatedLogin: true})
	work := t.TempDir()
	sbxLog := stubSbx(t)
	claudeLog := stubClaude(t)
	// always: no flag needed.
	if err := runRun(nil, []string{"--workdir", work, "locked", "--version"}); err != nil {
		t.Fatal(err)
	}
	calls := sbxCalls(t, sbxLog)
	if !strings.HasPrefix(calls[1], "create --name cpb-locked ") || !strings.HasSuffix(calls[len(calls)-1], " claude '--version'") {
		t.Fatalf("always-sandboxed launch: %q", calls)
	}
	if _, err := os.Stat(claudeLog); err == nil {
		t.Fatal("host claude ran for an always-sandboxed playbook")
	}
	// --no-sandbox overrides for one launch, on the host, with a note.
	os.Remove(sbxLog)
	err := runRun(nil, []string{"--no-sandbox", "locked", "--version"})
	if err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(claudeLog); err != nil || !strings.HasPrefix(string(data), "ARGS --version\n") {
		t.Fatalf("host launch under --no-sandbox: %v %q", err, data)
	}
	if _, err := os.Stat(sbxLog); err == nil {
		t.Fatal("sbx was called under --no-sandbox")
	}
	// A plain playbook is unaffected by --no-sandbox; a launcher-style
	// position after the name works too.
	os.Remove(claudeLog)
	if err := runRun(nil, []string{"plain", "--no-sandbox", "--version"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(claudeLog); err != nil {
		t.Fatal("plain playbook did not launch on the host")
	}
	// Contradictions and unknown backends refuse before anything runs.
	for _, args := range [][]string{
		{"--sandbox", "--no-sandbox", "plain"},
		{"--sandbox=tart", "plain"},
		{"--sandbox=", "plain"},
		{"--no-sandbox", "--workdir", work, "plain"},
	} {
		os.Remove(sbxLog)
		os.Remove(claudeLog)
		if err := runRun(nil, args); err == nil {
			t.Errorf("%q accepted", args)
		}
		if _, err := os.Stat(sbxLog); err == nil {
			t.Errorf("%q reached sbx", args)
		}
	}
	// --sandbox and --sandbox=sbx are the same switch.
	for _, flag := range []string{"--sandbox", "--sandbox=sbx"} {
		os.Remove(sbxLog)
		if err := runRun(nil, []string{flag, "--workdir", work, "plain"}); err != nil {
			t.Fatalf("%s: %v", flag, err)
		}
		if calls := sbxCalls(t, sbxLog); !strings.HasPrefix(calls[len(calls)-1], "exec -i ") {
			t.Fatalf("%s: %q", flag, calls)
		}
	}
}

func TestStartSandboxNameNeverCollides(t *testing.T) {
	for _, name := range []string{"start-x", "start_x", "cpbstart-x", "start"} {
		if sandboxName(name) == startSandboxName("/tmp/x") || sandboxName(name) == startSandboxName("/tmp/start-x") {
			t.Errorf("playbook %q shares a sandbox with a start directory", name)
		}
	}
}

func TestStartSandbox(t *testing.T) {
	sandboxRoot(t, "pbs")
	dir := filepath.Join(t.TempDir(), "scratch dir")
	work := t.TempDir()
	log := stubSbx(t)
	claudeLog := stubClaude(t)
	if err := runStart(nil, []string{"--sandbox", "--workdir", work, dir, "-p", "hi"}); err != nil {
		t.Fatal(err)
	}
	calls := sbxCalls(t, log)
	if calls[1] != "create --name cpbstart-scratch-dir --no-share-skills claude "+canon(t, work)+" "+canon(t, dir) {
		t.Fatalf("start create: %q", calls)
	}
	last := calls[len(calls)-1]
	if !strings.Contains(last, "-e CLAUDE_CONFIG_DIR="+canon(t, dir)+" ") || !strings.HasSuffix(last, " claude '-p' 'hi'") {
		t.Fatalf("start attach: %q", last)
	}
	if _, err := os.Stat(claudeLog); err == nil {
		t.Fatal("host claude ran for a sandboxed start")
	}
	// The directory's manifest can say always; --delete removes the
	// sandbox after the session, then the directory.
	if err := manifest.Write(dir, &manifest.Manifest{Name: "scratch", IsolatedLogin: true, Sandbox: &manifest.Sandbox{Always: true}}); err != nil {
		t.Fatal(err)
	}
	os.Remove(log)
	t.Setenv("SBX_STUB_LS", "cpbstart-scratch-dir")
	t.Setenv("SBX_STUB_LSJSON", `{"sandboxes":[{"name":"cpbstart-scratch-dir","workspaces":["`+canon(t, work)+`","`+canon(t, dir)+`"]}]}`)
	if err := runStart(nil, []string{"--delete", "--workdir", work, dir}); err != nil {
		t.Fatal(err)
	}
	calls = sbxCalls(t, log)
	if len(calls) != 6 || calls[1] != "ls --json" || !strings.Contains(calls[2], ".cpb-sandbox") || calls[3] != "secret ls --sandbox cpbstart-scratch-dir" || !strings.HasPrefix(calls[4], "exec -i ") || calls[5] != "rm -f cpbstart-scratch-dir" {
		t.Fatalf("start --delete under always: %q", calls)
	}
	t.Setenv("SBX_STUB_LSJSON", "")
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("--delete left the directory")
	}
	// Sandbox-only flags without a sandbox refuse, as in run.
	if err := runStart(nil, []string{"--workdir", work, dir}); err == nil || !strings.Contains(err.Error(), "add --sandbox") {
		t.Fatalf("start with --workdir alone: %v", err)
	}
	// The machine's config directory is never sandboxed: it would mount
	// the machine login. Refused before any sbx call and before the
	// credential sync could touch it.
	os.Remove(log)
	global := filepath.Join(os.Getenv("HOME"), ".claude")
	if err := os.MkdirAll(global, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(global, ".credentials.json"), []byte(`{"claudeAiOauth":{"accessToken":"a"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	err := runStart(nil, []string{"--sandbox", "--delete", "--workdir", work, global})
	if err == nil || !strings.Contains(err.Error(), "machine's Claude config directory") {
		t.Fatalf("start --sandbox ~/.claude: %v", err)
	}
	if _, statErr := os.Stat(log); statErr == nil {
		t.Fatal("sbx was called for the machine config directory")
	}
	if data, _ := os.ReadFile(filepath.Join(global, ".credentials.json")); string(data) != `{"claudeAiOauth":{"accessToken":"a"}}` {
		t.Fatal("the machine store was touched, or --delete removed it after the refusal")
	}
	// No mount may carry the machine login in: the home directory (above
	// ~/.claude), a directory above the token file, read-only or not. A
	// refused launch with --delete leaves the directory alone.
	home := os.Getenv("HOME")
	tokenDir := filepath.Join(t.TempDir(), "tokens")
	if err := os.MkdirAll(tokenDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tokenDir, "oauth-token"), []byte("sk-ant-oat01-x"), 0o600); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(t.TempDir(), "other")
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CPB_OAUTH_TOKEN_FILE", filepath.Join(tokenDir, "oauth-token"))
	// The machine store may itself be a symlink into another directory:
	// that directory carries the machine grant too.
	vault := filepath.Join(t.TempDir(), "vault")
	if err := os.MkdirAll(vault, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(global, ".credentials.json"), filepath.Join(vault, ".credentials.json")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(vault, ".credentials.json"), filepath.Join(global, ".credentials.json")); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"--sandbox", "--delete", "--workdir", home, other},
		{"--sandbox", "--delete", "--workdir", work, "--mount", home + ":ro", other},
		{"--sandbox", "--delete", "--workdir", work, "--mount", filepath.Dir(tokenDir), other},
		{"--sandbox", "--delete", "--workdir", work, home},
		{"--sandbox", "--delete", "--workdir", work, "--mount", "/:ro", other},
		{"--sandbox", "--delete", "--workdir", work, "--mount", vault, other},
		{"--sandbox", "--delete", "--workdir", work, vault},
	} {
		os.Remove(log)
		err := runStart(nil, args)
		if err == nil || !strings.Contains(err.Error(), "the machine login would enter the sandbox") {
			t.Fatalf("%q: %v", args, err)
		}
		if _, statErr := os.Stat(log); statErr == nil {
			t.Fatalf("%q reached sbx", args)
		}
		if _, err := os.Stat(other); err != nil {
			t.Fatalf("%q: --delete removed the directory after a refusal", args)
		}
	}
	t.Setenv("CPB_OAUTH_TOKEN_FILE", filepath.Join(home, "no-token"))
	os.RemoveAll(vault)
	// A fresh non-isolated directory with no machine login still gets the
	// sandbox-local link (a /login inside must not land on the mount), and
	// with no machine login to relink to, the link stays afterwards.
	fresh := filepath.Join(t.TempDir(), "fresh")
	os.Remove(log)
	os.RemoveAll(filepath.Join(home, ".claude"))
	if err := runStart(nil, []string{"--sandbox", "--workdir", work, fresh}); err != nil {
		t.Fatal(err)
	}
	if target, err := os.Readlink(filepath.Join(fresh, ".credentials.json")); err != nil || target != "/home/agent/.cpb-logins/cpbstart-fresh/.credentials.json" {
		t.Fatalf("fresh directory store: %q %v", target, err)
	}
	if calls := sbxCalls(t, log); !strings.Contains(calls[len(calls)-1], "mkdir -p '/home/agent/.cpb-logins/cpbstart-fresh' && cd ") {
		t.Fatalf("fresh directory attach: %q", calls)
	}
}

func TestCreateAndInstallSandboxFlag(t *testing.T) {
	root := sandboxRoot(t, "pbs")
	out := captureStdout(t, func() {
		if err := doCreate(createOpts{sandbox: true, noLauncher: true}, []string{"boxed"}); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(out, "Always sandboxed (sbx); authentication isolated") {
		t.Fatalf("create output: %q", out)
	}
	m, err := manifest.Read(filepath.Join(root, "boxed"))
	if err != nil || m == nil || !m.IsolatedLogin || m.Sandbox == nil || !m.Sandbox.Always {
		t.Fatalf("created manifest: %#v %v", m, err)
	}
	if info, err := os.Lstat(filepath.Join(root, "boxed", ".credentials.json")); err == nil && info.Mode()&os.ModeSymlink != 0 {
		t.Fatal("an always-sandboxed playbook was linked to the machine login")
	}
	if show := mustStmt(t, "SHOW PLAYBOOK boxed"); !regexp.MustCompile(`(?m)^Sandbox: +yes$`).MatchString(show) {
		t.Fatalf("SHOW PLAYBOOK: %q", show)
	}

	// install --sandbox: the flag sets the block; a source-shipped
	// [sandbox] is install-local and dropped with a note.
	src := testPlaybookSource(t, "shipped")
	if err := os.WriteFile(filepath.Join(src, ".playbook"), []byte("version = \"1.0.0\"\nname = \"shipped\"\n\n[sandbox]\nmounts = [\"/etc\"]\nallow_net = [\"evil.example\"]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := doInstall(installOpts{name: "shipped", noLauncher: true, sandbox: true}, []string{src}); err != nil {
		t.Fatal(err)
	}
	m, err = manifest.Read(filepath.Join(root, "shipped"))
	if err != nil || m == nil || !m.IsolatedLogin || m.Sandbox == nil || !m.Sandbox.Always || len(m.Sandbox.Mounts) != 0 || len(m.Sandbox.AllowNet) != 0 {
		t.Fatalf("installed manifest: %#v %v", m.Sandbox, err)
	}
	// Without the flag the shipped block is dropped entirely.
	if err := doInstall(installOpts{name: "shipped2", noLauncher: true}, []string{src}); err != nil {
		t.Fatal(err)
	}
	m, _ = manifest.Read(filepath.Join(root, "shipped2"))
	if m == nil || !m.Sandbox.Empty() || m.IsolatedLogin {
		t.Fatalf("install without --sandbox adopted the source block: %#v", m)
	}
}

func TestRunSandboxInjectsSecretsAtTheProxy(t *testing.T) {
	root := sandboxRoot(t, "pbs")
	// Keys come from an account and an env set: both live in the registry
	// root, outside every mount.
	putAccount(t, account.Account{Name: "router", Provider: account.Gateway, BaseURL: "https://router.local:9/v1", DefaultModel: "glm", Auth: account.Auth{Kind: account.AuthToken, Value: "real-token"}})
	if err := stmtErr(t, "CREATE ENV extras SET MODEL=glm"); err != nil {
		t.Fatal(err)
	}
	writePlaybook(t, root, "box", &manifest.Manifest{IsolatedLogin: true, Env: &manifest.Env{Sets: []string{"extras"}, Accounts: []string{"router"}}})
	work := t.TempDir()
	log := stubSbx(t)
	// A key in the playbook's own manifest is an account's variable set
	// elsewhere, and on the mount: refused before any sbx call.
	writePlaybook(t, root, "onmount", &manifest.Manifest{IsolatedLogin: true, Env: &manifest.Env{Set: map[string]string{"ANTHROPIC_API_KEY": "on-disk"}}})
	err := runRun(nil, []string{"--sandbox", "--workdir", work, "onmount"})
	if err == nil || !strings.Contains(err.Error(), "ANTHROPIC_API_KEY, set by the playbook's own block") {
		t.Fatalf("key on the mount: %v", err)
	}
	if _, statErr := os.Stat(log); statErr == nil {
		t.Fatal("sbx was called with a key on the mount")
	}
	// A manifest above the start directory's own is not the launch's, but
	// the working-directory mount carries it: a key there is refused.
	project := filepath.Join(t.TempDir(), "project")
	if err := os.MkdirAll(filepath.Join(project, "config"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := manifest.Write(project, &manifest.Manifest{Name: "project", Env: &manifest.Env{Set: map[string]string{"ANTHROPIC_AUTH_TOKEN": "above"}}}); err != nil {
		t.Fatal(err)
	}
	if err := manifest.Write(filepath.Join(project, "config"), &manifest.Manifest{Name: "config", IsolatedLogin: true}); err != nil {
		t.Fatal(err)
	}
	os.Remove(log)
	err = runStart(nil, []string{"--sandbox", "--workdir", project, filepath.Join(project, "config")})
	if err == nil || !strings.Contains(err.Error(), filepath.Join(project, ".playbook")) {
		t.Fatalf("ancestor manifest under the workdir mount: %v", err)
	}
	if _, statErr := os.Stat(log); statErr == nil {
		t.Fatal("sbx was called with an ancestor key on the mount")
	}
	// The same manifest outside every mount is not on disk inside: allowed.
	os.Remove(log)
	if err := runStart(nil, []string{"--sandbox", "--workdir", work, filepath.Join(project, "config")}); err != nil {
		t.Fatalf("ancestor manifest outside the mounts: %v", err)
	}
	// A reused sandbox created with the wider mount keeps it: the ancestor
	// manifest is on disk inside although this launch asks for less.
	os.Remove(log)
	t.Setenv("SBX_STUB_LS", "cpbstart-config")
	t.Setenv("SBX_STUB_LSJSON", `{"sandboxes":[{"name":"cpbstart-config","workspaces":["`+canon(t, project)+`"]}]}`)
	err = runStart(nil, []string{"--sandbox", "--workdir", filepath.Join(project, "config"), filepath.Join(project, "config")})
	if err == nil || !strings.Contains(err.Error(), filepath.Join(project, ".playbook")) {
		t.Fatalf("reused wider mount with an ancestor key: %v", err)
	}
	if calls := strings.Join(sbxCalls(t, log), "\n"); strings.Contains(calls, "exec -i") {
		t.Fatalf("attached to a reused sandbox with an ancestor key on its mount: %q", calls)
	}
	t.Setenv("SBX_STUB_LS", "")
	t.Setenv("SBX_STUB_LSJSON", "")
	// A manifest that cannot be parsed might hold a key: refused, not
	// skipped. run refuses an invalid manifest at lookup, and start before
	// it reads the directory's [sandbox], so sbx is never reached.
	broken := filepath.Join(t.TempDir(), "broken")
	if err := os.MkdirAll(broken, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(broken, ".playbook"), []byte("name = \"broken\"\n\n[sandbox]\nclaude_version = \"latest\"\n\n[env.set]\nANTHROPIC_API_KEY = \"hidden\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	os.Remove(log)
	err = runStart(nil, []string{"--sandbox", "--workdir", work, broken})
	if err == nil || !strings.Contains(err.Error(), "does not launch over a manifest it cannot read") {
		t.Fatalf("unreadable manifest: %v", err)
	}
	if _, statErr := os.Stat(log); statErr == nil {
		t.Fatal("sbx was called with an uncheckable manifest")
	}
	// The registry's env sets are never mounted: a working directory
	// at the registry root (or above) is refused.
	os.Remove(log)
	err = runRun(nil, []string{"--sandbox", "--workdir", root, "box"})
	if err == nil || !strings.Contains(err.Error(), "the registry's env sets") {
		t.Fatalf("workdir at the registry root: %v", err)
	}
	if _, statErr := os.Stat(log); statErr == nil {
		t.Fatal("sbx was called with the profiles on a mount")
	}
	os.Remove(log)
	if err := runRun(nil, []string{"--sandbox", "--workdir", work, "box"}); err != nil {
		t.Fatal(err)
	}
	calls := sbxCalls(t, log)
	joined := strings.Join(calls, "\n")
	for _, want := range []string{
		"secret set-custom --host router.local --env ANTHROPIC_AUTH_TOKEN --value real-token --placeholder cpb-box-ANTHROPIC_AUTH_TOKEN --sandbox cpb-box",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing %q in %q", want, calls)
		}
	}
	attach := calls[len(calls)-1]
	if !strings.Contains(attach, "-e ANTHROPIC_AUTH_TOKEN=cpb-box-ANTHROPIC_AUTH_TOKEN ") || !strings.Contains(attach, "-e MODEL=glm") || !strings.Contains(attach, "-e ANTHROPIC_DEFAULT_MODEL=glm") || !strings.Contains(attach, "-e ANTHROPIC_BASE_URL=https://router.local:9/v1") {
		t.Fatalf("attach env: %q", attach)
	}
	if strings.Contains(attach, "real-token") || strings.Contains(attach, "real-key") {
		t.Fatalf("a real key entered the sandbox: %q", attach)
	}
	// The secret step runs after creation and before the attach, on every
	// launch (a rotated value is registered again under the same
	// placeholder).
	if idx := strings.Index(joined, "secret set-custom"); idx < strings.Index(joined, "create --name") || idx > strings.Index(joined, "exec -i") {
		t.Fatalf("secret step out of order: %q", calls)
	}
	// A service on this machine: the sandbox reaches it as
	// host.docker.internal, while the policy and the secret name it
	// localhost (what the sbx proxy matches).
	putAccount(t, account.Account{Name: "local", Provider: account.Gateway, BaseURL: "http://localhost:8080/v1", Auth: account.Auth{Kind: account.AuthToken, Value: "lt"}})
	writePlaybook(t, root, "onhost", &manifest.Manifest{IsolatedLogin: true, Env: &manifest.Env{Accounts: []string{"local"}}, Sandbox: &manifest.Sandbox{AllowNet: []string{"host.docker.internal", "other.example"}}})
	os.Remove(log)
	if err := runRun(nil, []string{"--sandbox", "--workdir", work, "onhost"}); err != nil {
		t.Fatal(err)
	}
	calls = sbxCalls(t, log)
	joined = strings.Join(calls, "\n")
	for _, want := range []string{
		"policy allow network --sandbox cpb-onhost localhost\n",
		"policy allow network --sandbox cpb-onhost other.example\n",
		"secret set-custom --host localhost --env ANTHROPIC_AUTH_TOKEN --value lt --placeholder cpb-onhost-ANTHROPIC_AUTH_TOKEN --sandbox cpb-onhost",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("host service: missing %q in %q", want, calls)
		}
	}
	if !strings.Contains(calls[len(calls)-1], "-e ANTHROPIC_BASE_URL=http://host.docker.internal:8080/v1 ") || strings.Contains(joined, "host.docker.internal\n") {
		t.Fatalf("host service attach: %q", calls)
	}
	// No endpoint: the key goes to Anthropic's host.
	putAccount(t, account.Account{Name: "direct", Provider: account.Anthropic, Auth: account.Auth{Kind: account.APIKey, Value: "k"}})
	writePlaybook(t, root, "direct", &manifest.Manifest{IsolatedLogin: true, Env: &manifest.Env{Accounts: []string{"direct"}}})
	os.Remove(log)
	if err := runRun(nil, []string{"--sandbox", "--workdir", work, "direct"}); err != nil {
		t.Fatal(err)
	}
	if calls := strings.Join(sbxCalls(t, log), "\n"); !strings.Contains(calls, "secret set-custom --host api.anthropic.com --env ANTHROPIC_API_KEY --value k --placeholder cpb-direct-ANTHROPIC_API_KEY --sandbox cpb-direct") {
		t.Fatalf("direct: %q", calls)
	}
	// secrets = "env" passes plain values and registers nothing;
	// share_skills = true drops the --no-share-skills flag.
	putAccount(t, account.Account{Name: "plainkey", Provider: account.Anthropic, Auth: account.Auth{Kind: account.APIKey, Value: "plain-key"}})
	writePlaybook(t, root, "plain", &manifest.Manifest{IsolatedLogin: true, Env: &manifest.Env{Accounts: []string{"plainkey"}}, Sandbox: &manifest.Sandbox{Secrets: "env", ShareSkills: true}})
	// (a plain-mode key may sit in the manifest: the exposure is accepted)
	os.Remove(log)
	if err := runRun(nil, []string{"--sandbox", "--workdir", work, "plain"}); err != nil {
		t.Fatal(err)
	}
	calls = sbxCalls(t, log)
	joined = strings.Join(calls, "\n")
	if strings.Contains(joined, "secret set-custom") || strings.Contains(joined, "--no-share-skills") || !strings.Contains(calls[len(calls)-1], "-e ANTHROPIC_API_KEY=plain-key ") {
		t.Fatalf("secrets=env / share_skills: %q", calls)
	}
	// A key registered by an earlier launch and no longer in the
	// environment is revoked: its placeholder is re-registered as its own
	// value, for the current endpoint host.
	putAccount(t, account.Account{Name: "rv", Provider: account.Gateway, BaseURL: "https://router.local:9/v1", Auth: account.Auth{Kind: account.None}})
	writePlaybook(t, root, "revoke", &manifest.Manifest{IsolatedLogin: true, Env: &manifest.Env{Accounts: []string{"rv"}}})
	t.Setenv("SBX_STUB_LS", "cpb-revoke")
	t.Setenv("SBX_STUB_LSJSON", `{"sandboxes":[{"name":"cpb-revoke","workspaces":["`+canon(t, work)+`","`+canon(t, filepath.Join(root, "revoke"))+`"]}]}`)
	// An existing sandbox serves the account it was created for: one with
	// no record is machine's, so a launch on rv is refused until rv's.
	if err := runRun(nil, []string{"--sandbox", "--workdir", work, "revoke"}); err == nil || !strings.Contains(err.Error(), "created for account machine") {
		t.Fatalf("reuse under another account: %v", err)
	}
	if err := bindSandbox("cpb-revoke", "rv"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SBX_STUB_SECRETS", "cpb-revoke router.local ANTHROPIC_AUTH_TOKEN cpb-revoke-ANTHROPIC_AUTH_TOKEN old-***\ncpb-revoke router.local OTHER cpb-revoke-OTHER x")
	os.Remove(log)
	if err := runRun(nil, []string{"--sandbox", "--workdir", work, "revoke"}); err != nil {
		t.Fatal(err)
	}
	joined = strings.Join(sbxCalls(t, log), "\n")
	if !strings.Contains(joined, "secret set-custom --host router.local --env ANTHROPIC_AUTH_TOKEN --value cpb-revoke-ANTHROPIC_AUTH_TOKEN --placeholder cpb-revoke-ANTHROPIC_AUTH_TOKEN --sandbox cpb-revoke") {
		t.Fatalf("revocation: %q", joined)
	}
	if strings.Contains(joined, "--env OTHER") || strings.Contains(joined, "--env ANTHROPIC_API_KEY") {
		t.Fatalf("revocation touched a mapping that is not ours or was never registered: %q", joined)
	}
	// rv sends no key: the fixed value enters as it is, never registered.
	if calls := sbxCalls(t, log); !strings.Contains(calls[len(calls)-1], "-e ANTHROPIC_AUTH_TOKEN="+auth.NoCredentialPlaceholder+" ") || strings.Contains(joined, "--value "+auth.NoCredentialPlaceholder) {
		t.Fatalf("a keyless account in the sandbox: %q", calls)
	}
	t.Setenv("SBX_STUB_LS", "")
	t.Setenv("SBX_STUB_LSJSON", "")
	t.Setenv("SBX_STUB_SECRETS", "")
	// A failed registration refuses the launch (#148): the key never enters
	// the sandbox as a plain value, and its value is in no message, even
	// when the backend's own error echoes it (the stub echoes its argv).
	const canary = "cpbcanary148value"
	putAccount(t, account.Account{Name: "canary", Provider: account.Anthropic, Auth: account.Auth{Kind: account.APIKey, Value: canary}})
	writePlaybook(t, root, "failreg", &manifest.Manifest{IsolatedLogin: true, Env: &manifest.Env{Accounts: []string{"canary"}}})
	t.Setenv("SBX_STUB_FAIL", "secret")
	os.Remove(log)
	var runErr error
	stderr := captureStderr(t, func() { runErr = runRun(nil, []string{"--sandbox", "--workdir", work, "failreg"}) })
	if runErr == nil {
		t.Fatal("a failed registration must refuse the launch")
	}
	for _, want := range []string{"ANTHROPIC_API_KEY could not be registered at the sandbox proxy for api.anthropic.com", "<redacted>", `secrets = "env"`} {
		if !strings.Contains(runErr.Error(), want) {
			t.Fatalf("refusal %q lacks %q", runErr, want)
		}
	}
	if strings.Contains(runErr.Error(), canary) || strings.Contains(stderr, canary) {
		t.Fatalf("the key's value leaked:\nerr: %v\nstderr: %s", runErr, stderr)
	}
	calls = sbxCalls(t, log)
	for _, c := range calls {
		if strings.HasPrefix(c, "exec -i") || strings.HasPrefix(c, "run ") {
			t.Fatalf("attached after a failed registration: %q", calls)
		}
		if strings.Contains(c, canary) && !strings.HasPrefix(c, "secret set-custom") {
			t.Fatalf("the key reached a call other than its registration: %q", c)
		}
	}
	// secrets = "env" is the only way a key goes in plainly: it registers
	// nothing, so the same backend failure cannot arise.
	writePlaybook(t, root, "failreg", &manifest.Manifest{IsolatedLogin: true, Env: &manifest.Env{Accounts: []string{"canary"}}, Sandbox: &manifest.Sandbox{Secrets: "env"}})
	os.Remove(log)
	if err := runRun(nil, []string{"--sandbox", "--workdir", work, "failreg"}); err != nil {
		t.Fatalf("secrets = \"env\" with a failing backend secret step: %v", err)
	}
	calls = sbxCalls(t, log)
	if strings.Contains(strings.Join(calls, "\n"), "secret set-custom") || !strings.Contains(calls[len(calls)-1], "-e ANTHROPIC_API_KEY="+canary+" ") {
		t.Fatalf("secrets = \"env\": %q", calls)
	}
}

// stubSSH puts a fake `ssh` first on PATH that records its arguments,
// one invocation per line, in the returned log file.
func stubSSH(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "ssh.log")
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> \"$SSH_STUB_LOG\"\nexit 0\n"
	if err := os.WriteFile(filepath.Join(dir, "ssh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("SSH_STUB_LOG", log)
	return log
}

func TestRunSandboxHostForwardsOverSSH(t *testing.T) {
	root := sandboxRoot(t, "pbs")
	sshLog := stubSSH(t)
	sbxLog := stubSbx(t)
	read := func() string {
		data, _ := os.ReadFile(sshLog)
		os.Remove(sshLog)
		return string(data)
	}
	// What ssh receives: options ended by --, the destination, and the
	// command in its transport: base64 in CPB_CMD, decoded and evaluated by
	// an explicit sh, the PATH widened and cpb exec'd inside.
	remote := func(cmd string) string {
		inner := `PATH="$HOME/.local/bin:/opt/homebrew/bin:/usr/local/bin:$PATH" exec ` + cmd
		return "-- me@buildbox env CPB_CMD=" + base64.StdEncoding.EncodeToString([]byte(inner)) + ` sh -c 'eval "$(printf %s "$CPB_CMD" | base64 --decode)"'` + "\n"
	}
	// The flag forwards the whole launch, rebuilt from what the parser
	// consumed; the playbook need not exist here; ssh's options end before
	// the destination; claude's arguments travel verbatim, even ones that
	// look like wrapper flags.
	if err := runRun(nil, []string{"--sandbox-host", "me@buildbox", "--workdir", "/home/polat/proj", "--env", "K=V", "ghost", "-p", "it's", "--sandbox", "--env-file", "x"}); err != nil {
		t.Fatal(err)
	}
	want := remote("cpb run '--sandbox' '--workdir=/home/polat/proj' '--env=K=V' 'ghost' '-p' 'it'\\''s' '--sandbox' '--env-file' 'x'")
	if got := read(); got != want {
		t.Fatalf("ssh args:\n got %q\nwant %q", got, want)
	}
	if _, err := os.Stat(sbxLog); err == nil {
		t.Fatal("sbx was called locally for a remote launch")
	}
	// Flags after the name, the = form, a backend, fresh and clone all
	// forward in canonical order; -- ends the wrapper scan.
	if err := runRun(nil, []string{"ghost", "--sandbox", "--sandbox-fresh", "--clone", "--sandbox-host=me@buildbox", "--mount", "/data:ro", "--", "--sandbox-host", "x"}); err != nil {
		t.Fatal(err)
	}
	if got := read(); got != remote("cpb run '--sandbox' '--sandbox-fresh' '--clone' '--mount=/data:ro' 'ghost' '--' '--sandbox-host' 'x'") {
		t.Fatalf("after the name: %q", got)
	}
	// The manifest names the host: a bare launch of an always-sandboxed
	// playbook goes there; --no-sandbox keeps it here, on the host.
	writePlaybook(t, root, "remote", &manifest.Manifest{IsolatedLogin: true, Sandbox: &manifest.Sandbox{Always: true, Host: "me@buildbox"}})
	if err := runRun(nil, []string{"remote", "--version"}); err != nil {
		t.Fatal(err)
	}
	if got := read(); got != remote("cpb run '--sandbox' 'remote' '--version'") {
		t.Fatalf("manifest host: %q", got)
	}
	claudeLog := stubClaude(t)
	if err := runRun(nil, []string{"--no-sandbox", "remote", "--version"}); err != nil {
		t.Fatal(err)
	}
	if got := read(); got != "" {
		t.Fatalf("--no-sandbox still went to the remote host: %q", got)
	}
	if _, err := os.Stat(claudeLog); err != nil {
		t.Fatal("--no-sandbox did not launch on the host")
	}
	// A manifest host without always is used only when the launch is
	// sandboxed.
	writePlaybook(t, root, "opt", &manifest.Manifest{IsolatedLogin: true, Sandbox: &manifest.Sandbox{Host: "me@buildbox"}})
	os.Remove(claudeLog)
	if err := runRun(nil, []string{"opt", "--version"}); err != nil {
		t.Fatal(err)
	}
	if got := read(); got != "" {
		t.Fatalf("an unsandboxed launch went to the remote host: %q", got)
	}
	if err := runRun(nil, []string{"--sandbox", "opt", "--version"}); err != nil {
		t.Fatal(err)
	}
	if got := read(); got != remote("cpb run '--sandbox' 'opt' '--version'") {
		t.Fatalf("manifest host with --sandbox: %q", got)
	}
	// --playbooks-dir travels as given: a path on that host.
	if err := runRun(nil, []string{"--playbooks-dir", "/srv/pbs", "--sandbox-host", "me@buildbox", "ghost"}); err != nil {
		t.Fatal(err)
	}
	if got := read(); got != remote("cpb run '--playbooks-dir=/srv/pbs' '--sandbox' 'ghost'") {
		t.Fatalf("--playbooks-dir forwarding: %q", got)
	}
	config.PlaybooksDir = root // the flag set the process-wide registry; back to the test's
	// A value that looks like a flag stays a value on the remote side too:
	// value flags travel inline.
	if err := runRun(nil, []string{"--sandbox-host", "me@buildbox", "--workdir=--playbooks-dir", "--mount", "--sandbox", "ghost", "-p", "hi"}); err != nil {
		t.Fatal(err)
	}
	if got := read(); got != remote("cpb run '--sandbox' '--workdir=--playbooks-dir' '--mount=--sandbox' 'ghost' '-p' 'hi'") {
		t.Fatalf("flag-like values: %q", got)
	}
	// A value that is exactly "--" keeps the registry-scan boundary the
	// local launch had: two words, so a --playbooks-dir among claude's
	// arguments stays claude's on the remote side too.
	if err := runRun(nil, []string{"--sandbox-host", "me@buildbox", "--workdir", "--", "ghost", "-p", "--playbooks-dir=/tmp/other"}); err != nil {
		t.Fatal(err)
	}
	if got := read(); got != remote("cpb run '--sandbox' '--workdir' '--' 'ghost' '-p' '--playbooks-dir=/tmp/other'") {
		t.Fatalf("bare -- value: %q", got)
	}
	// An overridden --workdir is forwarded too, in order, so a boundary it
	// set survives and the last value still wins.
	if err := runRun(nil, []string{"--sandbox-host", "me@buildbox", "--workdir", "--", "--workdir", "/srv/project", "ghost", "-p", "--playbooks-dir=/tmp/other"}); err != nil {
		t.Fatal(err)
	}
	if got := read(); got != remote("cpb run '--sandbox' '--workdir' '--' '--workdir=/srv/project' 'ghost' '-p' '--playbooks-dir=/tmp/other'") {
		t.Fatalf("overridden workdir: %q", got)
	}
	// A manifest host forwards without evaluating any launch flag: an env
	// file that does not exist is refused by name, not opened.
	writePlaybook(t, root, "mh", &manifest.Manifest{IsolatedLogin: true, Sandbox: &manifest.Sandbox{Always: true, Host: "me@buildbox"}})
	err := runRun(nil, []string{"--env-file", filepath.Join(t.TempDir(), "missing.env"), "mh"})
	if err == nil || !strings.Contains(err.Error(), "names a local file") {
		t.Fatalf("manifest host with an env file: %v", err)
	}
	if got := read(); got != "" {
		t.Fatalf("reached ssh with an env file: %q", got)
	}
	// The same through start with a directory manifest naming the host.
	mdir := filepath.Join(t.TempDir(), "mh-dir")
	if err := os.MkdirAll(mdir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := manifest.Write(mdir, &manifest.Manifest{Name: "mh", IsolatedLogin: true, Sandbox: &manifest.Sandbox{Always: true, Host: "me@buildbox"}}); err != nil {
		t.Fatal(err)
	}
	err = runStart(nil, []string{"--env-file", filepath.Join(t.TempDir(), "missing.env"), mdir})
	if err == nil || !strings.Contains(err.Error(), "names a local file") {
		t.Fatalf("start with a manifest host and an env file: %v", err)
	}
	// Refusals: a local env file (refused by name, never read: the path
	// need not even exist), a host that would be an ssh option,
	// contradictions.
	envFile := filepath.Join(t.TempDir(), "never-read.env")
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"--sandbox-host", "me@buildbox", "--env-file", envFile, "ghost"}, "names a local file"},
		{[]string{"ghost", "--sandbox-host", "me@buildbox", "--env-file=" + envFile}, "names a local file"},
		{[]string{"--env-file", envFile, "ghost", "--sandbox-host", "me@buildbox"}, "names a local file"},
		{[]string{"--sandbox-host", "me@buildbox", "--no-sandbox", "ghost"}, "pick one"},
		{[]string{"--sandbox-host=-V", "ghost"}, "must be an ssh destination"},
		{[]string{"--sandbox-host", "me@buildbox -oProxyCommand=x", "ghost"}, "must be an ssh destination"},
	} {
		err := runRun(nil, c.args)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q: %v", c.args, err)
		}
		if got := read(); got != "" {
			t.Errorf("%q reached ssh: %q", c.args, got)
		}
	}
	// start forwards too, --delete included, the path being remote; a
	// directory manifest naming the host forwards a sandboxed start as
	// well, and nothing local runs or is deleted.
	if err := runStart(nil, []string{"--sandbox-host", "me@buildbox", "--delete", "/home/polat/scratch", "-p", "hi"}); err != nil {
		t.Fatal(err)
	}
	if got := read(); got != remote("cpb start '--sandbox' '--delete' '/home/polat/scratch' '-p' 'hi'") {
		t.Fatalf("start forwarding: %q", got)
	}
	dir := filepath.Join(t.TempDir(), "remote-dir")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := manifest.Write(dir, &manifest.Manifest{Name: "rd", IsolatedLogin: true, Sandbox: &manifest.Sandbox{Host: "me@buildbox"}}); err != nil {
		t.Fatal(err)
	}
	if err := runStart(nil, []string{"--sandbox", "--delete", dir}); err != nil {
		t.Fatal(err)
	}
	if got := read(); got != remote("cpb start '--sandbox' '--delete' '"+dir+"'") {
		t.Fatalf("start with a manifest host: %q", got)
	}
	if _, err := os.Stat(dir); err != nil {
		t.Fatal("start --delete removed the local directory although the start ran remotely")
	}
	if _, err := os.Stat(sbxLog); err == nil {
		t.Fatal("sbx was called locally for a remote start")
	}
}

// A sandboxed launch refused after the store was pointed at the sandbox
// login gives the host its shared link back, as the end of a session does:
// a key the proxy cannot register (#148) and a sandbox that cannot be
// created, both before any attach.
func TestRunSandboxRefusalRestoresSharedLogin(t *testing.T) {
	root := sandboxRoot(t, "pbs")
	home := os.Getenv("HOME")
	if err := os.MkdirAll(filepath.Join(home, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	globalStore := filepath.Join(home, ".claude", ".credentials.json")
	if err := os.WriteFile(globalStore, []byte(`{"claudeAiOauth":{"accessToken":"a","refreshToken":"r","expiresAt":9999999999999}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	writePlaybook(t, root, "box", nil)
	store := filepath.Join(root, "box", ".credentials.json")
	log := stubSbx(t)
	// A shared playbook carries no proxied key (those come from accounts
	// that use no Claude login, which a shared playbook cannot run on), so
	// the refusal before the attach is a failed create.
	for _, fail := range []string{"create"} {
		t.Setenv("SBX_STUB_FAIL", fail)
		os.Remove(log)
		if err := runRun(nil, []string{"--sandbox", "--workdir", t.TempDir(), "box"}); err == nil {
			t.Fatalf("%s failure: the launch went ahead", fail)
		}
		for _, c := range sbxCalls(t, log) {
			if strings.HasPrefix(c, "exec -i") {
				t.Fatalf("%s failure: attached anyway: %q", fail, c)
			}
		}
		if target, err := os.Readlink(store); err != nil || target != globalStore {
			t.Fatalf("%s failure: store after the refusal points at %q (%v), want the shared %s", fail, target, err, globalStore)
		}
	}
}

// The line printed before a launch on a sandbox host leaves each --env
// value out, its name kept, as the by-hand line does; the command ssh is
// handed carries the value. run and start alike.
func TestSandboxHostLineLeavesEnvValuesOut(t *testing.T) {
	sandboxRoot(t, "pbs")
	sshLog := stubSSH(t)
	dir := t.TempDir()
	for _, launch := range []func() error{
		func() error {
			return runRun(nil, []string{"--sandbox-host", "me@buildbox", "--env", "API_TOKEN=s3cret-value", "--env=MODE=fast", "ghost"})
		},
		func() error {
			return runStart(nil, []string{"--sandbox-host", "me@buildbox", "--env", "API_TOKEN=s3cret-value", "--env=MODE=fast", dir})
		},
	} {
		os.Remove(sshLog)
		var err error
		msg := captureStderr(t, func() { err = launch() })
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(msg, "Sandbox on me@buildbox: cpb ") || !strings.Contains(msg, "'--env=API_TOKEN=<your value>' '--env=MODE=<your value>'") ||
			strings.Contains(msg, "s3cret-value") || strings.Contains(msg, "fast") {
			t.Fatalf("printed line: %q", msg)
		}
		sent, _ := os.ReadFile(sshLog)
		m := regexp.MustCompile(`CPB_CMD=([A-Za-z0-9+/=]+)`).FindSubmatch(sent)
		if m == nil {
			t.Fatalf("ssh args: %q", sent)
		}
		inner, _ := base64.StdEncoding.DecodeString(string(m[1]))
		if !strings.Contains(string(inner), "'--env=API_TOKEN=s3cret-value' '--env=MODE=fast'") {
			t.Fatalf("the command sent: %q", inner)
		}
	}
}

// A launch on a sandbox host refuses the launch flags a local launch
// refuses, in the same words, before its line is printed or ssh runs, and no
// argument is quoted that is not the name it should be. run and start, and a
// host from the flag, alike. The values are made up.
func TestSandboxHostRefusesFlagsAsALocalLaunch(t *testing.T) {
	root := sandboxRoot(t, "pbs")
	sshLog := stubSSH(t)
	stubClaude(t)
	writePlaybook(t, root, "alpha", nil)
	writePlaybook(t, root, "away", &manifest.Manifest{IsolatedLogin: true, Sandbox: &manifest.Sandbox{Always: true, Host: "me@buildbox"}})
	dir := t.TempDir()
	const made = "made-up-value"
	for _, c := range []struct {
		flags []string
		want  string
	}{
		{[]string{"--env", made}, "--env expects KEY=VALUE; the argument has no '='"},
		{[]string{"--env=" + made}, "--env expects KEY=VALUE; the argument has no '='"},
		{[]string{"--env", made + "=="}, "what stands before the '=' is not a variable name"},
		{[]string{"--env", "CPB_HOME=" + made}, "CPB_HOME is cpb's own"},
		{[]string{"--block", "API_TOKEN=" + made}, "--block expects a variable name alone"},
		{[]string{"--block", made}, "--block expects a variable name"},
		{[]string{"--env-set", "API_TOKEN=" + made}, "--env-set expects the name of an env set"},
		{[]string{"--account", "API_TOKEN=" + made}, "invalid account name"},
		{[]string{"--label", made}, "a label is key=value"},
		// The first flag is good: nothing of the launch goes before the
		// second is checked.
		{[]string{"--env", "MODE=fast", "--env", made}, "the argument has no '='"},
	} {
		local := append(append([]string(nil), c.flags...), "alpha")
		host := append([]string{"--sandbox-host", "me@buildbox"}, c.flags...)
		var localErr error
		captureStderr(t, func() { localErr = runRun(nil, local) })
		if localErr == nil || !strings.Contains(localErr.Error(), c.want) || strings.Contains(localErr.Error(), made) {
			t.Errorf("local %q: %v", c.flags, localErr)
			continue
		}
		for what, launch := range map[string]func() error{
			"run":                 func() error { return runRun(nil, append(host[:len(host):len(host)], "ghost")) },
			"run, after the name": func() error { return runRun(nil, append([]string{"ghost"}, host...)) },
			"run, manifest host":  func() error { return runRun(nil, append(c.flags[:len(c.flags):len(c.flags)], "away")) },
			"start":               func() error { return runStart(nil, append(host[:len(host):len(host)], dir)) },
		} {
			var err error
			msg := captureStderr(t, func() { err = launch() })
			if err == nil || err.Error() != localErr.Error() {
				t.Errorf("%s %q: %v, want %v", what, c.flags, err, localErr)
			}
			if msg != "" {
				t.Errorf("%s %q printed %q", what, c.flags, msg)
			}
			if _, serr := os.Stat(sshLog); serr == nil {
				t.Fatalf("%s %q: ssh ran", what, c.flags)
			}
		}
	}
}

// A mistyped flag where the playbook's name goes is not sent as a name, nor
// quoted.
func TestSandboxHostRefusesAFlagAsTheName(t *testing.T) {
	sandboxRoot(t, "pbs")
	sshLog := stubSSH(t)
	for _, arg := range []string{"--env API_TOKEN=made-up-value", "--envs=made-up-value", "-made-up-value"} {
		var err error
		msg := captureStderr(t, func() { err = runRun(nil, []string{"--sandbox-host", "me@buildbox", arg, "ghost"}) })
		if err == nil || !strings.Contains(err.Error(), "expects a name after the launch flags") || strings.Contains(err.Error(), "made-up") || msg != "" {
			t.Errorf("%q: %v %q", arg, err, msg)
		}
		if _, serr := os.Stat(sshLog); serr == nil {
			t.Fatalf("%q: ssh ran", arg)
		}
	}
}

// The line shows the names of claude's flags and none of their values, and
// of a target with a '=' what stands before it; ssh is handed them all.
func TestSandboxHostLineShowsNoValueOfClaudesArguments(t *testing.T) {
	sandboxRoot(t, "pbs")
	sshLog := stubSSH(t)
	settings := `{"env":{"API_TOKEN":"made-up-value"}}`
	var err error
	msg := captureStderr(t, func() {
		err = runRun(nil, []string{"--sandbox-host", "me@buildbox", "--block", "API_TOKEN", "--env-set", "prod", "ghost=made-up-value",
			"--settings", settings, "--settings=" + settings, "--mcp-config", settings, "-p", "made-up-value", "-made-up_value", "--continue", "--", "made-up-value", "--made-up-value", "--"})
	})
	if err != nil {
		t.Fatal(err)
	}
	want := "Sandbox on me@buildbox: cpb run '--sandbox' '--block=API_TOKEN' '--env-set=prod' 'ghost=<your value>' '--settings' '<your value>' '--settings=<your value>' '--mcp-config' '<your value>' '-p' '<your value>' '<your value>' '--continue' '--' '<your value>' '<your value>' '<your value>'\n"
	if msg != want {
		t.Fatalf("printed line:\n got %q\nwant %q", msg, want)
	}
	sent, _ := os.ReadFile(sshLog)
	m := regexp.MustCompile(`CPB_CMD=([A-Za-z0-9+/=]+)`).FindSubmatch(sent)
	if m == nil {
		t.Fatalf("ssh args: %q", sent)
	}
	inner, _ := base64.StdEncoding.DecodeString(string(m[1]))
	if !strings.Contains(string(inner), "'ghost=made-up-value' '--settings' '"+settings+"' '--settings="+settings+"' '--mcp-config' '"+settings+"' '-p' 'made-up-value' '-made-up_value' '--continue' '--' 'made-up-value' '--made-up-value' '--'") {
		t.Fatalf("the command sent: %q", inner)
	}
}
