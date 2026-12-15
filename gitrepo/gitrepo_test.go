package gitrepo_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/procrastivity/remotekey/gitrepo"
)

// requireGit skips the test when no git binary is available. All tests in
// this package are integration tests against real git in temporary
// directories.
func requireGit(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary not available")
	}
}

// fixtureEnv strips GIT_* variables so fixture commands are not redirected
// by the surrounding development or CI environment, mirroring what the
// package itself does for its own invocations.
func fixtureEnv() []string {
	env := make([]string, 0, len(os.Environ()))
	for _, kv := range os.Environ() {
		if i := strings.IndexByte(kv, '='); i > 0 && strings.HasPrefix(kv[:i], "GIT_") {
			continue
		}
		env = append(env, kv)
	}
	return env
}

// fixture runs a git setup command. Fixtures intentionally use the standard
// environment (minus GIT_* leakage): they arrange the repository the way a
// user would, and the package under test is what must behave hermetically.
func fixture(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = fixtureEnv()
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("fixture git %s in %s: %v\n%s", strings.Join(args, " "), dir, err, out)
	}
	return strings.TrimSpace(string(out))
}

func initRepo(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	fixture(t, dir, "init", "-q")
}

// commitEmpty gives the repository one commit, required before linked
// worktrees can be created.
func commitEmpty(t *testing.T, dir string) {
	t.Helper()
	fixture(t, dir, "-c", "user.email=test@example.com", "-c", "user.name=test",
		"commit", "-q", "--allow-empty", "-m", "init")
}

func requireErrorKind(t *testing.T, err error, kind gitrepo.ErrorKind) *gitrepo.Error {
	t.Helper()
	if err == nil {
		t.Fatalf("expected %s error, got nil", kind)
	}
	var gitErr *gitrepo.Error
	if !errors.As(err, &gitErr) {
		t.Fatalf("expected *gitrepo.Error, got %T: %v", err, err)
	}
	if gitErr.Kind != kind {
		t.Fatalf("expected kind %s, got %s: %v", kind, gitErr.Kind, err)
	}
	return gitErr
}

func TestLocateFreshRepoNoCommits(t *testing.T) {
	requireGit(t)
	dir := filepath.Join(t.TempDir(), "repo")
	initRepo(t, dir)

	clone, err := gitrepo.Locate(context.Background(), dir)
	if err != nil {
		t.Fatalf("locate: %v", err)
	}
	wantGit := filepath.Join(dir, ".git")
	if clone.Toplevel != dir {
		t.Errorf("toplevel: got %q want %q", clone.Toplevel, dir)
	}
	if clone.GitDir != wantGit {
		t.Errorf("gitdir: got %q want %q", clone.GitDir, wantGit)
	}
	if clone.CommonDir != wantGit {
		t.Errorf("commondir: got %q want %q", clone.CommonDir, wantGit)
	}
	if clone.Worktree != "" {
		t.Errorf("worktree: got %q want empty for ordinary clone", clone.Worktree)
	}
}

func TestLocateFromSubdirectory(t *testing.T) {
	requireGit(t)
	dir := filepath.Join(t.TempDir(), "repo")
	initRepo(t, dir)
	sub := filepath.Join(dir, "a", "b")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}

	root, err := gitrepo.Locate(context.Background(), dir)
	if err != nil {
		t.Fatalf("locate root: %v", err)
	}
	fromSub, err := gitrepo.Locate(context.Background(), sub)
	if err != nil {
		t.Fatalf("locate subdir: %v", err)
	}
	if root != fromSub {
		t.Errorf("subdirectory resolution differs:\nroot: %+v\nsub:  %+v", root, fromSub)
	}
}

func TestLocateNotARepo(t *testing.T) {
	requireGit(t)
	dir := t.TempDir()

	err := locateErr(t, dir)
	requireErrorKind(t, err, gitrepo.ErrorKindNotARepo)

	err = locateErr(t, filepath.Join(dir, "does-not-exist"))
	requireErrorKind(t, err, gitrepo.ErrorKindNotARepo)
}

