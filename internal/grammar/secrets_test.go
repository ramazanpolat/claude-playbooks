package grammar

import (
	"slices"
	"strings"
	"testing"
)

func TestCreateSecretParses(t *testing.T) {
	for src, want := range map[string]Stmt{
		"CREATE SECRET 'cpb:arena-key'":                            {Name: "cpb:arena-key"},
		"create secret if not exists 'cpb:arena-key';":             {Name: "cpb:arena-key", IfNotExists: true},
		"CREATE SECRET 'op://v/My item/f' --dry-run --json":        {Name: "op://v/My item/f", DryRun: true, JSON: true},
		"CREATE SECRET IF NOT EXISTS 'keychain:it''s' --json":      {Name: "keychain:it's", IfNotExists: true, JSON: true},
		"CREATE SECRET 'keychain:pilot/a' --json --dry-run --json": {Name: "keychain:pilot/a", DryRun: true, JSON: true},
	} {
		st, err := ParseLine(src)
		if err != nil {
			t.Fatalf("%s: %v", src, err)
		}
		if st.Verb != Create || st.Object != Secret || st.Name != want.Name || st.IfNotExists != want.IfNotExists || st.DryRun != want.DryRun || st.JSON != want.JSON {
			t.Fatalf("%s: %+v", src, st)
		}
		again, err := ParseLine(st.String())
		if err != nil || again.String() != st.String() || again.Name != st.Name {
			t.Fatalf("%s does not read back: %v", st, err)
		}
	}
	// On the command line the shell took the quotes, or left them on.
	for _, args := range [][]string{{"CREATE", "SECRET", "cpb:a"}, {"CREATE", "SECRET", "'cpb:a'"}} {
		if st, err := ParseArgs(args); err != nil || st.Name != "cpb:a" {
			t.Fatalf("%q: %+v %v", args, st, err)
		}
	}
}

// What stands where only the reference may is never repeated: it may be the
// value. The refusal says where it is now.
func TestCreateSecretRepeatsNoWord(t *testing.T) {
	const value = "zq8Kvalue"
	for _, src := range []string{
		"CREATE SECRET 'cpb:a' " + value,
		"CREATE SECRET 'cpb:a' '" + value + "'",
		"CREATE SECRET 'cpb:a' AS " + value,
		"CREATE SECRET 'cpb:a' = " + value,
		"CREATE SECRET 'cpb:a' --dry-run " + value,
		"CREATE SECRET 'cpb:a' --value=" + value,
		"CREATE SECRET " + value,
		"CREATE SECRET " + value + " 'cpb:a'",
		"CREATE SECRET 'cpb:" + value + "'",
		"CREATE SECRET 'cpb:sk-ant-api03-" + strings.Repeat("a1b2", 24) + "'",
		"CREATE SECRET IF NOT EXISTS " + value,
		"CREATE SECRET 'postgres://bob:" + value + "@db.example/x'",
		"CREATE SECRET 'redis://:" + value + "@db.example'",
		"CREATE SECRET 'keychain:a\n" + value + "'",
	} {
		st, err := ParseLine(src)
		if err == nil {
			t.Fatalf("%q parsed: %+v", src, st)
		}
		if m := err.Error(); strings.Contains(m, value) || strings.Contains(m, "a1b2") || !strings.Contains(m, "shell's history") {
			t.Fatalf("%q: %v", src, err)
		}
	}
	for _, src := range []string{"CREATE SECRET IF " + value, "CREATE SECRETS " + value, "CREATE SECRET '" + value, "CREATE SECRET 'cpb:a'; " + value} {
		if _, err := ParseLine(src); err == nil || strings.Contains(err.Error(), value) {
			t.Fatalf("%q: %v", src, err)
		}
	}
}

func TestCreateSecretRefusals(t *testing.T) {
	for src, want := range map[string]string{
		"CREATE OR REPLACE SECRET 'cpb:a'": "never replaced",
		"CREATE OR ALTER SECRET 'cpb:a'":   "never replaced",
		"CREATE SECRET":                    "needs '<ref>'",
	} {
		if _, err := ParseLine(src); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("%s: %v", src, err)
		}
	}
	if _, err := ParseFile("CREATE SECRET 'cpb:a';"); err == nil || !strings.Contains(err.Error(), "never in a playbook file") {
		t.Fatalf("in a file: %v", err)
	}
	// SECRET is no reserved word: a playbook may still be called so.
	if _, err := ParseLine("CREATE PLAYBOOK secret"); err != nil {
		t.Fatal(err)
	}
}

func TestCreateSecretExpect(t *testing.T) {
	if got := Expect([]string{"CREATE"}); !slices.Contains(got, "SECRET") {
		t.Fatalf("after CREATE: %q", got)
	}
	if got := Expect([]string{"CREATE", "SECRET"}); !slices.Contains(got, "IF") || !slices.Contains(got, "'<ref>'") {
		t.Fatalf("after SECRET: %q", got)
	}
	if got := Expect([]string{"CREATE", "SECRET", "cpb:a"}); !slices.Equal(got, []string{"--dry-run", "--json"}) {
		t.Fatalf("after the reference: %q", got)
	}
}

// Every place that takes a reference names cpb:<name>, and says when the
// word still has its quote marks on it.
func TestNotAReferenceNamesTheStatement(t *testing.T) {
	const value = "zq8Kvalue"
	for _, args := range [][]string{
		{"ALTER", "ENV", "e", "SET", "A", "FROM"},
		{"CREATE", "ACCOUNT", "k", "SET", "provider=anthropic,", "api_key", "FROM"},
		{"ALTER", "PLAYBOOK", "p", "ADD", "MCP", "SERVER", "m", "COMMAND", "c", "VAR", "K", "FROM"},
		{"ALTER", "PLAYBOOK", "p", "ADD", "MCP", "SERVER", "m", "URL", "https://e.example", "HEADER", "X", "FROM"},
	} {
		_, err := ParseArgs(append(slices.Clone(args), value))
		if err == nil || !strings.Contains(err.Error(), "CREATE SECRET 'cpb:<name>'") || strings.Contains(err.Error(), "quote marks") || strings.Contains(err.Error(), value) {
			t.Fatalf("%q: %v", args, err)
		}
		_, err = ParseArgs(append(slices.Clone(args), "'cpb:"+value+"'"))
		if err == nil || !strings.Contains(err.Error(), "still has its quote marks on it") || strings.Contains(err.Error(), value) {
			t.Fatalf("%q, quoted twice: %v", args, err)
		}
	}
}
