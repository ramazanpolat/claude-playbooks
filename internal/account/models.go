package account

import (
	"errors"
	"regexp"
	"strings"

	"github.com/ramazanpolat/claude-playbooks/internal/manifest"
)

// The models an account can use (SPEC.md, "Account failover"): a closed list
// of model id patterns, the account's models property, or DEFAULTS'
// machine_models for the machine's own login. No list (nil) is "not known";
// an empty one says nothing is usable there. cpb never asks a provider.

// modelPattern is what a pattern holds: a model id's characters, and * for
// any run of them. No brackets: a model's [1m] is left out before matching.
var modelPattern = regexp.MustCompile(`^[A-Za-z0-9*._:@/-]{1,128}$`)

// CheckModelPattern refuses a pattern no model id could match. It never
// quotes the pattern back.
func CheckModelPattern(p string) error {
	if strings.ContainsAny(p, "[]") {
		return errors.New("a model pattern is written without [1m]: claude-opus-* holds claude-opus-5-5[1m] too")
	}
	if !modelPattern.MatchString(p) {
		return errors.New("a model pattern is one model id, with * for any part of it ('claude-opus-*')")
	}
	return nil
}

// ModelsOf is a stated list as it is kept: the comma-joined items of value,
// never nil, so an empty list stays apart from none.
func ModelsOf(value string) []string {
	out := []string{}
	for _, item := range strings.Split(value, ",") {
		if item = strings.TrimSpace(item); item != "" {
			out = append(out, item)
		}
	}
	return out
}

// QuoteModels is a list as TOML.
func QuoteModels(list []string) string {
	q := make([]string, len(list))
	for i, p := range list {
		q[i] = manifest.QuoteTOML(p)
	}
	return "[" + strings.Join(q, ", ") + "]"
}

// ModelIn reports whether a list holds a model: its id, without a [1m] at
// the end, matches one of the patterns whole.
func ModelIn(list []string, model string) bool {
	if i := strings.IndexByte(model, '['); i > 0 && strings.HasSuffix(model, "]") {
		model = model[:i]
	}
	for _, p := range list {
		re := strings.ReplaceAll(regexp.QuoteMeta(p), `\*`, ".*")
		if ok, err := regexp.MatchString("^(?:"+re+")$", model); err == nil && ok {
			return true
		}
	}
	return false
}