func locateErr(t *testing.T, dir string) error {
	t.Helper()
	clone, err := gitrepo.Locate(context.Background(), dir)
	if err == nil {
		t.Fatalf("expected error, got clone %+v", clone)
	}
	return err
}

func TestLocateLinkedWorktree(t *testing.T) {
	requireGit(t)
	base := t.TempDir()
	main := filepath.Join(base, "main")
	initRepo(t, main)
	commitEmpty(t, main)
	linked := filepath.Join(base, "linked")
	fixture(t, main, "worktree", "add", linked)

	clone, err := gitrepo.Locate(context.Background(), linked)
	if err != nil {
		t.Fatalf("locate linked worktree: %v", err)
	}
	mainGit := filepath.Join(main, ".git")
	if clone.CommonDir != mainGit {
		t.Errorf("commondir: got %q want %q (shared with main worktree)", clone.CommonDir, mainGit)
	}
	wantGitDir := filepath.Join(mainGit, "worktrees", "linked")
	if clone.GitDir != wantGitDir {
		t.Errorf("gitdir: got %q want %q (worktree-specific)", clone.GitDir, wantGitDir)
	}
	if clone.Toplevel != linked {
		t.Errorf("toplevel: got %q want %q", clone.Toplevel, linked)
	}
	if clone.Worktree != "linked" {
		t.Errorf("worktree: got %q want %q", clone.Worktree, "linked")
	}

	// The main worktree of the same clone resolves to the same common dir
	// but has no worktree name.
	mainClone, err := gitrepo.Locate(context.Background(), main)
	if err != nil {
		t.Fatalf("locate main worktree: %v", err)
	}
	if mainClone.CommonDir != clone.CommonDir {
		t.Errorf("main and linked worktree disagree on commondir: %q vs %q",
			mainClone.CommonDir, clone.CommonDir)
	}
	if mainClone.Worktree != "" {
		t.Errorf("main worktree: got worktree %q want empty", mainClone.Worktree)
	}
	if mainClone.GitDir != mainClone.CommonDir {
		t.Errorf("main worktree: gitdir %q should equal commondir %q",
			mainClone.GitDir, mainClone.CommonDir)
	}
}

func TestLocateSubmoduleAndSuperproject(t *testing.T) {
	requireGit(t)
	base := t.TempDir()

	subSource := filepath.Join(base, "subsource")
	initRepo(t, subSource)
	commitEmpty(t, subSource)

	super := filepath.Join(base, "super")
	initRepo(t, super)
	commitEmpty(t, super)
	fixture(t, super, "-c", "protocol.file.allow=always",
		"submodule", "add", "-q", subSource, "modules/sub")
	sub := filepath.Join(super, "modules", "sub")

	clone, err := gitrepo.Locate(context.Background(), sub)
	if err != nil {
		t.Fatalf("locate submodule: %v", err)
	}
	if clone.Toplevel != sub {
		t.Errorf("submodule toplevel: got %q want %q", clone.Toplevel, sub)
	}
	// The submodule's own identity: its git dir lives under the
	// superproject's .git/modules but is its own repository.
	if clone.GitDir != clone.CommonDir {
		t.Errorf("submodule: gitdir %q should equal commondir %q (no linked worktree)",
			clone.GitDir, clone.CommonDir)
	}
	if clone.Worktree != "" {
		t.Errorf("submodule: got worktree %q want empty", clone.Worktree)
	}

	superTree, err := gitrepo.Superproject(context.Background(), sub)
	if err != nil {
		t.Fatalf("superproject: %v", err)
	}
	if superTree != super {
		t.Errorf("superproject: got %q want %q", superTree, super)
	}
}

