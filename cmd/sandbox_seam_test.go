package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/ramazanpolat/claude-playbooks/internal/auth"
	"github.com/ramazanpolat/claude-playbooks/internal/manifest"
)

// seamBackend is a sandboxBackend whose secret returns a placeholder of its
// own choosing (inside) and that can delete a mapping (revoke): the seam's
// contract, not sbx's particular behaviour. It records the secret and
// revoke calls.
type seamBackend struct {
	inside     string
	fail       bool
	registered map[string]string
	calls      []string
}

func (b *seamBackend) names() ([]string, error)                    { return nil, nil }
func (b *seamBackend) mounts(string) ([]string, error)             { return nil, nil }
func (b *seamBackend) create(string, bool, bool, []string) error   { return nil }
func (b *seamBackend) allowNetwork(string, string) error           { return nil }
func (b *seamBackend) shell(string, string) error                  { return nil }
func (b *seamBackend) shellOutput(string, string) (string, error)  { return "", nil }
func (b *seamBackend) secrets(string) (map[string]string, error)   { return b.registered, nil }
func (b *seamBackend) attach(string, []string, bool, string) error { return nil }
func (b *seamBackend) remove(string) error                         { return nil }
func (b *seamBackend) homeDir() string                             { return "/sandbox" }
func (b *seamBackend) hostAlias() string                           { return "host.example.internal" }
func (b *seamBackend) policyHost(host string) string               { return host }

func (b *seamBackend) secret(name, host, env, value string) (string, error) {
	b.calls = append(b.calls, "secret "+name+" "+host+" "+env)
	if b.fail {
		return "", fmt.Errorf("backend refused %s", value)
	}
	return b.inside, nil
}

func (b *seamBackend) revoke(name, host, env string, registered map[string]string) (bool, error) {
	b.calls = append(b.calls, "revoke "+name+" "+host+" "+env)
	_, ok := registered[env]
	return ok, nil
}

func TestInjectSecretsBackendOwnedPlaceholder(t *testing.T) {
	// A key the backend injects itself leaves the attach environment; the
	// rest of it is kept, in order. A key no longer present is revoked
	// through the backend, which decides whether there was a mapping.
	b := &seamBackend{registered: map[string]string{"ANTHROPIC_AUTH_TOKEN": "provider-1"}}
	env := []string{"ANTHROPIC_BASE_URL=http://router.local:9/v1", "ANTHROPIC_API_KEY=real-key", "MODEL=glm"}
	var got []string
	var err error
	stderr := captureStderr(t, func() { got, err = injectSecrets(b, "cpb-x", env, "") })
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"ANTHROPIC_BASE_URL=http://router.local:9/v1", "MODEL=glm"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("attach env: got %q, want %q", got, want)
	}
	if want := []string{"revoke cpb-x router.local ANTHROPIC_AUTH_TOKEN", "secret cpb-x router.local ANTHROPIC_API_KEY", "revoke cpb-x router.local CLAUDE_CODE_OAUTH_TOKEN"}; !reflect.DeepEqual(b.calls, want) {
		t.Fatalf("calls: got %q, want %q", b.calls, want)
	}
	for _, want := range []string{"Secret ANTHROPIC_AUTH_TOKEN revoked at the proxy", "Secret ANTHROPIC_API_KEY stays on the host: injected at the proxy for router.local"} {
		if !strings.Contains(stderr, want) {
			t.Fatalf("stderr lacks %q: %s", want, stderr)
		}
	}
	if strings.Contains(stderr, "real-key") {
		t.Fatalf("the value reached stderr: %s", stderr)
	}
	// Nothing registered and nothing present: no revoke message.
	b = &seamBackend{}
	stderr = captureStderr(t, func() { _, err = injectSecrets(b, "cpb-x", []string{"MODEL=glm"}, "") })
	if err != nil || strings.Contains(stderr, "revoked") {
		t.Fatalf("nothing to revoke: err %v, stderr %s", err, stderr)
	}
	// A failed registration refuses the launch, the value redacted.
	b = &seamBackend{fail: true}
	_, err = injectSecrets(b, "cpb-x", []string{"ANTHROPIC_API_KEY=real-key"}, "")
	if err == nil || !strings.Contains(err.Error(), "<redacted>") || strings.Contains(err.Error(), "real-key") {
		t.Fatalf("failed registration: %v", err)
	}
}

