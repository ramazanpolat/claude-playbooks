package manifest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ramazanpolat/claude-playbooks/internal/config"
)

// Every CPB_ name is cpb's own: no layer declares one, as a value, a
// reference or an --env-file line, whether cpb reads it today or not, and
// the refusal says where it belongs. A .playbook that already holds one
// still reads, so it can be repaired.
func TestOwnPrefixIsReserved(t *testing.T) {
	for _, key := range []string{
		"CPB_UPDATE_REPO", "CPB_UPDATE_API_BASE", "CPB_UPDATE_LATEST_URL", "CPB_UPDATE_DOWNLOAD_BASE", "CPB_UPDATE_VERSION",
		"CPB_CLICKHOUSE", "CPB_ASK_MODEL", "CPB_ISOLATED_LOGIN", "CPB_NOT_READ_TODAY",
	} {
		if err := ValidateEnvKey(key); err == nil || !strings.Contains(err.Error(), key) || !strings.Contains(err.Error(), "own shell") {
			t.Errorf("%s: %v", key, err)
		}
		if err := ValidateRefs(map[string]string{key: "keychain:x"}, nil, nil); err == nil {
			t.Errorf("%s as a reference was accepted", key)
		}
		path := filepath.Join(t.TempDir(), "env")
		if err := os.WriteFile(path, []byte(key+"=x\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := ParseEnvFile(path); err == nil || !strings.Contains(err.Error(), key) {
			t.Errorf("%s in an --env-file: %v", key, err)
		}
		dir := t.TempDir()
		for _, c := range []struct{ body, field string }{
			{"[env.set]\n" + key + " = \"x\"\n", "set"},
			{"[env.refs]\n" + key + " = \"keychain:x\"\n", "refs"},
			{"[env]\nblock = [\"" + key + "\", \"EDITOR\"]\n", ""},
		} {
			if err := os.WriteFile(filepath.Join(dir, ".playbook"), []byte("name = \"p\"\n"+c.body), 0o644); err != nil {
				t.Fatal(err)
			}
			m, err := Read(dir)
			if err != nil {
				t.Errorf("a .playbook with %q: %v", c.body, err)
				continue
			}
			if k, f := DeclaredReserved(m.Env); f != c.field || (f != "" && k != key) {
				t.Errorf("a .playbook with %q: DeclaredReserved %q %q", c.body, k, f)
			}
			if c.field == "" && (len(m.Env.Block) != 2 || m.Env.Block[0] != key) {
				t.Errorf("block read as %q", m.Env.Block)
			}
		}
	}
	// CPB_CONFIG_DIR never could be declared, so a file that holds it is
	// still refused when read.
	if err := ValidateStoredEnvKey(config.ConfigDirOverrideEnv); err == nil {
		t.Errorf("%s in a stored file was accepted", config.ConfigDirOverrideEnv)
	}
}

// A block list may name a CPB_ variable, which declares nothing, except the
// ones whose place in a launch is cpb's to decide: those are refused, and
// dropped from a file that already lists one.
func TestBlockListTakesOwnPrefixButNotTheLaunchsOwn(t *testing.T) {
	for _, key := range []string{"CPB_MY_TOKEN", "CPB_UPDATE_REPO", "CPB_OAUTH_TOKEN_FILE", "EDITOR"} {
		if err := ValidateBlockKey(key); err != nil {
			t.Errorf("%s: %v", key, err)
		}
		if got := WithoutReserved([]string{key}); len(got) != 1 {
			t.Errorf("%s dropped from a stored block list", key)
		}
	}
	for _, key := range []string{"CLAUDE_CONFIG_DIR", config.ConfigDirOverrideEnv, config.PlaybooksDirEnv, SecretHelperEnv, SecretFileStoreEnv, SecretStoreEnvPrefix + "DIR"} {
		if err := ValidateBlockKey(key); err == nil || !strings.Contains(err.Error(), key) {
			t.Errorf("%s: %v", key, err)
		}
		if got := WithoutReserved([]string{key}); len(got) != 0 {
			t.Errorf("%s kept in a stored block list", key)
		}
	}
	if err := ValidateBlockKey("not a name"); err == nil {
		t.Error("a malformed name was accepted")
	}
}

// The prefix is matched at the start of the name and whole, and the names
// ADD MCP SERVER derives for a server's references stay declarable: they
// live in the playbook's own layer.
func TestOwnPrefixReservesNothingBesideIt(t *testing.T) {
	for _, key := range []string{"CPBX", "CPB", "MY_CPB_UPDATE_REPO", "cpb_note", "CPB_MCP_FILES_E_T_12345678"} {
		if err := ValidateEnvKey(key); err != nil {
			t.Errorf("%s: %v", key, err)
		}
	}
}
