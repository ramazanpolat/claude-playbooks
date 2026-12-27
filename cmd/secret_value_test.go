package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ramazanpolat/claude-playbooks/internal/config"
	"github.com/ramazanpolat/claude-playbooks/internal/envset"
	"github.com/ramazanpolat/claude-playbooks/internal/grammar"
	"github.com/ramazanpolat/claude-playbooks/internal/manifest"
)

// madeUpKey has the shape of an API key and is none.
var madeUpKey = "sk-" + strings.Repeat("Ab1", 8)

// A value shaped like a credential takes a reference or AS PLAINTEXT,
// whatever its variable is called, and the refusal does not echo it.
func TestCredentialValueUnderAPlainNameIsRefused(t *testing.T) {
	root := sandboxDefaultRoot(t)
	writePlaybook(t, root, "p", nil)
	mustStmt(t, "CREATE ENV e")
	for _, stmt := range []string{
		"ALTER PLAYBOOK p SET VAR OPENAI=" + madeUpKey,
		"ALTER ENV e SET OPENAI=" + madeUpKey,
		"ALTER PLAYBOOK p ADD MCP SERVER m COMMAND x VAR OPENAI=" + madeUpKey,
	} {
		if err := stmtErr(t, stmt); err == nil || !strings.Contains(err.Error(), "OPENAI looks like a credential") || strings.Contains(err.Error(), madeUpKey) {
			t.Errorf("%s: %v", strings.ReplaceAll(stmt, madeUpKey, "<key>"), err)
		}
	}
	if err := stmtErr(t, "ALTER PLAYBOOK p ADD MCP SERVER m URL https://mcp.example.com HEADER X-Any "+madeUpKey); err == nil || !strings.Contains(err.Error(), "X-Any carries a credential") || strings.Contains(err.Error(), madeUpKey) {
		t.Errorf("an MCP header: %v", err)
	}
	bearer := "Bearer " + strings.Repeat("abcdefgh", 4) // no digit in it: the scheme says what it is
	if _, err := quotedStmt(t, "ALTER PLAYBOOK p ADD MCP SERVER m URL 'https://mcp.example.com' HEADER 'X-Any' '"+bearer+"'"); err == nil || !strings.Contains(err.Error(), "X-Any carries a credential") || strings.Contains(err.Error(), bearer) {
		t.Errorf("an MCP header, Bearer: %v", err)
	}
	for _, v := range []string{"sk-learn-1.4.2", "Basic authentication is required", "2024-12-24", "Bearer ${TOKEN}"} {
		if _, err := grammar.ParseFile("ALTER PLAYBOOK p ADD MCP SERVER m URL 'https://mcp.example.com' HEADER 'X-Any' '" + v + "';"); err != nil {
			t.Errorf("an MCP header, %s: %v", v, err)
		}
	}
	if out := mustStmt(t, "ALTER PLAYBOOK p SET VAR OPENAI="+madeUpKey+" AS PLAINTEXT"); !strings.Contains(out, "OPENAI (plaintext)") || strings.Contains(out, madeUpKey) {
		t.Errorf("AS PLAINTEXT:\n%s", out)
	}
	mustStmt(t, "ALTER PLAYBOOK p SET VAR MAX_THINKING_TOKENS=8000 COMMIT=0123456789abcdef0123456789abcdef01234567 MODEL=claude-sonnet-4-5-20250929")
	if out := mustStmt(t, "SHOW PLAYBOOK p"); !strings.Contains(out, "MAX_THINKING_TOKENS=8000") || !strings.Contains(out, "COMMIT=0123456789abcdef") || !strings.Contains(out, "MODEL=claude-sonnet-4-5-20250929") {
		t.Errorf("a plain setting is hidden:\n%s", out)
	}
}

// A manifest or env set that already holds such a value: every form that
// reads it hides it, and SHOW CREATE withholds it.
func TestStoredCredentialValueUnderAPlainNameIsHidden(t *testing.T) {
	root := sandboxDefaultRoot(t)
	writePlaybook(t, root, "p", &manifest.Manifest{Env: &manifest.Env{Sets: []string{"e"}, Set: map[string]string{"OPENAI": madeUpKey, "LOG_LEVEL": "info"}}})
	if err := envset.Write(envset.Dir(config.ResolvePlaybooksDir()), &envset.Set{Name: "e", Set: map[string]string{"HEADERS": "Authorization=Bearer " + madeUpKey}}); err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		"SHOW PLAYBOOK p", "SHOW PLAYBOOK p --json", "SHOW PLAYBOOKS --json", "SHOW ENV e", "SHOW ENVS --json",
		"EXPLAIN PLAYBOOK p", "EXPLAIN PLAYBOOK p --json", "SELECT name, vars FROM playbooks --json",
		"SHOW CREATE PLAYBOOK p --skip-secrets", "SHOW CREATE ENV e --skip-secrets", "SHOW CREATE ALL --skip-secrets",
	} {
		if out := mustStmt(t, stmt); strings.Contains(out, madeUpKey) {
			t.Errorf("%s shows it:\n%s", stmt, strings.ReplaceAll(out, madeUpKey, "<key>"))
		}
	}
	if out := mustStmt(t, "SHOW PLAYBOOK p"); !strings.Contains(out, "OPENAI=<plaintext, 27 chars>") || !strings.Contains(out, "LOG_LEVEL=info") {
		t.Errorf("SHOW PLAYBOOK:\n%s", out)
	}
	if err := stmtErr(t, "SHOW CREATE PLAYBOOK p"); err == nil || !strings.Contains(err.Error(), "1 credential-looking literal(s) were withheld") {
		t.Errorf("SHOW CREATE without --skip-secrets: %v", err)
	}
	if out := mustStmt(t, "SHOW CREATE PLAYBOOK p --skip-secrets"); !strings.Contains(out, "-- SET OPENAI=<withheld> AS PLAINTEXT") || !strings.Contains(out, "LOG_LEVEL=info") {
		t.Errorf("SHOW CREATE:\n%s", out)
	}
}

