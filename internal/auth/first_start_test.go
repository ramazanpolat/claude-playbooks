package auth

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestMarkOnboarded(t *testing.T) {
	for _, c := range []struct{ name, in, want string }{
		{"no file", "", `{"hasCompletedOnboarding":true}`},
		{"null", "null", `{"hasCompletedOnboarding":true}`},
		{"the rest is kept", `{"big":12345678901234567890,"theme":"dark"}`, `{"big":12345678901234567890,"hasCompletedOnboarding":true,"theme":"dark"}`},
		{"a value is kept", `{"hasCompletedOnboarding":false}`, `{"hasCompletedOnboarding":false}`},
	} {
		dir := t.TempDir()
		p := filepath.Join(dir, StateFileName)
		if c.in != "" {
			if err := os.WriteFile(p, []byte(c.in), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if err := MarkOnboarded(dir); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]json.RawMessage
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		if got, _ := json.Marshal(m); string(got) != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}

	// A file that is not JSON is left as it is.
	dir := t.TempDir()
	p := filepath.Join(dir, StateFileName)
	if err := os.WriteFile(p, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := MarkOnboarded(dir); err == nil {
		t.Error("a broken file passed")
	}
	if b, _ := os.ReadFile(p); string(b) != "{broken" {
		t.Errorf("a broken file was changed: %s", b)
	}

	// Through a link, whose target keeps its own permissions.
	dir = t.TempDir()
	real := filepath.Join(t.TempDir(), "state.json")
	if err := os.WriteFile(real, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, filepath.Join(dir, StateFileName)); err != nil {
		t.Fatal(err)
	}
	if err := MarkOnboarded(dir); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Lstat(filepath.Join(dir, StateFileName)); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the link was replaced: %v %v", fi, err)
	}
}

func TestAPIKeyAnswer(t *testing.T) {
	for in, want := range map[string]KeyAnswer{
		"":                               KeyNotAsked,
		"{}":                             KeyNotAsked,
		`{"customApiKeyResponses":null}`: KeyNotAsked,
		`{"customApiKeyResponses":{"approved":[],"rejected":[]}}`:       KeyNotAsked,
		`{"customApiKeyResponses":{"approved":[],"rejected":["x"]}}`:    KeyRejected,
		`{"customApiKeyResponses":{"approved":["y"],"rejected":["x"]}}`: KeyAnswered,
		`{"customApiKeyResponses":"new shape"}`:                         KeyAnswered,
		"{broken":                                                       KeyAnswered,
	} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, StateFileName), []byte(in), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := APIKeyAnswer(dir); got != want {
			t.Errorf("%s: %v, want %v", in, got, want)
		}
	}
}