func TestSuperprojectNone(t *testing.T) {
	requireGit(t)
	dir := filepath.Join(t.TempDir(), "repo")
	initRepo(t, dir)

	superTree, err := gitrepo.Superproject(context.Background(), dir)
	if err != nil {
		t.Fatalf("superproject: %v", err)
	}
	if superTree != "" {
		t.Errorf("superproject of ordinary repo: got %q want empty string", superTree)
	}
}

func TestRemotesNone(t *testing.T) {
	requireGit(t)
	dir := filepath.Join(t.TempDir(), "repo")
	initRepo(t, dir)

	remotes, err := gitrepo.Remotes(context.Background(), dir)
	if err != nil {
		t.Fatalf("remotes: %v", err)
	}
	if len(remotes) != 0 {
		t.Errorf("fresh repo: got remotes %v want empty map", remotes)
	}
}

func TestRemotes(t *testing.T) {
	requireGit(t)
	dir := filepath.Join(t.TempDir(), "repo")
	initRepo(t, dir)
	fixture(t, dir, "remote", "add", "origin", "https://example.com/team/repo.git")
	fixture(t, dir, "remote", "add", "mirror", "git@example.org:team/repo.git")

	remotes, err := gitrepo.Remotes(context.Background(), dir)
	if err != nil {
		t.Fatalf("remotes: %v", err)
	}
	if len(remotes) != 2 {
		t.Fatalf("got %d remotes want 2: %v", len(remotes), remotes)
	}
	if remotes["origin"] != "https://example.com/team/repo.git" {
		t.Errorf("origin: got %q", remotes["origin"])
	}
	if remotes["mirror"] != "git@example.org:team/repo.git" {
		t.Errorf("mirror: got %q", remotes["mirror"])
	}
}

func TestRemoteURLResolvedAppliesInsteadOf(t *testing.T) {
	requireGit(t)
	dir := filepath.Join(t.TempDir(), "repo")
	initRepo(t, dir)
	fixture(t, dir, "remote", "add", "origin", "gl:Team/Repo.git")
	// insteadOf written in the repository's own config so that it applies
	// in both default and hermetic mode.
	fixture(t, dir, "config", "url.https://example.com/.insteadof", "gl:")

	resolved, err := gitrepo.RemoteURL(context.Background(), dir, "origin", gitrepo.Resolved)
	if err != nil {
		t.Fatalf("resolved: %v", err)
	}
	if resolved != "https://example.com/Team/Repo.git" {
		t.Errorf("resolved: got %q want insteadOf-rewritten https://example.com/Team/Repo.git", resolved)
	}

	written, err := gitrepo.RemoteURL(context.Background(), dir, "origin", gitrepo.AsWritten)
	if err != nil {
		t.Fatalf("as-written: %v", err)
	}
	if written != "gl:Team/Repo.git" {
		t.Errorf("as-written: got %q want unrewritten gl:Team/Repo.git", written)
	}

	// Hermetic mode still applies repository-local insteadOf rules.
	hermetic, err := gitrepo.RemoteURL(context.Background(), dir, "origin", gitrepo.Resolved, gitrepo.WithHermeticEnv())
	if err != nil {
		t.Fatalf("hermetic resolved: %v", err)
	}
	if hermetic != resolved {
		t.Errorf("hermetic resolved: got %q want %q (local insteadOf still applies)", hermetic, resolved)
	}
}

