package tui

import (
	"regexp"
	"strconv"
	"strings"
	"sync"
)

// Masking is for what the user types: cpb refuses to store a credential as a
// literal (SPEC.md, "Secrets"), but the screen would have shown it by then.
// cpb's own output needs none, it arrives redacted.

// credentialKey is whether a variable of that name is taken for a
// credential, by the rules of SPEC.md, "Redaction".
func credentialKey(key string) bool {
	k := strings.ToUpper(key)
	for _, s := range []string{"TOKEN", "SECRET", "PASSWORD", "PASSWD", "PASSPHRASE", "CREDENTIAL"} {
		if strings.Contains(k, s) {
			return true
		}
	}
	public, ends := false, false
	for _, seg := range strings.Split(k, "_") {
		switch seg {
		case "AUTH", "PWD", "PASS", "PAT":
			return true
		case "PUBLIC", "PUB":
			public = true
		}
		ends = ends || strings.HasSuffix(seg, "KEY") || strings.HasSuffix(seg, "KEYS")
	}
	return ends && !public
}

// plainSetting is whether a value cannot be a secret, whatever its name:
// MAX_THINKING_TOKENS=8000.
func plainSetting(v string) bool {
	_, err := strconv.ParseInt(v, 10, 64)
	return v == "" || err == nil || strings.EqualFold(v, "true") || strings.EqualFold(v, "false")
}

// lazy compiles a pattern on first use: every cpb command links this
// package, and only the TUI needs these.
func lazy(p string) func() *regexp.Regexp {
	return sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(p) })
}

var (
	knownToken = lazy(`^["']?((?i:bearer |basic )|sk-|rk-|gh[opsur]_|github_pat_|glpat-|xox[abeprs]-|AKIA[0-9A-Z]|ASIA[0-9A-Z]|eyJ|AIza|hf_|npm_)`)
	longRun    = lazy(`[A-Za-z0-9+_]{24,}`)
	// The part of a URL that can hold a credential: up to the @, or, before
	// the @ is typed, after a colon that is not a port's.
	userinfo = lazy(`://([^/?#@\s']+@|[^/?#@\s':]*:[^/?#@\s']*[^/?#@\s'0-9][^/?#@\s']*)`)
)

// credentialValue is whether a value has the shape of a credential: a known
// prefix, or a long run of letters and digits together.
func credentialValue(v string) bool {
	if knownToken().MatchString(v) {
		return true
	}
	for _, r := range longRun().FindAllString(v, -1) {
		if strings.ContainsAny(r, "0123456789") && strings.ContainsAny(strings.ToLower(r), "abcdefghijklmnopqrstuvwxyz") {
			return true
		}
	}
	return false
}

func bullets(s string) string { return strings.Repeat("•", len([]rune(s))) }

// words are a statement's: a quoted string, or anything up to a space.
var words = lazy(`[A-Za-z_][A-Za-z0-9_]*=(?:'(?:[^']|'')*(?:'|$)|"[^"]*(?:"|$)|[^\s;]*)|'(?:[^']|'')*(?:'|$)|"[^"]*(?:"|$)|[^\s;]+`)

// authWords are an account's auth property, which names no secret.
var authWords = []string{"claude_login", "none"}

// maskStatement is a statement with whatever looks like a credential in it
// as bullets, one per character, so a cursor keeps its place. What follows
// FROM is a reference or a source: only a URL's userinfo is masked there.
func maskStatement(s string) string {
	prev, prev2, header := "", "", false
	s = words().ReplaceAllStringFunc(s, func(w string) string {
		before, key := prev, prev2
		prev, prev2 = strings.ToUpper(w), prev
		if before == "FROM" {
			header = false
			if knownToken().MatchString(w) { // the secret itself, not a reference
				return bullets(w)
			}
			return w
		}
		bare := strings.Trim(w, "'\"")
		if before == "=" && credentialKey(key) && !plainSetting(bare) && !(key == "AUTH" && has(authWords, bare)) {
			return bullets(w)
		}
		if i := strings.IndexByte(w, '='); i > 0 && !strings.ContainsAny(w[:i], "'\"") {
			v := strings.Trim(w[i+1:], "'\"")
			if credentialKey(w[:i]) && !plainSetting(v) && !(strings.EqualFold(w[:i], "auth") && has(authWords, v)) || credentialValue(v) {
				return w[:i+1] + bullets(w[i+1:])
			}
			return w
		}
		if before == "HEADER" {
			header = true // the word after the name is the value
			return w
		}
		if header && prev != "FROM" || credentialValue(bare) {
			header = false
			return bullets(w)
		}
		return w
	})
	return maskURL(s)
}

func maskURL(s string) string {
	return userinfo().ReplaceAllStringFunc(s, func(u string) string {
		if u, ok := strings.CutSuffix(u, "@"); ok {
			return "://" + bullets(u[3:]) + "@"
		}
		return "://" + bullets(u[3:])
	})
}
