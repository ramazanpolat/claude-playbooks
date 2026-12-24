package cmd

import (
	"regexp"
	"strings"

	"github.com/ramazanpolat/claude-playbooks/internal/credential"
)

// The request is the one input cpb ask sends that the user typed, so it is
// checked before anything is sent: a credential typed into it would reach
// the model as typed. What is found is named by its key or its kind, never
// by its value.

// askKeyValue is KEY=value or KEY: value in free text.
var askKeyValue = regexp.MustCompile(`\b([A-Za-z][A-Za-z0-9_]{2,})\s*[=:]\s*['"]?([^\s'"]+)`)

// askRefShape is a value that is a reference, not a credential: a scheme and
// a colon (keychain:x, op://v/i/f, vault:x), or a placeholder.
var askRefShape = regexp.MustCompile(`^([a-z][a-z0-9+.-]*:|<[^<>]+>$)`)

// askURLPassword is a URL that carries a password: scheme://user:pass@host.
var askURLPassword = regexp.MustCompile(`[a-zA-Z][a-zA-Z0-9+.-]*://[^/\s:@]+:[^/\s@]+@`)

// askLongHex and askLongRun are long unbroken runs a key or a token is made
// of; a run that follows a word naming a hash (sha256, commit) is a hash.
// Only a request is judged by them: a stored value may be any long id.
var (
	askLongHex = regexp.MustCompile(`\b[0-9a-fA-F]{32,}\b`)
	askLongRun = regexp.MustCompile(`\b[A-Za-z0-9_-]{40,}\b`)
	askHashCue = regexp.MustCompile(`(?i)(sha1|sha256|sha|hash|commit|digest|checksum)[\s:=-]*$`)
)

// askRequestCredential describes the first credential-shaped thing in
// request, "" when there is none.
func askRequestCredential(request string) string {
	for _, m := range askKeyValue.FindAllStringSubmatch(request, -1) {
		key, value := m[1], m[2]
		if !credential.Key(key) || credential.Plain(value) || askRefShape.MatchString(value) {
			continue
		}
		if strings.Trim(value, ".*x") == "" {
			continue // a value left out: KEY=..., KEY=xxx
		}
		return key + "=..."
	}
	if askURLPassword.MatchString(request) {
		return "a URL with a password in it"
	}
	if kind := credential.Shape(request); kind != "" {
		return "a word shaped like " + kind
	}
	for _, re := range []*regexp.Regexp{askLongHex, askLongRun} {
		for _, loc := range re.FindAllStringIndex(request, -1) {
			word := request[loc[0]:loc[1]]
			if askHashCue.MatchString(request[:loc[0]]) {
				continue
			}
			if re == askLongRun && !(strings.ContainsAny(word, "0123456789") && strings.IndexFunc(word, isLetter) >= 0) {
				continue
			}
			return "a long key-shaped word"
		}
	}
	return ""
}

func isLetter(r rune) bool { return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') }