// SHOW CREATE leaves out an MCP server whose plainly named variable or
// header holds one, as it does for a credential's name.
func TestShowCreateLeavesOutAnMCPCredentialValue(t *testing.T) {
	root := sandboxDefaultRoot(t)
	writePlaybook(t, root, "p", nil)
	servers := `{"mcpServers": {"a": {"command": "x", "env": {"OPENAI": "` + madeUpKey + `", "AUTHORIZATION": "abcdefgh"}},
		"b": {"type": "http", "url": "https://mcp.example.com", "headers": {"X-Any": "` + madeUpKey + `"}},
		"d": {"type": "http", "url": "https://mcp.example.com", "headers": {"X-Any": "Bearer abcdefghabcdefghabcdefgh"}},
		"e": {"type": "http", "url": "https://mcp.example.com", "headers": {"X-Client": "sk-learn-1.4.2", "X-Note": "Basic authentication is required"}},
		"c": {"command": "x", "env": {"LOG_LEVEL": "info"}}}}`
	if err := os.WriteFile(filepath.Join(root, "p", ".claude.json"), []byte(servers), 0o600); err != nil {
		t.Fatal(err)
	}
	out := mustStmt(t, "SHOW CREATE PLAYBOOK p --skip-secrets") + mustStmt(t, "SHOW PLAYBOOK p") + mustStmt(t, "SHOW PLAYBOOK p --json")
	if strings.Contains(out, madeUpKey) || strings.Contains(out, "abcdefgh") {
		t.Fatalf("shown:\n%s", strings.ReplaceAll(out, madeUpKey, "<key>"))
	}
	for _, want := range []string{"-- MCP SERVER a holds a credential as a literal", "-- MCP SERVER b holds a credential as a literal", "-- MCP SERVER d holds a credential as a literal", "ADD MCP SERVER c COMMAND", "HEADER 'X-Client' 'sk-learn-1.4.2'", "HEADER 'X-Note' 'Basic authentication is required'"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q:\n%s", want, out)
		}
	}
}

// A file applied before cpb knew the value's shape: cpb update says what to
// do and never the value, changes nothing, and works again once the file
// says how the value is kept and is applied.
func TestUpdateOfARecordWithACredentialValue(t *testing.T) {
	root := sandboxDefaultRoot(t)
	writePlaybook(t, root, "p", nil)
	f := writeCpb(t, t.TempDir(), "r.cpb", "ALTER PLAYBOOK\n  SET VAR OPENAI=placeholder;\n")
	if out, err := apply(t, f, "TO", "p"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, path := range []string{f, filepath.Join(root, "p", applyRecordFile), filepath.Join(root, "p", manifest.FileName)} {
		b, err := os.ReadFile(path)
		if err != nil || !strings.Contains(string(b), "placeholder") {
			t.Fatalf("%s: %v\n%s", path, err, b)
		}
		if err := os.WriteFile(path, []byte(strings.ReplaceAll(string(b), "placeholder", madeUpKey)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	before := readFile(t, filepath.Join(root, "p", manifest.FileName))
	out, err := runUpdateFor(t, "p", false, false)
	if err == nil || !strings.Contains(err.Error(), "the value of OPENAI looks like a credential") || !strings.Contains(err.Error(), "APPLY its files again") || strings.Contains(out+err.Error(), madeUpKey) {
		t.Fatalf("cpb update: %v\n%s", err, out)
	}
	if after := readFile(t, filepath.Join(root, "p", manifest.FileName)); after != before {
		t.Fatal("a refused update changed the playbook")
	}
	if _, err := apply(t, f, "TO", "p"); err == nil || !strings.Contains(err.Error(), "the value of OPENAI looks like a credential") || strings.Contains(err.Error(), madeUpKey) {
		t.Fatalf("APPLY of the file as it was: %v", err)
	}
	if err := os.WriteFile(f, []byte("ALTER PLAYBOOK\n  SET VAR OPENAI="+madeUpKey+" AS PLAINTEXT;\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := apply(t, f, "TO", "p"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if rec := readFile(t, filepath.Join(root, "p", applyRecordFile)); strings.Contains(rec, madeUpKey) || !strings.Contains(rec, "OPENAI="+withheldMark) && !strings.Contains(rec, "OPENAI='"+withheldMark) {
		t.Fatalf("the record:\n%s", strings.ReplaceAll(rec, madeUpKey, "<key>"))
	}
	if out, err := runUpdateFor(t, "p", false, false); err != nil || strings.Contains(out, madeUpKey) {
		t.Fatalf("cpb update after it: %v", err)
	}
}