// The subscription token is injected at the proxy as the API keys are: for
// the endpoint host (api.anthropic.com when no address is set), and the
// sandbox gets what the backend says it sees. The fixed value of a launch
// on an account that uses no Claude login is no secret: it enters as it
// is, and an earlier mapping is revoked.
func TestInjectSecretsSubscriptionToken(t *testing.T) {
	b := &seamBackend{inside: "cpb-x-CLAUDE_CODE_OAUTH_TOKEN"}
	var got []string
	var err error
	stderr := captureStderr(t, func() {
		got, err = injectSecrets(b, "cpb-x", []string{"CLAUDE_CODE_OAUTH_TOKEN=sk-ant-oat01-real", "MODEL=m"}, "")
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"CLAUDE_CODE_OAUTH_TOKEN=cpb-x-CLAUDE_CODE_OAUTH_TOKEN", "MODEL=m"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("attach env: got %q, want %q", got, want)
	}
	if !slices.Contains(b.calls, "secret cpb-x api.anthropic.com CLAUDE_CODE_OAUTH_TOKEN") {
		t.Fatalf("calls: %q", b.calls)
	}
	if !strings.Contains(stderr, "Secret CLAUDE_CODE_OAUTH_TOKEN stays on the host: injected at the proxy for api.anthropic.com") || strings.Contains(stderr, "sk-ant-oat01-real") {
		t.Fatalf("stderr: %s", stderr)
	}

	b = &seamBackend{registered: map[string]string{"CLAUDE_CODE_OAUTH_TOKEN": "cpb-x-CLAUDE_CODE_OAUTH_TOKEN"}}
	env := []string{"CLAUDE_CODE_OAUTH_TOKEN=" + auth.NoLoginPlaceholder, "ANTHROPIC_AUTH_TOKEN=" + auth.NoCredentialPlaceholder, "ANTHROPIC_BASE_URL=http://router.local:9/v1"}
	captureStderr(t, func() { got, err = injectSecrets(b, "cpb-x", env, "") })
	if err != nil || !reflect.DeepEqual(got, env) {
		t.Fatalf("fixed values: %v, %q", err, got)
	}
	for _, c := range b.calls {
		if strings.HasPrefix(c, "secret ") {
			t.Fatalf("a fixed value was registered: %q", b.calls)
		}
	}
	if !slices.Contains(b.calls, "revoke cpb-x router.local CLAUDE_CODE_OAUTH_TOKEN") {
		t.Fatalf("earlier token mapping not revoked: %q", b.calls)
	}
}

// A manifest under a mount that sets the subscription token is refused
// like one that sets an API key, and the remedy names the account key
// that holds the token.
func TestMountedManifestWithTheSubscriptionToken(t *testing.T) {
	mount := t.TempDir()
	if err := manifest.Write(mount, &manifest.Manifest{Name: "above", Env: &manifest.Env{Set: map[string]string{"CLAUDE_CODE_OAUTH_TOKEN": "sk-ant-oat01-x"}}}); err != nil {
		t.Fatal(err)
	}
	pb := filepath.Join(mount, "pb")
	if err := os.MkdirAll(pb, 0o755); err != nil {
		t.Fatal(err)
	}
	err := checkMountedManifests(pb, []string{mount})
	if err == nil || !strings.Contains(err.Error(), "CLAUDE_CODE_OAUTH_TOKEN is set in") || !strings.Contains(err.Error(), "claude_token FROM '<ref>'") || strings.Contains(err.Error(), "sk-ant-oat01-x") {
		t.Fatalf("mounted token: %v", err)
	}
}
