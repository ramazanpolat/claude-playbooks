package cmd

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// unverifiable is every way a release's checksums can fail to vouch for the
// asset without speaking against it: what the server does for SHA256SUMS,
// and what the message says.
var unverifiable = []struct {
	name string
	sums http.HandlerFunc
	why  string
}{
	{"none published", http.NotFound, "publishes no SHA256SUMS"},
	{"refused", func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "x", http.StatusForbidden) }, "HTTP 403"},
	{"cut short", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "1000")
		_, _ = w.Write([]byte("abc"))
	}, "could not be"},
	{"another asset only", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintln(w, strings.Repeat("ab", 32)+"  cpb-plan9-mips")
	}, "not listed in"},
	{"empty", func(http.ResponseWriter, *http.Request) {}, "not listed in"},
}

// sumsLists is every shape a list may have, and what it says of the asset
// whose right hash is good: "" when it vouches for it, else what the refusal
// says. cpb self-update, install.sh and the npx shim read each the same way.
var sumsLists = []struct {
	name string
	list func(good, asset string) string
	why  string
}{
	{"CRLF, another hash", func(_, a string) string { return otherHash + "  " + a + "\r\n" }, "checksum mismatch"},
	{"CRLF, the right hash", func(g, a string) string { return g + "  " + a + "\r\n" }, ""},
	{"CRLF, binary mode, another hash", func(_, a string) string { return otherHash + " *" + a + "\r\n" }, "checksum mismatch"},
	{"a third field, another hash", func(_, a string) string { return otherHash + "  " + a + "  note\n" }, "checksum mismatch"},
	{"a third field, the right hash", func(g, a string) string { return g + "  " + a + "  note\n" }, ""},
	{"a third field, not a hash", func(_, a string) string { return "1234  " + a + "  note\n" }, "malformed"},
	{"a signature with another hash first", func(g, a string) string { return otherHash + "  " + a + ".sig\n" + g + "  " + a + "\n" }, ""},
	{"a signature with another hash last", func(g, a string) string { return g + "  " + a + "\n" + otherHash + "  " + a + ".sig\n" }, ""},
	{"only a signature, with the right hash", func(g, a string) string { return g + "  " + a + ".sig\n" }, "not listed in"},
}

var otherHash = strings.Repeat("ab", 32)

// The asset assetServer serves, and its name here.
const servedAsset = "#!/bin/sh\necho cpb version v9.9.9\n"

var servedName = fmt.Sprintf("cpb-%s-%s", runtime.GOOS, runtime.GOARCH)

// assetServer serves one release, v9.9.9, whose asset runs, with sums
// answering for its SHA256SUMS.
func assetServer(t *testing.T, sums http.HandlerFunc) *httptest.Server {
	t.Helper()
	asset := "/v9.9.9/" + servedName
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/releases"):
			fmt.Fprint(w, `[{"tag_name":"v9.9.9"}]`)
		case r.URL.Path == asset:
			fmt.Fprint(w, servedAsset)
		case r.URL.Path == "/v9.9.9/SHA256SUMS":
			sums(w, r)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// A download that cannot be verified is not installed, --force included:
// the running binary stays and the message names the flag that allows it.
func TestSelfUpdateRefusesWhatItCannotVerify(t *testing.T) {
	cases := append(unverifiable[:len(unverifiable):len(unverifiable)], struct {
		name string
		sums http.HandlerFunc
		why  string
	}{"too large", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, strings.Repeat("x", 70*1024)) }, "exceeds"})
	if f := selfUpdateCmd.Flags().Lookup("allow-unverified"); f == nil || f.DefValue != "false" {
		t.Fatalf("--allow-unverified: %+v", f)
	}
	for _, c := range cases {
		for _, force := range []bool{false, true} {
			exe := newExecutable(t)
			cfg := baseConfig(exe, assetServer(t, c.sums))
			cfg.currentVersion, cfg.force = "v9.0.0", force
			var out strings.Builder
			err := selfUpdate(&out, cfg)
			if err == nil || !strings.Contains(err.Error(), c.why) || !strings.Contains(err.Error(), "--allow-unverified") {
				t.Errorf("%s (force %v): %v\n%s", c.name, force, err, out.String())
			}
			if data, _ := os.ReadFile(exe); string(data) != "OLD-BINARY" {
				t.Errorf("%s (force %v): the binary was replaced", c.name, force)
			}
		}
		exe := newExecutable(t)
		cfg := baseConfig(exe, assetServer(t, c.sums))
		cfg.currentVersion, cfg.unverified = "v9.0.0", true
		var out strings.Builder
		if err := selfUpdate(&out, cfg); err != nil || !strings.Contains(out.String(), "Warning: ") || !strings.Contains(out.String(), c.why) {
			t.Errorf("%s, allowed: %v\n%s", c.name, err, out.String())
		}
		if !strings.Contains(installed(t, exe), "v9.9.9") {
			t.Errorf("%s, allowed: not installed", c.name)
		}
	}
}