func TestRemoteURLGlobalInsteadOfAndHermeticEnv(t *testing.T) {
	requireGit(t)
	base := t.TempDir()
	dir := filepath.Join(base, "repo")
	initRepo(t, dir)
	fixture(t, dir, "remote", "add", "origin", "gl:Team/Repo.git")

	// insteadOf only in the user's global configuration.
	home := filepath.Join(base, "home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	xdg := filepath.Join(base, "xdg")
	if err := os.MkdirAll(xdg, 0o755); err != nil {
		t.Fatal(err)
	}
	globalConfig := "[url \"https://example.com/\"]\n\tinsteadOf = gl:\n"
	if err := os.WriteFile(filepath.Join(home, ".gitconfig"), []byte(globalConfig), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", xdg)

	// Default mode honors the user configuration, as git run by hand
	// would: the alias resolves.
	resolved, err := gitrepo.RemoteURL(context.Background(), dir, "origin", gitrepo.Resolved)
	if err != nil {
		t.Fatalf("resolved: %v", err)
	}
	if resolved != "https://example.com/Team/Repo.git" {
		t.Errorf("resolved with global insteadOf: got %q want rewritten URL", resolved)
	}

	// Hermetic mode ignores user configuration: the written value comes
	// back unresolved.
	hermetic, err := gitrepo.RemoteURL(context.Background(), dir, "origin", gitrepo.Resolved, gitrepo.WithHermeticEnv())
	if err != nil {
		t.Fatalf("hermetic resolved: %v", err)
	}
	if hermetic != "gl:Team/Repo.git" {
		t.Errorf("hermetic resolved: got %q want unrewritten gl:Team/Repo.git", hermetic)
	}

	// AsWritten ignores insteadOf in both modes.
	written, err := gitrepo.RemoteURL(context.Background(), dir, "origin", gitrepo.AsWritten)
	if err != nil {
		t.Fatalf("as-written: %v", err)
	}
	if written != "gl:Team/Repo.git" {
		t.Errorf("as-written: got %q want gl:Team/Repo.git", written)
	}
}

func TestRemoteURLMultipleAsWrittenIsAmbiguous(t *testing.T) {
	requireGit(t)
	dir := filepath.Join(t.TempDir(), "repo")
	initRepo(t, dir)
	fixture(t, dir, "remote", "add", "origin", "https://example.com/team/one.git")
	fixture(t, dir, "config", "--add", "remote.origin.url", "https://example.com/team/two.git")

	_, err := gitrepo.RemoteURL(context.Background(), dir, "origin", gitrepo.AsWritten)
	gitErr := requireErrorKind(t, err, gitrepo.ErrorKindAmbiguous)
	if strings.Contains(gitErr.Error(), "one.git") || strings.Contains(gitErr.Error(), "two.git") {
		t.Errorf("ambiguous error must not carry URLs: %v", gitErr)
	}

	// Resolved mode has no such ambiguity: git remote get-url reports the
	// first written URL.
	resolved, err := gitrepo.RemoteURL(context.Background(), dir, "origin", gitrepo.Resolved)
	if err != nil {
		t.Fatalf("resolved: %v", err)
	}
	if resolved != "https://example.com/team/one.git" {
		t.Errorf("resolved: got %q want first written URL", resolved)
	}
}

func TestRemoteURLMissingRemote(t *testing.T) {
	requireGit(t)
	dir := filepath.Join(t.TempDir(), "repo")
	initRepo(t, dir)
	fixture(t, dir, "remote", "add", "origin", "https://example.com/team/repo.git")

	for _, mode := range []gitrepo.Mode{gitrepo.Resolved, gitrepo.AsWritten} {
		_, err := gitrepo.RemoteURL(context.Background(), dir, "upstream", mode)
		gitErr := requireErrorKind(t, err, gitrepo.ErrorKindNoRemote)
		if gitErr.Remote != "upstream" {
			t.Errorf("mode %s: error carries remote %q want upstream", mode, gitErr.Remote)
		}
	}
}

func TestRemoteURLEmptyRepo(t *testing.T) {
	requireGit(t)
	dir := filepath.Join(t.TempDir(), "repo")
	initRepo(t, dir)

	// A fresh repository with no commits and no remotes.
	_, err := gitrepo.RemoteURL(context.Background(), dir, "origin", gitrepo.Resolved)
	requireErrorKind(t, err, gitrepo.ErrorKindNoRemote)
}

func TestGitDirEnvironmentLeakIsStripped(t *testing.T) {
	requireGit(t)
	base := t.TempDir()
	repoA := filepath.Join(base, "a")
	repoB := filepath.Join(base, "b")
	initRepo(t, repoA)
	initRepo(t, repoB)

	// A leaked GIT_DIR/GIT_WORK_TREE would redirect an unsanitized git
	// invocation away from the explicit directory argument.
	t.Setenv("GIT_DIR", filepath.Join(repoA, ".git"))
	t.Setenv("GIT_WORK_TREE", repoA)

	for _, name := range []string{"default", "hermetic"} {
		var opts []gitrepo.Option
		if name == "hermetic" {
			opts = append(opts, gitrepo.WithHermeticEnv())
		}
		clone, err := gitrepo.Locate(context.Background(), repoB, opts...)
		if err != nil {
			t.Fatalf("%s mode: locate with leaked GIT_DIR: %v", name, err)
		}
		if clone.Toplevel != repoB {
			t.Errorf("%s mode: leaked GIT_DIR redirected locate: got toplevel %q want %q",
				name, clone.Toplevel, repoB)
		}
	}
}

func TestContextCancellation(t *testing.T) {
	requireGit(t)
	dir := filepath.Join(t.TempDir(), "repo")
	initRepo(t, dir)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := gitrepo.Locate(ctx, dir)
	gitErr := requireErrorKind(t, err, gitrepo.ErrorKindCanceled)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("canceled error should unwrap to context.Canceled: %v", err)
	}
	if gitErr.ExitCode != 0 {
		t.Errorf("canceled error should not carry an exit code, got %d", gitErr.ExitCode)
	}
}

func TestTimeout(t *testing.T) {
	requireGit(t)
	dir := filepath.Join(t.TempDir(), "repo")
	initRepo(t, dir)

	// A nanosecond deadline cannot survive process startup, so this is
	// deterministically a timeout rather than caller cancellation.
	_, err := gitrepo.Locate(context.Background(), dir, gitrepo.WithTimeout(time.Nanosecond))
	gitErr := requireErrorKind(t, err, gitrepo.ErrorKindTimeout)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("timeout error should unwrap to context.DeadlineExceeded: %v", err)
	}
	if gitErr.ExitCode != 0 {
		t.Errorf("timeout error should not carry an exit code, got %d", gitErr.ExitCode)
	}

	// A generous timeout does not interfere with a healthy invocation.
	if _, err := gitrepo.Locate(context.Background(), dir, gitrepo.WithTimeout(time.Minute)); err != nil {
		t.Fatalf("generous timeout: %v", err)
	}
	// A non-positive timeout disables the per-call deadline.
	if _, err := gitrepo.Locate(context.Background(), dir, gitrepo.WithTimeout(0)); err != nil {
		t.Fatalf("disabled timeout: %v", err)
	}
}

