package gitrepo

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// DefaultTimeout is the per-call timeout applied when no WithTimeout option
// is given. All operations are local git queries, so a few seconds is far
// beyond the healthy case while still bounding a stuck process.
const DefaultTimeout = 5 * time.Second

type config struct {
	timeout  time.Duration
	hermetic bool
}

// Option configures gitrepo operations.
type Option func(*config)

// WithTimeout sets the per-call timeout for a single git invocation. The
// caller's context is always respected; the timeout only adds an earlier
// deadline. A non-positive duration disables the per-call timeout, in which
// case cancellation is entirely the caller's responsibility. Without the
// option, DefaultTimeout applies.
//
// Each git invocation gets its own timeout, so an operation that needs more
// than one invocation (such as Remotes with several remotes) can take
// correspondingly longer in the worst case.
func WithTimeout(d time.Duration) Option {
	return func(c *config) {
		c.timeout = d
	}
}

// WithHermeticEnv isolates git invocations from user and system
// configuration. In addition to the GIT_* stripping that always applies, it
// sets:
//
//	GIT_CONFIG_NOSYSTEM=1
//	GIT_CONFIG_GLOBAL=/dev/null
//	GIT_OPTIONAL_LOCKS=0
//
// Repository-local configuration (.git/config) is still read. The important
// consequence is that Resolved remote URLs no longer apply insteadOf rules
// from the user's global configuration; only rules written in the repository
// itself apply. Daemons that must produce the same answer regardless of HOME
// should use this option. Interactive CLI tools that should behave like git
// run by hand in the user's shell should not. GIT_OPTIONAL_LOCKS is included
// for parity with existing daemon integrations; all gitrepo operations are
// read-only, so it is a precaution rather than a requirement.
func WithHermeticEnv() Option {
	return func(c *config) {
		c.hermetic = true
	}
}

func makeConfig(opts []Option) config {
	c := config{timeout: DefaultTimeout}
	for _, opt := range opts {
		if opt != nil {
			opt(&c)
		}
	}
	return c
}

// ErrorKind classifies a gitrepo Error.
type ErrorKind string

const (
	// ErrorKindUsage reports a programming error at the call site, such as an
	// empty directory, an empty remote name, or an invalid Mode.
	ErrorKindUsage ErrorKind = "usage"
	// ErrorKindNotARepo reports a directory that does not exist or is not
	// inside a git repository.
	ErrorKindNotARepo ErrorKind = "not-a-repo"
	// ErrorKindCommand reports a git invocation that failed to start or
	// exited nonzero for a reason other than the missing-repository
	// condition.
	ErrorKindCommand ErrorKind = "command"
	// ErrorKindTimeout reports a git invocation cut off by the per-call
	// timeout. It unwraps to context.DeadlineExceeded.
	ErrorKindTimeout ErrorKind = "timeout"
	// ErrorKindCanceled reports a git invocation ended because the caller's
	// context was canceled or reached its own deadline. It unwraps to the
	// context's error, so errors.Is(err, context.Canceled) works.
	ErrorKindCanceled ErrorKind = "canceled"
	// ErrorKindNoRemote reports a remote name with no configured presence,
	// or a remote that exists without any written URL.
	ErrorKindNoRemote ErrorKind = "no-remote"
	// ErrorKindAmbiguous reports output that cannot be interpreted as one
	// answer, such as more than one as-written URL for a remote.
	ErrorKindAmbiguous ErrorKind = "ambiguous"
)

// Error is the structured error returned by this package.
//
// Op is the public operation that failed ("locate", "superproject",
// "remotes", or "remote-url"). Kind classifies the failure. Dir is the
// directory the operation ran in. Command is the git subcommand vocabulary
// such as "git rev-parse"; it never includes arguments that can carry URLs.
// ExitCode is the git exit status when the process exited nonzero, and zero
// otherwise. Remote is the remote name for remote-url and remotes failures.
// Git stderr is deliberately never stored: it can echo credential-bearing
// remote URLs.
type Error struct {
	Op       string
	Kind     ErrorKind
	Dir      string
	Command  string
	ExitCode int
	Remote   string
	Detail   string
	Err      error
}

