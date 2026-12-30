package grammar

import (
	"regexp"
	"strings"
	"unicode"

	"github.com/ramazanpolat/claude-playbooks/internal/credential"
	"github.com/ramazanpolat/claude-playbooks/internal/manifest"
)

// typedNote ends every refusal of a word that stands where only a reference
// may: the word may be the secret itself, so no message repeats it, and the
// person is told where it is now.
const typedNote = ". What was typed is not repeated here, but it now stands in your shell's history: if it was a real value, replace it at its provider"

// createSecret reads the rest of CREATE SECRET [IF NOT EXISTS] '<ref>'
// [--dry-run] [--json]. There is no clause for the value: cpb asks for it
// at the person's terminal. Any other word may be that value, so no error
// here quotes one.
func (p *parser) createSecret(s *Stmt) *Error {
	if p.file {
		return errAt(s.Pos, "CREATE SECRET asks a person for a value, so it is typed at a terminal, never in a playbook file: a file names the reference it needs, and cpb play asks for one that is not stored yet")
	}
	if s.OrReplace || s.OrAlter {
		return errAt(s.Pos, "CREATE SECRET takes no OR REPLACE or OR ALTER: a stored value is never replaced. Store the new value under a new name, then point to that one")
	}
	if err := p.ifNotExists(s); err != nil {
		return err
	}
	p.quiet = true
	t, err := p.source("CREATE SECRET", "'<ref>'")
	if err != nil {
		return err
	}
	if !CreatesRef(t.Text) {
		return errAt(t.Pos, "not a secret reference: CREATE SECRET takes the name to store under, 'cpb:<name>' (a lowercase letter or digit, then up to 63 of a-z, 0-9, '.', '_' and '-'), and cpb asks for the value itself"+typedNote)
	}
	s.Name = t.Text
	for !p.atEnd() {
		switch p.kw("--dry-run", "--json") {
		case "--dry-run":
			s.DryRun = true
		case "--json":
			s.JSON = true
		default:
			return errAt(p.pos(), "CREATE SECRET takes the reference alone, then --dry-run or --json: cpb asks for the value itself"+typedNote)
		}
	}
	p.note("--dry-run", "--json")
	return nil
}

// CreatesRef reports whether CREATE SECRET takes ref as the name to store a
// secret under: a reference on one line that is not itself shaped like a
// credential, a connection string with its password in it included.
func CreatesRef(ref string) bool {
	return manifest.LooksLikeRef(ref) && manifest.ValidateCPBRef(ref) == nil &&
		strings.IndexFunc(ref, unicode.IsControl) < 0 && credential.Shape(ref) == "" &&
		!urlPassword.MatchString(ref)
}

// urlPassword is scheme://user:password@host.
var urlPassword = regexp.MustCompile(`://[^/\s:@]*:[^/\s@]+@`)

// AboutSecret reports whether words, a command line's, may be a CREATE SECRET
// however misspelt: one of them says secret, or is shaped like a reference.
// What else they hold may then be the value, so nothing repeats them.
func AboutSecret(words []string) bool {
	for _, w := range strings.Fields(strings.Join(words, " ")) {
		if strings.Contains(strings.ToLower(w), "secret") || manifest.LooksLikeRef(strings.Trim(w, "'\";,")) {
			return true
		}
	}
	return false
}

// notARef refuses a word that stands where FROM takes a reference. The word
// may be the value itself, so it is never quoted back.
func notARef(t Token) *Error {
	msg := "not a secret reference: use a scheme form such as 'cpb:<name>' (CREATE SECRET 'cpb:<name>' stores its value), 'keychain:<service>' or 'op://<vault>/<item>/<field>' (the value itself is never stored)"
	if !t.Quoted && unquoteArg(t.Text) != t.Text {
		msg += "; this word still has its quote marks on it: leave them out, or give the whole statement as one quoted argument"
	}
	return errAt(t.Pos, msg)
}