func TestUsageErrors(t *testing.T) {
	requireGit(t)
	dir := filepath.Join(t.TempDir(), "repo")
	initRepo(t, dir)

	if _, err := gitrepo.Locate(context.Background(), ""); err == nil {
		t.Error("locate with empty dir: expected error")
	} else {
		requireErrorKind(t, err, gitrepo.ErrorKindUsage)
	}
	if _, err := gitrepo.RemoteURL(context.Background(), dir, "", gitrepo.Resolved); err == nil {
		t.Error("remote-url with empty name: expected error")
	} else {
		requireErrorKind(t, err, gitrepo.ErrorKindUsage)
	}
	if _, err := gitrepo.RemoteURL(context.Background(), dir, "origin", gitrepo.Mode(0)); err == nil {
		t.Error("remote-url with invalid mode: expected error")
	} else {
		requireErrorKind(t, err, gitrepo.ErrorKindUsage)
	}
}

func TestErrorsNeverContainStderrOrURLs(t *testing.T) {
	requireGit(t)
	dir := filepath.Join(t.TempDir(), "repo")
	initRepo(t, dir)

	// Even a credential-bearing written URL must not leak into errors.
	fixture(t, dir, "remote", "add", "origin", "https://user:secret@example.com/team/one.git")
	fixture(t, dir, "config", "--add", "remote.origin.url", "https://user:secret@example.com/team/two.git")

	_, err := gitrepo.RemoteURL(context.Background(), dir, "origin", gitrepo.AsWritten)
	if err == nil {
		t.Fatal("expected ambiguous error")
	}
	if strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "example.com") {
		t.Errorf("error leaks URL material: %v", err)
	}
}

