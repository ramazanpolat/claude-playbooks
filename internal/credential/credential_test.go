package credential

import (
	"encoding/base64"
	"strings"
	"testing"
)

// Made-up values: the shape of a credential, and none.
var (
	run  = strings.Repeat("Ab1", 12)
	caps = strings.Repeat("A1", 8)
)

func TestKey(t *testing.T) {
	for _, k := range []string{"GITHUBTOKEN", "MY_secret", "MYSQL_PWD", "SOME_AUTH", "API_KEY", "MY_APIKEY", "PUBLIC_SECRET", "PASS", "GH_PAT", "KEYS", "DB_PASSPHRASE", "CREDENTIALS_FILE"} {
		if !Key(k) {
			t.Errorf("%s is not taken for a credential's name", k)
		}
	}
	for _, k := range []string{"", "X", "COMPASS_URL", "PATH", "AUTHOR", "KEYBOARD", "PUBLIC_KEY", "PUB_KEYS", "OPENAI"} {
		if Key(k) {
			t.Errorf("%s is taken for a credential's name", k)
		}
	}
}

// Every known shape is found wherever it stands in a value, and its start
// alone by Begun.
func TestShape(t *testing.T) {
	for v, kind := range map[string]string{
		"sk-ant-api03-" + run:               "an Anthropic key",
		"sk-ant-new-" + run:                 "an Anthropic key",
		"sk-ant-new01-" + run:               "an Anthropic key",
		"sk-proj-" + run:                    "an API key (sk-...)",
		"rk-" + run:                         "an API key (rk-...)",
		"ghp_" + run:                        "a GitHub token",
		"github_pat_" + run:                 "a GitHub token",
		"glpat-" + run:                      "a GitLab token",
		"xoxb-" + run:                       "a Slack token",
		"xoxc-" + run:                       "a Slack token",
		"xoxd-" + run:                       "a Slack token",
		"xoxe-" + run:                       "a Slack token",
		"AKIA" + caps:                       "an AWS access key",
		"ASIA" + caps:                       "an AWS access key",
		"AIza" + run[:35]:                   "a Google API key",
		"hf_" + run:                         "a Hugging Face token",
		"npm_" + run:                        "an npm token",
		"eyJ" + run + "." + run + "." + run: "a JSON web token",
		"Bearer " + run:                     "an Authorization value",
		"Basic " + base64.StdEncoding.EncodeToString([]byte("user:made-up")): "an Authorization value",
		"sk-" + strings.Repeat("aB3dE6gH", 6):                                "an API key (sk-...)",
		"sk-proj-aB3dE6gH-jK9m_N2pQ5sT8vW-x1yZ4":                             "an API key (sk-...)",
		"sk-" + strings.Repeat("0f3a", 8):                                    "an API key (sk-...)",
		"sk-or-v1-" + strings.Repeat("0f3a", 16):                             "an API key (sk-...)",
		"AIza" + run[:34] + "-":                                              "a Google API key",
	} {
		for _, in := range []string{v, "'" + v + "'", "x=" + v + ",y=1", "https://api.example.com/?k=" + v} {
			if got := Shape(in); got != kind {
				t.Errorf("%q: %q, want %q", in, got, kind)
			}
		}
		if !Begun(v[:max(len(v)-10, 8)]) || !Begun("'"+v) {
			t.Errorf("%q: its start is not seen", v)
		}
	}
}

// After its scheme, a header's token is one whatever it is made of; a
// sentence, a name and a placeholder are none.
func TestHeaderValue(t *testing.T) {
	letters := strings.Repeat("abcdefgh", 4)
	for _, v := range []string{"Bearer " + letters, "bearer " + letters, "Basic " + letters, "Bearer " + run, "sk-" + run, "token ghp_" + run} {
		if !HeaderValue(v) {
			t.Errorf("%q is not taken for a credential", v)
		}
	}
	for _, v := range []string{"", "core", "sk-learn-1.4.2", "Basic authentication is required", "2024-12-24", "Bearer ${TOKEN}", "Basic ${A_LONG_VARIABLE_NAME_OF_MINE}", "Bearer", "eyJ", "hf_hub"} {
		if HeaderValue(v) {
			t.Errorf("%q is taken for a credential", v)
		}
	}
}

// A Basic value is the base64 of user:password however short the two are;
// a word after "Basic" is none.
func TestShortBasicPair(t *testing.T) {
	for _, pair := range []string{"x:x", "a:bc", "ab:", "me:pw"} {
		for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding} {
			v := "Basic " + enc.EncodeToString([]byte(pair))
			if Shape(v) != "an Authorization value" || !HeaderValue(v) || !Literal("HEADERS", v) {
				t.Errorf("%q (%s) is not taken for a credential", v, pair)
			}
		}
	}
	for _, v := range []string{"Basic plan", "basic auth", "Basic tier", "basic mode", "Basic setup", "basic usage only", "Basic Auth", "basic TLS1", "Basic HTTP auth"} {
		if Shape(v) != "" || HeaderValue(v) {
			t.Errorf("%q is taken for a credential", v)
		}
	}
}

// What is no known shape is a setting, however long: it is stored without
// AS PLAINTEXT and shown.
func TestShapeLeavesSettingsAlone(t *testing.T) {
	for _, v := range []string{
		"", "8000", "true", "info", "claude-sonnet-4-5-20250929", "sk-learn", "task-force-of-the-whole-company-1",
		"0123456789abcdef0123456789abcdef01234567", "11111111-1111-4111-8111-111111111111",
		"sha256:" + strings.Repeat("0f", 32), "/home/user/projects/my-long-project-name-for-the-team-2",
		"https://proxy.example.com:8443/v1", "npm_config_registry", "Bearer ${GATEWAY}", "basic internationalization",
		"/home/user/projects/sk-data-pipeline-configuration", "sk-data-pipeline-configuration-v2", "sk-learn-preprocessing-1-5-2-py312",
		"sk-ant-colony-optimization-v2", "rk-staging-eu-central-cluster-node", "rk-staging-eu-central-1-cluster-node-07",
		"basic subscription-tier-2024-annual", "basic subscriptiontier2024annual", "Bearer service-account-v2-of-the-gateway",
		"bearer token-for-the-gateway-account", "sk-ant-...", "keychain:some-service-name",
	} {
		if got := Shape(v); got != "" {
			t.Errorf("%q: taken for %s", v, got)
		}
	}
	if !Plain("123456789012345678") || !Plain("-1") || Plain(strings.Repeat("9", 30)) || !Literal("API_KEY", strings.Repeat("9", 30)) {
		t.Error("Plain: a number too long to count anything is a setting, or a short one is not")
	}
	if Literal("MAX_THINKING_TOKENS", "8000") || !Literal("MAX_THINKING_TOKENS", "x") || !Literal("OPENAI", "sk-"+run) || Literal("OPENAI", "gpt") {
		t.Error("Literal: the name rule or the value rule is not applied")
	}
}
