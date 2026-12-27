package cmd

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ramazanpolat/claude-playbooks/internal/auth"
	"github.com/ramazanpolat/claude-playbooks/internal/envset"
)

// No layer sets a variable cpb reads for itself: a statement (a value or a
// reference), --env, --env-file and a settings file refuse it, and a
// .playbook that already holds one refuses the launch until UNSET VAR takes
// it out. Blocking one sets nothing, and is accepted.
func TestLayersCannotSetCpbsOwnVariables(t *testing.T) {
	resetCommandTestState(t)
	aliasTestHome(t)
	root := seedFlatPlaybook(t, "p")
	for _, key := range []string{"CPB_UPDATE_REPO", "CPB_UPDATE_DOWNLOAD_BASE", "CPB_CLICKHOUSE", "CPB_ACCOUNT_HEADER_0", "CPB_MY_TOKEN"} {
		for _, line := range []string{
			"ALTER PLAYBOOK p SET VAR " + key + "='x' AS PLAINTEXT",
			"ALTER PLAYBOOK p SET VAR " + key + " FROM 'keychain:x'",
			"CREATE ENV e SET " + key + "='x' AS PLAINTEXT",
			"CREATE ENV e SET " + key + " FROM 'keychain:x'",
		} {
			if err := stmtErr(t, line); err == nil || !strings.Contains(err.Error(), "own shell") {
				t.Errorf("%s: %v", line, err)
			}
		}
		if _, err := launchLayer("--env", key+"=x"); err == nil || !strings.Contains(err.Error(), key) {
			t.Errorf("--env %s: %v", key, err)
		}
		envFile := filepath.Join(t.TempDir(), "env")
		writeFile(t, envFile, key+"=x\n")
		if _, err := launchLayer("--env-file", envFile); err == nil || !strings.Contains(err.Error(), key) {
			t.Errorf("--env-file with %s: %v", key, err)
		}
		if _, err := launchLayer("--block", key); err != nil {
			t.Errorf("--block %s: %v", key, err)
		}
		mustStmt(t, "ALTER PLAYBOOK p BLOCK VAR "+key)
		if show := mustStmt(t, "SHOW CREATE PLAYBOOK p"); !strings.Contains(show, "BLOCK VAR "+key) {
			t.Errorf("SHOW CREATE after BLOCK VAR %s:\n%s", key, show)
		}
		if err := settingsReserved("settings.json", []byte(`{"env": {"`+key+`": "x"}}`)); err == nil || !strings.Contains(err.Error(), key) {
			t.Errorf("settings.json with %s: %v", key, err)
		}
		if err := os.WriteFile(filepath.Join(root, ".playbook"), []byte("version = \"1.0.0\"\nname = \"p\"\n\n[env.set]\n"+key+" = \"x\"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := auth.EffectiveBlock(root, nil); !errors.Is(err, envset.ErrSet) || !strings.Contains(err.Error(), "cpb ALTER PLAYBOOK p UNSET VAR "+key) {
			t.Errorf("launch with %s in the file: %v", key, err)
		}
		if _, err := stmt(t, "ALTER PLAYBOOK p UNSET VAR "+key); err != nil {
			t.Errorf("UNSET VAR %s: %v", key, err)
		}
		if _, err := auth.EffectiveBlock(root, nil); err != nil {
			t.Errorf("after UNSET VAR %s: %v", key, err)
		}
	}
}

// The default helper takes the variables cpb hands it itself: an account's
// headers and an MCP server's references.
func TestDefaultHelperTakesCpbsOwnReferences(t *testing.T) {
	st := useMemStore(t)
	st.items["tok"] = []byte("v-1")
	for _, key := range []string{"CPB_ACCOUNT_HEADER_0", "CPB_MCP_FILES_E_T_12345678"} {
		if _, _, env, err := secretHelperExec(st, []string{key + "=cpb:tok", "--", "true"}, nil); err != nil || !strings.Contains(strings.Join(env, " "), key+"=v-1") {
			t.Errorf("%s: %v", key, err)
		}
	}
}

// Where the releases come from is said in one line, by repository and
// host, whenever it is not cpb's own, and only then. The line holds no more
// of an address than its host.
func TestSelfUpdateNamesAnOverriddenSource(t *testing.T) {
	srv := fakeReleaseServer(t, "v9.9.9", "cpb version v9.9.9")
	defer srv.Close()
	host := strings.TrimPrefix(srv.URL, "http://")
	cfg := baseConfig(newExecutable(t), srv)
	cfg.currentVersion = "v9.9.9"
	cfg.repo = "example/fork"
	cfg.downloadBase = "https://someone:hunter2@assets.example/dl"
	cfg.checkOnly = true
	var out strings.Builder
	if err := selfUpdate(&out, cfg); err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, l := range strings.Split(out.String(), "\n") {
		if strings.Contains(l, "example/fork") {
			lines = append(lines, l)
		}
	}
	if len(lines) != 1 || !strings.Contains(lines[0], host) || !strings.Contains(lines[0], "assets.example") || !strings.Contains(lines[0], "CPB_UPDATE_REPO") {
		t.Fatalf("want one line naming example/fork, %s and assets.example:\n%s", host, out.String())
	}
	if strings.Contains(out.String(), "hunter2") {
		t.Fatalf("the line shows more than the host:\n%s", out.String())
	}

	def := selfUpdateConfig{currentVersion: "v9.9.9", repo: defaultUpdateRepo, apiBase: "https://api.github.com", latestURL: "https://github.com/" + defaultUpdateRepo + "/releases/latest", pinned: "v9.9.9"}
	var quiet strings.Builder
	if err := selfUpdate(&quiet, def); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(quiet.String(), defaultUpdateRepo) {
		t.Fatalf("the default source is named as an override:\n%s", quiet.String())
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// The GitHub token goes to api.github.com, and to no other API base.
func TestSelfUpdateTokenOnlyToGitHub(t *testing.T) {
	var sent []string
	answer := roundTrip(func(r *http.Request) (*http.Response, error) {
		sent = append(sent, r.URL.Host+" "+r.Header.Get("Authorization"))
		w := httptest.NewRecorder()
		_, _ = w.WriteString(`[{"tag_name":"v9.9.9"}]`)
		return w.Result(), nil
	})
	for base, want := range map[string]string{
		"https://api.github.com":         "api.github.com Bearer not-a-token",
		"https://api.github.com/":        "api.github.com Bearer not-a-token",
		"https://api.example":            "api.example ",
		"http://api.github.com":          "api.github.com ",
		"https://api.github.com.example": "api.github.com.example ",
	} {
		sent = nil
		cfg := selfUpdateConfig{repo: defaultUpdateRepo, apiBase: base, httpClient: &http.Client{Transport: answer}, token: "not-a-token"}
		if _, err := fetchReleaseTags(cfg); err != nil {
			t.Fatal(err)
		}
		if len(sent) != 1 || sent[0] != want {
			t.Errorf("%s: sent %q, want %q", base, sent, want)
		}
	}
}

// A redirect of the request that carries the token is not followed, not even
// to a place net/http would send the token on to: the same host with another
// scheme or port, or a subdomain. Without a token a redirect is followed.
func TestSelfUpdateTokenFollowsNoRedirect(t *testing.T) {
	for _, to := range []string{
		"http://api.github.com/moved",
		"https://api.github.com:8443/moved",
		"https://sub.api.github.com/moved",
		"https://api.github.com/moved",
		"https://api.example/moved",
	} {
		for _, token := range []string{"not-a-token", ""} {
			var sent []string
			answer := roundTrip(func(r *http.Request) (*http.Response, error) {
				sent = append(sent, r.URL.String()+" "+r.Header.Get("Authorization"))
				w := httptest.NewRecorder()
				if r.URL.Path != "/moved" {
					w.Header().Set("Location", to)
					w.WriteHeader(http.StatusMovedPermanently)
				} else {
					_, _ = w.WriteString(`[{"tag_name":"v9.9.9"}]`)
				}
				res := w.Result()
				res.Request = r
				return res, nil
			})
			cfg := selfUpdateConfig{repo: defaultUpdateRepo, apiBase: githubAPI, httpClient: &http.Client{Transport: answer}, token: token}
			tags, err := fetchReleaseTags(cfg)
			if token == "" {
				if err != nil || len(tags) != 1 || len(sent) != 2 {
					t.Errorf("%s, no token: %v %v, sent %q", to, tags, err, sent)
				}
				continue
			}
			if err == nil || !strings.Contains(err.Error(), "301") || len(sent) != 1 {
				t.Errorf("%s: %v %v, sent %q", to, tags, err, sent)
			}
		}
	}
}