func TestURLlessRemotePushurlOnly(t *testing.T) {
	requireGit(t)
	dir := filepath.Join(t.TempDir(), "repo")
	initRepo(t, dir)
	// A remote section with only a pushurl still appears in "git remote",
	// and "git remote get-url" prints the bare remote name for it, which is
	// not a URL.
	fixture(t, dir, "config", "remote.origin.pushurl", "https://user:secret@example.com/team/push-only.git")

	for _, mode := range []gitrepo.Mode{gitrepo.Resolved, gitrepo.AsWritten} {
		url, err := gitrepo.RemoteURL(context.Background(), dir, "origin", mode)
		gitErr := requireErrorKind(t, err, gitrepo.ErrorKindNoRemote)
		if url != "" {
			t.Errorf("mode %s: got url %q with error", mode, url)
		}
		if gitErr.Remote != "origin" {
			t.Errorf("mode %s: error carries remote %q want origin", mode, gitErr.Remote)
		}
		if strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "push-only") {
			t.Errorf("mode %s: error leaks URL material: %v", mode, err)
		}
	}

	// Remotes asks for a complete name-to-URL map, so a URL-less remote is
	// a failure naming the remote rather than a silent omission.
	remotes, err := gitrepo.Remotes(context.Background(), dir)
	gitErr := requireErrorKind(t, err, gitrepo.ErrorKindNoRemote)
	if remotes != nil {
		t.Errorf("remotes: got partial map %v with error", remotes)
	}
	if gitErr.Remote != "origin" {
		t.Errorf("remotes: error carries remote %q want origin", gitErr.Remote)
	}
	if strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "push-only") {
		t.Errorf("remotes: error leaks URL material: %v", err)
	}
}

func TestURLlessRemoteDoesNotBlockHealthyRemotes(t *testing.T) {
	requireGit(t)
	dir := filepath.Join(t.TempDir(), "repo")
	initRepo(t, dir)
	// The URL-less remote fails the map even when other remotes are
	// healthy: the map would otherwise silently omit a configured remote.
	fixture(t, dir, "remote", "add", "upstream", "https://example.com/team/repo.git")
	fixture(t, dir, "config", "remote.zombie.pushurl", "https://example.com/team/push-only.git")

	_, err := gitrepo.Remotes(context.Background(), dir)
	gitErr := requireErrorKind(t, err, gitrepo.ErrorKindNoRemote)
	if gitErr.Remote != "zombie" {
		t.Errorf("error carries remote %q want zombie", gitErr.Remote)
	}

	// The healthy remote itself is unaffected in both modes.
	for _, mode := range []gitrepo.Mode{gitrepo.Resolved, gitrepo.AsWritten} {
		url, err := gitrepo.RemoteURL(context.Background(), dir, "upstream", mode)
		if err != nil {
			t.Fatalf("mode %s: %v", mode, err)
		}
		if url != "https://example.com/team/repo.git" {
			t.Errorf("mode %s: got %q", mode, url)
		}
	}
}

func TestLocateThroughSymlink(t *testing.T) {
	requireGit(t)
	base := t.TempDir()
	real := filepath.Join(base, "real")
	initRepo(t, real)
	link := filepath.Join(base, "link")
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	clone, err := gitrepo.Locate(context.Background(), link)
	if err != nil {
		t.Fatalf("locate through symlink: %v", err)
	}
	// Git resolves the discovery path with the operating system, so the
	// reported paths use the canonical target rather than the symlink
	// spelling.
	if clone.Toplevel == link {
		t.Errorf("toplevel kept symlink spelling %q; git reports the canonical target", link)
	}
	if clone.Toplevel != real {
		t.Errorf("toplevel: got %q want canonical %q", clone.Toplevel, real)
	}
}

