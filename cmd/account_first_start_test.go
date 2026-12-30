package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ramazanpolat/claude-playbooks/internal/account"
	"github.com/ramazanpolat/claude-playbooks/internal/auth"
	"github.com/ramazanpolat/claude-playbooks/internal/manifest"
)

// What a first interactive start on an account needs: with a Claude token
// Claude Code's onboarding is marked done, or it would ask for a login
// method; with an API key cpb says which answer to its question runs on the
// account, until the question is answered. A claude -p run changes and says
// nothing, and neither does another kind of account.
func TestAccountFirstStart(t *testing.T) {
	root := sandboxRoot(t, "pbs")
	stubClaude(t)
	putAccount(t, account.Account{Name: "tok", Provider: account.Anthropic, Auth: account.Auth{Kind: account.ClaudeToken, Value: "made-up-token"}})
	putAccount(t, account.Account{Name: "key", Provider: account.Anthropic, Auth: account.Auth{Kind: account.APIKey, Value: "made-up-key"}})
	putAccount(t, account.Account{Name: "router", Provider: account.Gateway, BaseURL: "http://127.0.0.1:9/v1", Auth: account.Auth{Kind: account.AuthToken, Value: "made-up"}})
	start := func(name, acct string, args ...string) (string, string) {
		t.Helper()
		writePlaybook(t, root, name, &manifest.Manifest{IsolatedLogin: true})
		out := captureStderr(t, func() {
			if err := runRun(nil, append([]string{"--account", acct, name}, args...)); err != nil {
				t.Fatal(err)
			}
		})
		b, _ := os.ReadFile(filepath.Join(root, name, auth.StateFileName))
		return out, string(b)
	}
	const mark, choose, again = `"hasCompletedOnboarding": true`, "choose Yes, or it asks you to log in instead", "remove customApiKeyResponses from "

	if out, state := start("tokpb", "tok"); !strings.Contains(state, mark) || strings.Contains(out, "made-up") {
		t.Errorf("a token's first start: %q\n%s", state, out)
	}
	if _, state := start("tokp", "tok", "-p", "hi"); strings.Contains(state, mark) {
		t.Errorf("claude -p changed the state: %q", state)
	}
	if out, state := start("keypb", "key"); !strings.Contains(out, choose) || strings.Contains(out, "made-up") || strings.Contains(state, mark) {
		t.Errorf("a key's first start: %q\n%s", state, out)
	}
	if out, _ := start("keyp", "key", "--print", "hi"); strings.Contains(out, choose) {
		t.Errorf("claude --print got the line:\n%s", out)
	}
	answer := func(s string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, "keypb", auth.StateFileName), []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	answer(`{"customApiKeyResponses":{"approved":[],"rejected":["x"]}}`)
	if out, state := start("keypb", "key"); !strings.Contains(out, again) || strings.Contains(out, choose) || !strings.Contains(state, `"rejected":["x"]`) {
		t.Errorf("a refused key: %s\n%s", state, out)
	}
	answer(`{"customApiKeyResponses":{"approved":["x"],"rejected":[]}}`)
	if out, _ := start("keypb", "key"); strings.Contains(out, again) || strings.Contains(out, choose) {
		t.Errorf("an approved key:\n%s", out)
	}
	if out, state := start("routerpb", "router"); strings.Contains(state, mark) || strings.Contains(out, choose) {
		t.Errorf("a router's: %q\n%s", state, out)
	}
}
