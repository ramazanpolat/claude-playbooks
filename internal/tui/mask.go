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

// words are a statement's, by the rule of a playbook file (SPEC.md): up to a
// space or a semicolon outside quotes, and quotes may start anywhere in it.
var words = lazy(`(?:'(?:[^']|'')*(?:'|$)|"(?:[^"]|"")*(?:"|$)|[^\s;'"])+`)

// assigned finds each key= in a word.
var assigned = lazy(`([A-Za-z_][A-Za-z0-9_.-]*)=`)

// authWords are an account's auth property, which names no secret.
var authWords = []string{"claude_login", "none"}

// secretFor is whether v, the value of key, must not be shown.
func secretFor(key, v string) bool {
	v = strings.Trim(strings.TrimSuffix(v, ","), "'\"")
	if strings.EqualFold(key, "auth") && has(authWords, v) {
		return false
	}
	return credentialKey(key) && !plainSetting(v) || credentialValue(v)
}

// hide is a word as bullets, but for the comma that ends it.
func hide(w string) string {
	if v, ok := strings.CutSuffix(w, ","); ok {
		return bullets(v) + ","
	}
	return bullets(w)
}

// maskAssigned hides the values in a word that assigns, from the first
// that is a secret on.
func maskAssigned(w string) string {
	for _, at := range assigned().FindAllStringSubmatchIndex(w, -1) {
		if secretFor(w[at[2]:at[3]], w[at[1]:]) {
			return w[:at[1]] + hide(w[at[1]:])
		}
	}
	return w
}

// maskStatement is a statement with whatever looks like a credential in it
// as bullets, one per character, so a cursor keeps its place. What follows
// FROM is a reference or a source: only a URL's userinfo is masked there.
func maskStatement(s string) string {
	const (
		none   = iota
		value  // the word is the value of key
		from   // the word is a reference or a source
		header // the word is a header's name
		field  // the word is its value, or FROM
	)
	next, key, prev := none, "", ""
	s = words().ReplaceAllStringFunc(s, func(w string) string {
		is, last := next, prev
		next, prev = none, strings.Trim(w, "'\"")
		if is == from {
			if knownToken().MatchString(w) { // the secret itself, not a reference
				return hide(w)
			}
			return w
		}
		if w == "=" { // key = value
			if next, key = value, last; is == field {
				next = field
			}
			return w
		}
		switch strings.ToUpper(w) {
		case "FROM":
			next = from
			return w
		case "HEADER":
			next = header
			return w
		}
		switch is {
		case value:
			if secretFor(key, w) {
				return hide(w)
			}
			return w
		case field:
			return hide(w)
		case header:
			if i := strings.IndexByte(w, '='); i >= 0 && i+1 < len(w) {
				return w[:i+1] + hide(w[i+1:])
			}
			next = field
			return w
		}
		if v, ok := strings.CutPrefix(w, "="); ok { // key =value
			if secretFor(last, v) {
				return "=" + hide(v)
			}
			return w
		}
		if k, ok := strings.CutSuffix(w, "="); ok { // key= value
			next, key = value, strings.Trim(k, "'\"")
			return w
		}
		if m := maskAssigned(w); m != w {
			return m
		}
		if credentialValue(strings.Trim(w, "'\"")) && !strings.Contains(w, "=") {
			return hide(w)
		}
		return w
	})
	return maskURL(s)
}

// maskText is maskStatement for a sentence, where a quote may be an
// apostrophe.
func maskText(s string) string {
	l := strings.Split(s, " ")
	for i, w := range l {
		if credentialValue(strings.Trim(w, "'\"")) {
			l[i] = bullets(w)
		} else {
			l[i] = maskAssigned(w)
		}
	}
	return maskURL(strings.Join(l, " "))
}

// withoutIdentity is SHOW CREATE ACCOUNT without the account's identity
// label, which no screen shows, and a comment that says so.
func withoutIdentity(s string) string {
	w := words().FindAllStringIndex(s, -1)
	for i := 1; i+2 < len(w); i++ {
		if s[w[i][0]:w[i][1]] != "identity" || s[w[i+1][0]:w[i+1][1]] != "=" {
			continue
		}
		before, after := s[:w[i-1][1]], s[w[i+2][1]:]
		if !strings.HasSuffix(s[:w[i+2][1]], ",") {
			before = strings.TrimSuffix(before, ",")
		}
		return "-- The identity label is left out here, and applying this would clear it. e exports it whole.\n" + before + after
	}
	return s
}

func maskURL(s string) string {
	return userinfo().ReplaceAllStringFunc(s, func(u string) string {
		if u, ok := strings.CutSuffix(u, "@"); ok {
			return "://" + bullets(u[3:]) + "@"
		}
		return "://" + bullets(u[3:])
	})
}