func TestNotARepoOtherOperations(t *testing.T) {
	requireGit(t)
	dir := t.TempDir()

	if _, err := gitrepo.Remotes(context.Background(), dir); err == nil {
		t.Error("remotes: expected error")
	} else {
		requireErrorKind(t, err, gitrepo.ErrorKindNotARepo)
	}
	if _, err := gitrepo.RemoteURL(context.Background(), dir, "origin", gitrepo.Resolved); err == nil {
		t.Error("remote-url: expected error")
	} else {
		requireErrorKind(t, err, gitrepo.ErrorKindNotARepo)
	}
	if _, err := gitrepo.Superproject(context.Background(), dir); err == nil {
		t.Error("superproject: expected error")
	} else {
		requireErrorKind(t, err, gitrepo.ErrorKindNotARepo)
	}
}

func TestMissingDirBeatsCancellation(t *testing.T) {
	requireGit(t)
	// The missing-directory check is deterministic and happens before any
	// git invocation starts, so it surfaces even when the context is
	// already canceled. This pins the precedence as a documented behavior.
	dir := filepath.Join(t.TempDir(), "does-not-exist")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := gitrepo.Locate(ctx, dir)
	requireErrorKind(t, err, gitrepo.ErrorKindNotARepo)
}

func TestRemoteURLFromSubdirectory(t *testing.T) {
	requireGit(t)
	dir := filepath.Join(t.TempDir(), "repo")
	initRepo(t, dir)
	fixture(t, dir, "remote", "add", "origin", "https://example.com/team/repo.git")
	sub := filepath.Join(dir, "a", "b")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}

	for _, mode := range []gitrepo.Mode{gitrepo.Resolved, gitrepo.AsWritten} {
		url, err := gitrepo.RemoteURL(context.Background(), sub, "origin", mode)
		if err != nil {
			t.Fatalf("mode %s from subdirectory: %v", mode, err)
		}
		if url != "https://example.com/team/repo.git" {
			t.Errorf("mode %s from subdirectory: got %q", mode, url)
		}
	}
}

func TestSubmoduleReportsOwnRemote(t *testing.T) {
	requireGit(t)
	base := t.TempDir()

	subSource := filepath.Join(base, "subsource")
	initRepo(t, subSource)
	commitEmpty(t, subSource)

	super := filepath.Join(base, "super")
	initRepo(t, super)
	commitEmpty(t, super)
	fixture(t, super, "remote", "add", "origin", "https://example.com/team/super.git")
	fixture(t, super, "-c", "protocol.file.allow=always",
		"submodule", "add", "-q", subSource, "modules/sub")
	sub := filepath.Join(super, "modules", "sub")
	fixture(t, sub, "remote", "set-url", "origin", "https://example.com/team/sub.git")

	// The submodule's identity is its own remote, never the outer
	// repository's.
	url, err := gitrepo.RemoteURL(context.Background(), sub, "origin", gitrepo.Resolved)
	if err != nil {
		t.Fatalf("submodule remote-url: %v", err)
	}
	if url != "https://example.com/team/sub.git" {
		t.Errorf("submodule remote: got %q want its own https://example.com/team/sub.git", url)
	}
	written, err := gitrepo.RemoteURL(context.Background(), sub, "origin", gitrepo.AsWritten)
	if err != nil {
		t.Fatalf("submodule remote-url as-written: %v", err)
	}
	if written != url {
		t.Errorf("as-written %q differs from resolved %q (no insteadOf in play)", written, url)
	}

	remotes, err := gitrepo.Remotes(context.Background(), sub)
	if err != nil {
		t.Fatalf("submodule remotes: %v", err)
	}
	if remotes["origin"] != "https://example.com/team/sub.git" {
		t.Errorf("submodule remotes: got %v", remotes)
	}
}