// Error returns a concise human-readable description.
func (e *Error) Error() string {
	var b strings.Builder
	b.WriteString("gitrepo")
	if e.Op != "" {
		b.WriteString(": ")
		b.WriteString(e.Op)
	}
	if e.Kind != "" {
		b.WriteString(": ")
		b.WriteString(string(e.Kind))
	}
	if e.Dir != "" {
		fmt.Fprintf(&b, ": dir %q", e.Dir)
	}
	if e.Command != "" {
		fmt.Fprintf(&b, ": %s", e.Command)
	}
	if e.ExitCode != 0 {
		fmt.Fprintf(&b, ": exit %d", e.ExitCode)
	}
	if e.Remote != "" {
		fmt.Fprintf(&b, ": remote %q", e.Remote)
	}
	if e.Detail != "" {
		b.WriteString(": ")
		b.WriteString(e.Detail)
	}
	if e.Err != nil {
		b.WriteString(": ")
		b.WriteString(e.Err.Error())
	}
	return b.String()
}

// Unwrap returns the underlying cause, if any. For ErrorKindCanceled and
// ErrorKindTimeout it is the context error, so errors.Is and errors.As
// recognize context.Canceled and context.DeadlineExceeded.
func (e *Error) Unwrap() error {
	return e.Err
}

func newError(op string, kind ErrorKind, dir, command, detail string) *Error {
	return &Error{Op: op, Kind: kind, Dir: dir, Command: command, Detail: detail}
}

// gitEnv builds the child environment. Every GIT_* variable inherited from
// the process environment is stripped: those variables are process-wide
// overrides (GIT_DIR, GIT_WORK_TREE, GIT_CONFIG_COUNT and friends) that would
// silently redirect or reconfigure an invocation the caller scoped to an
// explicit directory. GIT_TERMINAL_PROMPT=0 makes a hypothetical credential
// prompt fail fast instead of blocking, and LC_ALL=C keeps git's stderr
// vocabulary stable enough for the not-a-repository probe. Neither stderr nor
// these variables appear in returned values, so the forced locale is not
// user-visible. Hermetic mode additionally drops system and user
// configuration files.
func gitEnv(hermetic bool) []string {
	inherited := os.Environ()
	env := make([]string, 0, len(inherited)+6)
	for _, kv := range inherited {
		if i := strings.IndexByte(kv, '='); i > 0 {
			name := kv[:i]
			if strings.HasPrefix(name, "GIT_") || name == "LC_ALL" {
				continue
			}
		}
		env = append(env, kv)
	}
	env = append(env, "LC_ALL=C", "GIT_TERMINAL_PROMPT=0")
	if hermetic {
		env = append(env,
			"GIT_CONFIG_NOSYSTEM=1",
			"GIT_CONFIG_GLOBAL="+os.DevNull,
			"GIT_OPTIONAL_LOCKS=0",
		)
	}
	return env
}

// runGit executes git with the given arguments in dir and returns stdout with
// trailing newlines trimmed. The vocab argument is the stable subcommand
// vocabulary stored in errors, for example "git rev-parse"; it must never be
// built from arguments that can contain URLs.
func runGit(ctx context.Context, cfg config, dir, op, vocab string, args ...string) (string, error) {
	parent := ctx
	if cfg.timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(parent, cfg.timeout)
		defer cancel()
	}

	if _, err := os.Stat(dir); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", newError(op, ErrorKindNotARepo, dir, vocab, "directory does not exist")
		}
	}

	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	cmd.Env = gitEnv(cfg.hermetic)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	if err == nil {
		return strings.TrimRight(stdout.String(), "\n"), nil
	}

	// Caller cancellation wins over the per-call timeout: if the parent
	// context is done, the timeout is not the reason the call ended even if
	// both fired concurrently.
	if parent.Err() != nil {
		e := newError(op, ErrorKindCanceled, dir, vocab, "context ended the git invocation")
		e.Err = parent.Err()
		return "", e
	}
	if cfg.timeout > 0 && ctx.Err() == context.DeadlineExceeded {
		e := newError(op, ErrorKindTimeout, dir, vocab, fmt.Sprintf("git invocation exceeded %s", cfg.timeout))
		e.Err = context.DeadlineExceeded
		return "", e
	}

	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		// stderr is inspected, never copied: it can echo credential-bearing
		// remote URLs. With LC_ALL=C this wording is stable across versions
		// and machines.
		if strings.Contains(stderr.String(), "not a git repository") {
			return "", newError(op, ErrorKindNotARepo, dir, vocab, "not inside a git repository")
		}
		e := newError(op, ErrorKindCommand, dir, vocab, "git exited nonzero")
		e.ExitCode = exitErr.ExitCode()
		return "", e
	}

	e := newError(op, ErrorKindCommand, dir, vocab, "git invocation failed")
	e.Err = err
	return "", e
}