// --allow-unverified is for a download nothing vouches for. One the
// checksums speak against is refused with it too.
func TestSelfUpdateAllowUnverifiedStillRefusesAMismatch(t *testing.T) {
	for want, hash := range map[string]string{"checksum mismatch": strings.Repeat("ab", 32), "malformed": "1234"} {
		srv := sumsReleaseServer(t, "v9.9.9", "cpb version v9.9.9", func(asset, _ string) string { return hash + "  " + asset + "\n" })
		defer srv.Close()
		exe := newExecutable(t)
		cfg := baseConfig(exe, srv)
		cfg.currentVersion, cfg.unverified = "v9.0.0", true
		if err := selfUpdate(&strings.Builder{}, cfg); err == nil || !strings.Contains(err.Error(), want) || installed(t, exe) != "OLD-BINARY" {
			t.Errorf("%s: %v", want, err)
		}
	}
}

// What a list says of the asset does not depend on its line ends, on a third
// field, or on another name that contains the asset's. A list that speaks
// against the asset refuses it with --allow-unverified too.
func TestSelfUpdateReadsTheList(t *testing.T) {
	for _, c := range sumsLists {
		srv := assetServer(t, func(w http.ResponseWriter, _ *http.Request) {
			fmt.Fprint(w, c.list(scriptDigest(servedAsset), servedName))
		})
		for _, allow := range []bool{false, true} {
			exe := newExecutable(t)
			cfg := baseConfig(exe, srv)
			cfg.currentVersion, cfg.unverified = "v9.0.0", allow
			var out strings.Builder
			err := selfUpdate(&out, cfg)
			if c.why == "" || (allow && c.why == "not listed in") {
				if err != nil || !strings.Contains(installed(t, exe), "v9.9.9") || strings.Contains(out.String(), "verified (sha256)") != (c.why == "") {
					t.Errorf("%s (allow %v): %v\n%s", c.name, allow, err, out.String())
				}
				continue
			}
			if err == nil || !strings.Contains(err.Error(), c.why) || installed(t, exe) != "OLD-BINARY" {
				t.Errorf("%s (allow %v): %v\n%s", c.name, allow, err, out.String())
			}
		}
	}
}

// The download is not executable while nothing has vouched for it yet.
func TestSelfUpdateMakesOnlyACheckedDownloadExecutable(t *testing.T) {
	exe := newExecutable(t)
	var modes []os.FileMode
	srv := assetServer(t, func(w http.ResponseWriter, _ *http.Request) {
		staged, _ := filepath.Glob(filepath.Join(filepath.Dir(exe), ".cpb.update-*"))
		for _, p := range staged {
			if fi, err := os.Stat(p); err == nil {
				modes = append(modes, fi.Mode().Perm())
			}
		}
		fmt.Fprintln(w, scriptDigest(servedAsset)+"  "+servedName)
	})
	cfg := baseConfig(exe, srv)
	cfg.currentVersion = "v9.0.0"
	if err := selfUpdate(&strings.Builder{}, cfg); err != nil {
		t.Fatal(err)
	}
	if len(modes) != 1 || modes[0]&0o111 != 0 {
		t.Errorf("staged download while its checksum is fetched: %v, want one file with no execute bit", modes)
	}
	if fi, err := os.Stat(exe); err != nil || fi.Mode().Perm() != 0o755 {
		t.Errorf("installed: %v %v", fi, err)
	}
}