func TestModeString(t *testing.T) {
	if gitrepo.Resolved.String() != "resolved" {
		t.Errorf("Resolved.String: got %q", gitrepo.Resolved.String())
	}
	if gitrepo.AsWritten.String() != "as-written" {
		t.Errorf("AsWritten.String: got %q", gitrepo.AsWritten.String())
	}
	if s := gitrepo.Mode(42).String(); !strings.Contains(s, "42") {
		t.Errorf("invalid Mode.String: got %q want the numeric value", s)
	}
}

// globalHome isolates user configuration into a temporary HOME so tests can
// control exactly what global git config contains.
func globalHome(t *testing.T, gitconfig string) {
	t.Helper()
	base := t.TempDir()
	home := filepath.Join(base, "home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	xdg := filepath.Join(base, "xdg")
	if err := os.MkdirAll(xdg, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".gitconfig"), []byte(gitconfig), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", xdg)
}

func TestRemoteURLWrittenInGlobalScope(t *testing.T) {
	requireGit(t)
	dir := filepath.Join(t.TempDir(), "repo")
	initRepo(t, dir)
	globalHome(t, "[remote \"origin\"]\n\turl = https://example.com/global/repo.git\n")
	// A local-scope key makes the remote repo-configured, so real
	// "git remote get-url" resolves the globally written URL — verified
	// against git: get-url requires some in-repo configuration but then
	// aggregates URLs across all scopes. The local pushurl also proves it
	// does not shadow the fetch URL.
	fixture(t, dir, "config", "remote.origin.pushurl", "https://example.com/local/push.git")

	// Default mode shares get-url's configuration visibility: the
	// globally written URL resolves.
	url, err := gitrepo.RemoteURL(context.Background(), dir, "origin", gitrepo.Resolved)
	if err != nil {
		t.Fatalf("resolved with global-scope url: %v", err)
	}
	if url != "https://example.com/global/repo.git" {
		t.Errorf("resolved: got %q want globally written url", url)
	}

	// Hermetic mode hides global configuration for both the probe and
	// get-url: only the local pushurl remains, which is not a written URL.
	_, err = gitrepo.RemoteURL(context.Background(), dir, "origin", gitrepo.Resolved, gitrepo.WithHermeticEnv())
	requireErrorKind(t, err, gitrepo.ErrorKindNoRemote)

	// AsWritten is local-only even in default mode: no local url is
	// written, so there is nothing to report.
	_, err = gitrepo.RemoteURL(context.Background(), dir, "origin", gitrepo.AsWritten)
	requireErrorKind(t, err, gitrepo.ErrorKindNoRemote)
}

func TestRemoteURLGlobalOnlyRemoteIsNoRemote(t *testing.T) {
	requireGit(t)
	dir := filepath.Join(t.TempDir(), "repo")
	initRepo(t, dir)
	globalHome(t, "[remote \"origin\"]\n\turl = https://example.com/global/repo.git\n")

	// The remote is listed by "git remote" and even shown by
	// "git remote -v", but real "git remote get-url" exits 2 for it:
	// get-url requires configuration in repository scope. Resolved is
	// get-url semantics, so this is ErrorKindNoRemote, never the bare
	// remote name and never an opaque command failure.
	_, err := gitrepo.RemoteURL(context.Background(), dir, "origin", gitrepo.Resolved)
	gitErr := requireErrorKind(t, err, gitrepo.ErrorKindNoRemote)
	if gitErr.Remote != "origin" {
		t.Errorf("error carries remote %q want origin", gitErr.Remote)
	}
	if strings.Contains(err.Error(), "example.com") {
		t.Errorf("error leaks URL material: %v", err)
	}
}
