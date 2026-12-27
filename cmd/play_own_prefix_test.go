package cmd

import (
	"os"
	"path/filepath"
	"testing"
)

// A credential-looking variable the shell exports stays out of a played
// session whose account sends requests to another host, under a CPB_ name as
// under any other: in the throwaway session, in a kept playbook, and in one
// whose block list was written before CPB_ names were reserved.
func TestPlayedSessionGetsNoCredentialUnderACpbName(t *testing.T) {
	noSandboxHere(t)
	resetCommandTestState(t)
	aliasTestHome(t)
	t.Setenv("TMPDIR", t.TempDir())
	log := stubClaude(t)
	router := writeRecipe(t, t.TempDir(), "router.cpb", routerRecipe)
	t.Setenv("MY_SECRET_TOKEN", "must-not-follow")
	t.Setenv("CPB_MY_TOKEN", "must-not-follow")
	mustStmt(t, routerAccount)
	playFlags(t, false, false, false, "")
	usePlayAccount(t, "router")
	playRunFlags(t, true, nil, nil, nil)
	check := func(what string, err error) {
		t.Helper()
		_, env := stubLog(t, log)
		if err != nil || env["ANTHROPIC_BASE_URL"] != "https://router.example.net/v1" {
			t.Fatalf("%s: %v, base URL %q", what, err, env["ANTHROPIC_BASE_URL"])
		}
		for _, k := range []string{"MY_SECRET_TOKEN", "CPB_MY_TOKEN"} {
			if _, ok := env[k]; ok {
				t.Errorf("%s: %s followed the recipe to another host", what, k)
			}
		}
		os.Remove(log)
	}

	var err error
	captureStdout(t, func() { err = runPlay(playCmd, []string{router}) })
	check("a throwaway session", err)

	playKeepFlags(t, true, "")
	captureStdout(t, func() { err = runPlay(playCmd, []string{router}) })
	if err != nil {
		t.Fatal(err)
	}
	captureStdout(t, func() { err = runRun(nil, []string{"router"}) })
	check("a kept playbook", err)

	root := showPlaybook(t, "router")["path"].(string)
	body := "version = \"1.0.0\"\nname = \"router\"\nisolated_login = true\n\n[env]\naccounts = [\"router\"]\nblock = [\"CPB_MY_TOKEN\", \"MY_SECRET_TOKEN\"]\n"
	if err := os.WriteFile(filepath.Join(root, ".playbook"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	captureStdout(t, func() { err = runRun(nil, []string{"router"}) })
	check("a playbook kept by an earlier release", err)
}
