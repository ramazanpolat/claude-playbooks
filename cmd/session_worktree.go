package cmd

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/ramazanpolat/claude-playbooks/internal/settings"
)

// sessionWorktree is the linked git worktree a session works in: its folder,
// and the branch checked out there, null when HEAD names none.
type sessionWorktree struct {
	Path   string  `json:"path"`
	Branch *string `json:"branch"`
}

// worktreeOf is the linked git worktree dir is in, nil when it is in none: in
// a main checkout, a submodule or no repository. It reads git's own small
// files and runs no git.
func worktreeOf(dir string) *sessionWorktree {
	if !filepath.IsAbs(dir) {
		return nil
	}
	for d := filepath.Clean(dir); ; d = filepath.Dir(d) {
		f := filepath.Join(d, ".git")
		if fi, err := os.Lstat(f); err == nil {
			// A submodule has a .git file too. Only the folder a linked
			// worktree's names has a commondir file, which leads to the
			// repository it shares.
			g := ""
			if fi.Mode().IsRegular() {
				g = gitDirOf(f)
			}
			if g == "" {
				return nil
			}
			if c, err := os.Lstat(filepath.Join(g, "commondir")); err != nil || !c.Mode().IsRegular() {
				return nil
			}
			w := &sessionWorktree{Path: d}
			if b, err := settings.ReadFile(filepath.Join(g, "HEAD")); err == nil {
				if br, ok := strings.CutPrefix(strings.TrimSpace(string(b)), "ref: refs/heads/"); ok {
					w.Branch = optStr(br)
				}
			}
			return w
		}
		if filepath.Dir(d) == d {
			return nil
		}
	}
}

// sessionWorktreeOf is the worktree of the first of a session's folders that
// is in one. A session is often started in the main checkout and works in a
// worktree from there, so the folders its transcript names come first.
func sessionWorktreeOf(dirs ...string) *sessionWorktree {
	for _, d := range dirs {
		if w := worktreeOf(d); w != nil {
			return w
		}
	}
	return nil
}
