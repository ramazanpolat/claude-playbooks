// Package credential decides whether a variable's name or its value looks
// like a credential (SPEC.md, "Redaction"). It is the one place for both
// rules: the grammar's refusal, every display, cpb ask and the TUI use it.
// It imports nothing of cpb's, so that the TUI can.
package credential

import (
	"regexp"
	"strings"
	"sync"
)

// What marks a key as credential-looking. No env set field carries a
// real per-field secret marker (internal/envset.Profile.Set is a plain
// map[string]string), so this heuristic is what there is to go on. Missing a
// credential leaks it; over-matching costs one --reveal, so each rule is as
// wide as it can be without swallowing an obvious non-secret:
//
//	substring: GITHUBTOKEN has no underscore to split on. TOKENIZER_PATH is
//	           over-redacted as a result, which is the cheap direction.
//	segment:   AUTH as a substring would redact AUTHOR_NAME. The
//	           abbreviations live here too and must: PWD is the standard
//	           MySQL password variable (MYSQL_PWD) but also the standard
//	           working directory, and PASS as a substring would redact
//	           COMPASS_URL and BYPASS_CACHE. PAT stays clear of PATH only
//	           because the match is a whole segment.
//	suffix:    API_KEY and MY_APIKEY are keys; KEYBOARD_LAYOUT is not.
//	public:    a key naming public material defeats the suffix rule only --
//	           PUBLIC_KEY is meant to be read and compared, while a
//	           PUBLIC_SECRET is a contradiction worth masking anyway.
var (
	secretKeySubstrings      = []string{"TOKEN", "SECRET", "PASSWORD", "PASSWD", "PASSPHRASE", "CREDENTIAL"}
	secretKeySegments        = map[string]bool{"AUTH": true, "PWD": true, "PASS": true, "PAT": true}
	secretKeySegmentSuffixes = []string{"KEY", "KEYS"}
	publicKeySegments        = map[string]bool{"PUBLIC": true, "PUB": true}
)

// Key reports whether key names what is likely a credential, by the rules
// above.
func Key(key string) bool {
	upper := strings.ToUpper(key)
	for _, substring := range secretKeySubstrings {
		if strings.Contains(upper, substring) {
			return true
		}
	}
	parts := strings.Split(upper, "_")
	for _, part := range parts {
		if secretKeySegments[part] {
			return true
		}
	}
	for _, part := range parts {
		if publicKeySegments[part] {
			return false
		}
	}
	for _, part := range parts {
		for _, suffix := range secretKeySegmentSuffixes {
			if strings.HasSuffix(part, suffix) {
				return true
			}
		}
	}
	return false
}

var plainNumber = regexp.MustCompile(`^-?[0-9]+$`)

// Plain reports whether a value cannot be a secret, so that a
// credential-looking key holding it is a setting: MAX_THINKING_TOKENS=8000,
// SOME_AUTH_ENABLED=true, an empty value.
func Plain(v string) bool {
	return v == "" || plainNumber.MatchString(v) || strings.EqualFold(v, "true") || strings.EqualFold(v, "false")
}

// Literal reports whether value, stored under key, is likely a credential:
// the key's name says so and the value is no plain setting, or the value
// holds a known credential shape, whatever the key.
func Literal(key, value string) bool {
	return Key(key) && !Plain(value) || Shape(value) != ""
}

// shapes are the well-known credential shapes: how each starts, and what
// follows. Only a shape an issuer documents belongs here. A long run of
// letters and digits is as often a commit, a digest or an id, and a value
// refused or hidden by mistake is a setting nobody can read.
var shapes = []struct {
	kind, start, rest string
	digit             bool // only with a digit in it: the start is a word of prose too
}{
	{kind: "an Anthropic key", start: `sk-ant-`, rest: `[A-Za-z0-9_-]{10,}`},
	{kind: "an API key (sk-...)", start: `sk-`, rest: `[A-Za-z0-9_-]{20,}`},
	{kind: "an API key (rk-...)", start: `rk-`, rest: `[A-Za-z0-9_-]{20,}`},
	{kind: "a GitHub token", start: `gh[opsur]_`, rest: `[A-Za-z0-9]{20,}`},
	{kind: "a GitHub token", start: `github_pat_`, rest: `[A-Za-z0-9_]{20,}`},
	{kind: "a GitLab token", start: `glpat-`, rest: `[A-Za-z0-9_-]{20,}`},
	{kind: "a Slack token", start: `xox[abeoprs]-`, rest: `[A-Za-z0-9-]{10,}`},
	{kind: "an AWS access key", start: `A[KS]IA[0-9A-Z]`, rest: `[0-9A-Z]{15}\b`},
	{kind: "a Google API key", start: `AIza`, rest: `[0-9A-Za-z_-]{35}\b`},
	{kind: "a Hugging Face token", start: `hf_`, rest: `[A-Za-z0-9]{20,}`},
	{kind: "an npm token", start: `npm_`, rest: `[A-Za-z0-9]{20,}`},
	{kind: "a JSON web token", start: `eyJ`, rest: `[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}`},
	{kind: "an Authorization value", start: `(?i:bearer|basic) `, rest: `[A-Za-z0-9._~+/=-]{20,}`, digit: true},
}

// Compiled on first use: every cpb command links this package, and few
// need the shapes.
var (
	whole = sync.OnceValue(func() []*regexp.Regexp {
		out := make([]*regexp.Regexp, len(shapes))
		for i, s := range shapes {
			out[i] = regexp.MustCompile(`\b` + s.start + s.rest)
		}
		return out
	})
	begun = sync.OnceValue(func() *regexp.Regexp {
		starts := make([]string, len(shapes))
		for i, s := range shapes {
			starts[i] = s.start
		}
		return regexp.MustCompile(`^["']?(?:` + strings.Join(starts, "|") + `)`)
	})
)

// Shape names the kind of the first known credential shape in text, ""
// when it holds none.
func Shape(text string) string {
	for i, re := range whole() {
		for _, m := range re.FindAllString(text, -1) {
			if !shapes[i].digit || strings.ContainsAny(m, "0123456789") {
				return shapes[i].kind
			}
		}
	}
	return ""
}

// Begun reports whether text starts as a known credential does, however
// little of it is there yet: for a screen that masks while it is typed.
func Begun(text string) bool { return begun().MatchString(text) }
