package auth

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// onboardedKey is Claude Code's own mark that its first-start questions are
// done. Without it an interactive start asks for a login method even when
// CLAUDE_CODE_OAUTH_TOKEN holds a token (observed on 2.1.358); claude -p
// does not ask.
const onboardedKey = "hasCompletedOnboarding"

// readState is configDir's .claude.json by key, empty when there is none.
func readState(configDir string) (map[string]json.RawMessage, error) {
	path := filepath.Join(configDir, StateFileName)
	state := map[string]json.RawMessage{}
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return state, nil
	}
	if err := json.Unmarshal(data, &state); err != nil {
		return nil, fmt.Errorf("invalid %s at %s: %w", StateFileName, path, err)
	}
	if state == nil { // the file says null
		state = map[string]json.RawMessage{}
	}
	return state, nil
}

// MarkOnboarded sets Claude Code's onboarding mark in configDir's
// .claude.json when the file does not have one, so an interactive start
// uses the token it is given. A value that is there stays, false included,
// and so does everything else in the file.
func MarkOnboarded(configDir string) error {
	state, err := readState(configDir)
	if err != nil {
		return err
	}
	if _, ok := state[onboardedKey]; ok {
		return nil
	}
	state[onboardedKey] = json.RawMessage("true")
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	// Through a link, to the file it names, never at wider permissions.
	dest, err := linkDestination(filepath.Join(configDir, StateFileName))
	if err != nil {
		return err
	}
	mode := os.FileMode(0o600)
	if info, err := os.Stat(dest); err == nil {
		mode &= info.Mode().Perm()
	}
	return writeFileWithMode(dest, append(data, '\n'), mode)
}

// KeyAnswer is what configDir's .claude.json says about Claude Code's
// question whether to use an API key from the environment.
type KeyAnswer int

const (
	KeyNotAsked KeyAnswer = iota // no answer kept: the next interactive start asks
	KeyRejected                  // only refusals kept: a start goes to the login
	KeyAnswered                  // a key was approved, or the file cannot be read
)

// APIKeyAnswer reads it. The file names keys by their last characters, and
// cpb does not know the key an account names by reference, so an approval
// of any key counts: cpb then says nothing rather than something wrong.
func APIKeyAnswer(configDir string) KeyAnswer {
	state, err := readState(configDir)
	if err != nil {
		return KeyAnswered
	}
	var r struct {
		Approved []json.RawMessage `json:"approved"`
		Rejected []json.RawMessage `json:"rejected"`
	}
	if raw, ok := state["customApiKeyResponses"]; ok && json.Unmarshal(raw, &r) != nil {
		return KeyAnswered
	}
	switch {
	case len(r.Approved) > 0:
		return KeyAnswered
	case len(r.Rejected) > 0:
		return KeyRejected
	}
	return KeyNotAsked
}
