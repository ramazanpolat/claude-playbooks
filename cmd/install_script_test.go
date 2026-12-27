package cmd

import (
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// runInstallScript runs install.sh under sh against a local server, under a
// scratch HOME, and returns its output and the installed file's path.
func runInstallScript(t *testing.T, base, sh string, env ...string) (string, string, error) {
	t.Helper()
	home := t.TempDir()
	dir := filepath.Join(home, "bin")
	script, err := filepath.Abs("../install.sh")
	if err != nil {
		t.Fatal(err)
	}
	c := exec.Command(sh, script)
	c.Dir = home
	c.Env = append([]string{
		"HOME=" + home, "TMPDIR=" + home, "PATH=" + systemPath,
		"CPB_INSTALL_VERSION=v9.9.9", "CPB_INSTALL_DIR=" + dir, "CPB_INSTALL_DOWNLOAD_BASE=" + base,
	}, env...)
	out, err := c.CombinedOutput()
	return string(out), filepath.Join(dir, "cpb"), err
}

// systemPath is where install.sh finds curl and the rest: the tests' own
// PATH (internal/testenv) has no curl.
const systemPath = "/usr/bin:/bin:/usr/sbin:/sbin"

// shells is sh, and dash where the machine has one.
func shells(t *testing.T) []string {
	t.Helper()
	if _, err := os.Stat("/usr/bin/curl"); err != nil {
		t.Skip("install.sh needs curl")
	}
	out := []string{"/bin/sh"}
	for _, p := range []string{"/bin/dash", "/usr/bin/dash"} {
		if _, err := os.Stat(p); err == nil {
			return append(out, p)
		}
	}
	return out
}

// install.sh installs no binary it could not verify, unless
// CPB_INSTALL_ALLOW_UNVERIFIED=1 says so.
func TestInstallScriptRefusesWhatItCannotVerify(t *testing.T) {
	for _, sh := range shells(t) {
		for _, c := range unverifiable {
			if c.name == "cut short" {
				continue // retried like any download (three attempts, two seconds apart)
			}
			srv := assetServer(t, c.sums)
			for _, allow := range []string{"", "0", "yes"} {
				out, bin, err := runInstallScript(t, srv.URL, sh, "CPB_INSTALL_ALLOW_UNVERIFIED="+allow)
				if err == nil || !strings.Contains(out, "Error:") || !strings.Contains(out, c.why) || !strings.Contains(out, "CPB_INSTALL_ALLOW_UNVERIFIED=1") || !strings.Contains(out, "Nothing was installed") {
					t.Errorf("%s, %s, allow %q: %v\n%s", sh, c.name, allow, err, out)
				}
				if _, serr := os.Stat(bin); !os.IsNotExist(serr) {
					t.Errorf("%s, %s, allow %q: a binary was installed", sh, c.name, allow)
				}
			}
			out, bin, err := runInstallScript(t, srv.URL, sh, "CPB_INSTALL_ALLOW_UNVERIFIED=1")
			if err != nil || !strings.Contains(out, "Warning:") || !strings.Contains(out, c.why) {
				t.Errorf("%s, %s, allowed: %v\n%s", sh, c.name, err, out)
			}
			if _, serr := os.Stat(bin); serr != nil {
				t.Errorf("%s, %s, allowed: %v", sh, c.name, serr)
			}
		}
	}
}

// A machine with no sha256 tool cannot verify anything: refused the same way.
func TestInstallScriptNeedsASHA256Tool(t *testing.T) {
	sh := shells(t)[0]
	path := t.TempDir()
	for _, tool := range []string{"awk", "cat", "chmod", "curl", "cut", "dirname", "grep", "head", "mkdir", "mktemp", "mv", "rm", "sleep", "sort", "tr", "uname"} {
		for _, dir := range strings.Split(systemPath, ":") {
			if p := filepath.Join(dir, tool); os.Symlink(p, filepath.Join(path, tool)) == nil {
				if _, err := os.Stat(p); err == nil {
					break
				}
				_ = os.Remove(filepath.Join(path, tool))
			}
		}
	}
	srv := assetServer(t, func(w http.ResponseWriter, _ *http.Request) {
		for _, a := range []string{"darwin-arm64", "darwin-amd64", "linux-arm64", "linux-amd64"} {
			fmt.Fprintln(w, strings.Repeat("ab", 32)+"  cpb-"+a)
		}
	})
	out, bin, err := runInstallScript(t, srv.URL, sh, "PATH="+path)
	if _, serr := os.Stat(bin); err == nil || !strings.Contains(out, "neither sha256sum nor shasum") || !os.IsNotExist(serr) {
		t.Errorf("%v %v\n%s", err, serr, out)
	}
	out, bin, err = runInstallScript(t, srv.URL, sh, "PATH="+path, "CPB_INSTALL_ALLOW_UNVERIFIED=1")
	if _, serr := os.Stat(bin); err != nil || !strings.Contains(out, "Warning: this machine") || serr != nil {
		t.Errorf("allowed: %v %v\n%s", err, serr, out)
	}
}

// A hash that is there and does not match refuses, allowed or not; one that
// matches installs and says so.
func TestInstallScriptChecksum(t *testing.T) {
	asset := "#!/bin/sh\necho cpb version v9.9.9\n"
	for _, sh := range shells(t) {
		line := func(hash string) http.HandlerFunc {
			return func(w http.ResponseWriter, _ *http.Request) {
				for _, a := range []string{"darwin-arm64", "darwin-amd64", "linux-arm64", "linux-amd64"} {
					fmt.Fprintln(w, hash+"  cpb-"+a)
				}
			}
		}
		out, bin, err := runInstallScript(t, assetServer(t, line(strings.Repeat("ab", 32))).URL, sh, "CPB_INSTALL_ALLOW_UNVERIFIED=1")
		if _, serr := os.Stat(bin); err == nil || !strings.Contains(out, "checksum mismatch") || !os.IsNotExist(serr) {
			t.Errorf("%s, mismatch: %v %v\n%s", sh, err, serr, out)
		}
		out, bin, err = runInstallScript(t, assetServer(t, line(scriptDigest(asset))).URL, sh)
		if _, serr := os.Stat(bin); err != nil || !strings.Contains(out, "Checksum verified (sha256).") || serr != nil {
			t.Errorf("%s, match: %v %v\n%s", sh, err, serr, out)
		}
	}
}

// install.sh reads a list as cpb self-update does (sumsLists).
func TestInstallScriptReadsTheList(t *testing.T) {
	for _, sh := range shells(t) {
		for _, c := range sumsLists {
			srv := assetServer(t, func(w http.ResponseWriter, _ *http.Request) {
				fmt.Fprint(w, c.list(scriptDigest(servedAsset), servedName))
			})
			for _, allow := range []string{"", "1"} {
				out, bin, err := runInstallScript(t, srv.URL, sh, "CPB_INSTALL_ALLOW_UNVERIFIED="+allow)
				_, serr := os.Stat(bin)
				if c.why == "" || (allow == "1" && c.why == "not listed in") {
					if err != nil || serr != nil || strings.Contains(out, "verified (sha256)") != (c.why == "") {
						t.Errorf("%s, %s, allow %q: %v %v\n%s", sh, c.name, allow, err, serr, out)
					}
					continue
				}
				if err == nil || !strings.Contains(out, c.why) || !os.IsNotExist(serr) {
					t.Errorf("%s, %s, allow %q: %v %v\n%s", sh, c.name, allow, err, serr, out)
				}
			}
		}
	}
}
