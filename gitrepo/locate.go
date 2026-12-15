package gitrepo

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
)

// Clone describes a local git clone as discovered by Locate.
//
// All paths are absolute and exactly as git reports them. Git resolves the
// repository discovery path with the operating system (chdir plus getcwd),
// so symlinks in the path leading to the repository are resolved to their
// canonical target: locating through a symlinked directory reports the
// realpath, not the symlink spelling. Callers that compare paths across
// observations should canonicalize consistently rather than assume either
// spelling.
//
// Toplevel is the root of the working tree. GitDir is the git directory of
// this specific worktree. CommonDir is the git directory shared by every
// worktree of the clone and is the natural clone identity: it is identical
// no matter which worktree or subdirectory Locate runs in.
//
// For an ordinary clone or the main worktree, GitDir == CommonDir and
// Worktree is empty. For a linked worktree created with "git worktree add",
// GitDir is the worktree-specific <common>/worktrees/<name> directory and
// Worktree is its basename, which is the name git itself uses for the
// worktree.
type Clone struct {
	Toplevel  string
	GitDir    string
	CommonDir string
	Worktree  string
}

// Locate discovers the clone containing dir, which may be the repository
// root or any subdirectory. It works in a fresh "git init" repository with
// no commits and no remotes, in linked worktrees, and in submodules.
//
// Bare repositories have no working tree and are outside the scope of this
// package; locating one fails with ErrorKindCommand because git cannot
// report a toplevel for them.
func Locate(ctx context.Context, dir string, opts ...Option) (Clone, error) {
	cfg := makeConfig(opts)
	if dir == "" {
		return Clone{}, newError("locate", ErrorKindUsage, dir, "git rev-parse", "dir is empty")
	}
	out, err := runGit(ctx, cfg, dir, "locate", "git rev-parse",
		"rev-parse", "--path-format=absolute", "--git-dir", "--git-common-dir", "--show-toplevel")
	if err != nil {
		return Clone{}, err
	}
	lines := strings.Split(out, "\n")
	if len(lines) != 3 {
		return Clone{}, newError("locate", ErrorKindAmbiguous, dir, "git rev-parse",
			fmt.Sprintf("expected 3 output lines, got %d", len(lines)))
	}
	for _, line := range lines {
		if line == "" || !filepath.IsAbs(line) {
			return Clone{}, newError("locate", ErrorKindAmbiguous, dir, "git rev-parse",
				"rev-parse reported an empty or non-absolute path")
		}
	}
	clone := Clone{
		GitDir:    lines[0],
		CommonDir: lines[1],
		Toplevel:  lines[2],
	}
	if clone.GitDir != clone.CommonDir {
		clone.Worktree = filepath.Base(clone.GitDir)
	}
	return clone, nil
}

// Superproject returns the working tree of the superproject containing dir,
// as reported by "git rev-parse --show-superproject-working-tree". It
// returns an empty string and a nil error when dir is not inside a
// submodule, so the absent-superproject case is distinguishable from
// failure by the error alone.
func Superproject(ctx context.Context, dir string, opts ...Option) (string, error) {
	cfg := makeConfig(opts)
	if dir == "" {
		return "", newError("superproject", ErrorKindUsage, dir, "git rev-parse", "dir is empty")
	}
	out, err := runGit(ctx, cfg, dir, "superproject", "git rev-parse",
		"rev-parse", "--path-format=absolute", "--show-superproject-working-tree")
	if err != nil {
		return "", err
	}
	if out != "" && !filepath.IsAbs(out) {
		return "", newError("superproject", ErrorKindAmbiguous, dir, "git rev-parse",
			"rev-parse reported a non-absolute superproject path")
	}
	return out, nil
}
