package manifest

import "github.com/ramazanpolat/claude-playbooks/internal/credential"

// LooksLikeSecretKey reports whether key names what is likely a credential
// (internal/credential, which also judges a value by its shape).
func LooksLikeSecretKey(key string) bool { return credential.Key(key) }

// PlainSetting reports whether a value cannot be a secret, so that a
// credential-looking key holding it is a setting: MAX_THINKING_TOKENS=8000.
func PlainSetting(v string) bool { return credential.Plain(v) }
