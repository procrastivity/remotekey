package gitrepo

import (
	"context"
	"fmt"
	"strings"
)

// Mode selects how RemoteURL reads a remote's URL.
type Mode int

const (
	// Resolved reads the URL with "git remote get-url". It applies
	// url.<base>.insteadOf rewriting from every configuration file git
	// reads, so shorthand aliases such as "gl:group/proj" resolve to their
	// full URL. This is the mode CLI tools running in the user's shell
	// should use, because it matches what the user sees. With
	// WithHermeticEnv, only insteadOf rules written in the repository's own
	// configuration apply.
	//
	// A remote with several written URLs resolves to the first one, which
	// is the fetch URL "git remote -v" prints first; the additional lines
	// of "git remote -v" output are not reproduced. Use AsWritten when the
	// multiplicity itself matters.
	//
	// Written URLs are visible in every configuration scope git reads,
	// matching get-url: a URL written in the user's global configuration
	// resolves in default mode and is hidden by WithHermeticEnv, exactly
	// like insteadOf rules. Note that get-url itself requires the remote
	// to carry some configuration in repository scope; a remote existing
	// only in global or system configuration is an ErrorKindNoRemote
	// failure even when its URL is written there, because that is what
	// "git remote get-url" reports.
	Resolved Mode = iota + 1
	// AsWritten reads the URL with "git config --local --get-all
	// remote.<name>.url". It ignores insteadOf entirely and reads only
	// repository-local configuration, so every process agrees on the
	// answer regardless of HOME or user configuration. This is the mode
	// daemons should use. A remote with more than one written URL is an
	// ErrorKindAmbiguous failure rather than a silent pick.
	AsWritten
)

// String returns the mode's name for messages.
func (m Mode) String() string {
	switch m {
	case Resolved:
		return "resolved"
	case AsWritten:
		return "as-written"
	default:
		return fmt.Sprintf("Mode(%d)", int(m))
	}
}

// Remotes returns the clone's configured remotes as a name-to-URL map. The
// URLs use Resolved semantics, so each value is the first written URL with
// insteadOf rewriting applied. A clone with no remotes returns an empty map
// and a nil error; a fresh "git init" repository is not a failure.
//
// A remote that exists without any written URL — for example one that only
// carries a pushurl or survives as a config remnant — has no URL to put in
// the map. Because the caller asked for a complete name-to-URL map, that is
// an ErrorKindNoRemote failure naming the remote rather than a silent
// omission.
func Remotes(ctx context.Context, dir string, opts ...Option) (map[string]string, error) {
	cfg := makeConfig(opts)
	if dir == "" {
		return nil, newError("remotes", ErrorKindUsage, dir, "git remote", "dir is empty")
	}
	names, err := remoteNames(ctx, cfg, dir, "remotes")
	if err != nil {
		return nil, err
	}
	remotes := make(map[string]string, len(names))
	for _, name := range names {
		url, err := remoteURLResolved(ctx, cfg, dir, "remotes", name)
		if err != nil {
			return nil, err
		}
		remotes[name] = url
	}
	return remotes, nil
}

// RemoteURL returns the URL of the named remote in the given mode; see the
// Resolved and AsWritten documentation for the distinction. A missing remote
// fails with ErrorKindNoRemote in both modes, detected through the remote
// list rather than stderr text. A remote that exists but has no written URL
// — for example one that only carries a pushurl — also fails with
// ErrorKindNoRemote in both modes, because there is no URL to report. That
// case matters for Resolved in particular: "git remote get-url" prints the
// remote name itself when no URL is configured, which is not a URL.
func RemoteURL(ctx context.Context, dir, name string, mode Mode, opts ...Option) (string, error) {
	cfg := makeConfig(opts)
	if dir == "" {
		return "", newError("remote-url", ErrorKindUsage, dir, "", "dir is empty")
	}
	if name == "" {
		return "", newError("remote-url", ErrorKindUsage, dir, "", "remote name is empty")
	}
	if mode != Resolved && mode != AsWritten {
		return "", newError("remote-url", ErrorKindUsage, dir, "",
			fmt.Sprintf("invalid mode %s", mode))
	}

	names, err := remoteNames(ctx, cfg, dir, "remote-url")
	if err != nil {
		return "", err
	}
	found := false
	for _, n := range names {
		if n == name {
			found = true
			break
		}
	}
	if !found {
		e := newError("remote-url", ErrorKindNoRemote, dir, "git remote", "no such remote")
		e.Remote = name
		return "", e
	}

	if mode == Resolved {
		return remoteURLResolved(ctx, cfg, dir, "remote-url", name)
	}

	urls, err := writtenURLs(ctx, cfg, dir, "remote-url", name, true)
	if err != nil {
		return "", err
	}
	if len(urls) == 0 {
		return "", noWrittenURL("remote-url", dir, name)
	}
	if len(urls) != 1 {
		e := newError("remote-url", ErrorKindAmbiguous, dir, "git config",
			fmt.Sprintf("remote has %d written urls", len(urls)))
		e.Remote = name
		return "", e
	}
	return urls[0], nil
}

// remoteURLResolved implements Resolved semantics shared by RemoteURL and
// Remotes. The written-URL probe runs first because "git remote get-url"
// prints the bare remote name when no URL is configured; only a written
// remote.<name>.url key proves there is a URL to resolve. The probe reads
// the same configuration visibility as get-url in the current environment —
// every scope, not just local — so a URL written in global configuration
// counts exactly when get-url can see it. WithHermeticEnv narrows both the
// probe and get-url identically through GIT_CONFIG_*.
func remoteURLResolved(ctx context.Context, cfg config, dir, op, name string) (string, error) {
	urls, err := writtenURLs(ctx, cfg, dir, op, name, false)
	if err != nil {
		return "", err
	}
	if len(urls) == 0 {
		return "", noWrittenURL(op, dir, name)
	}
	url, err := runGit(ctx, cfg, dir, op, "git remote get-url", "remote", "get-url", name)
	if err != nil {
		// get-url exits 2 for exactly one condition: the remote carries
		// no configuration in repository scope. That is git's own "no
		// such remote" verdict — visible in the remote listing and even
		// resolvable through "git remote -v", but refused by get-url. It
		// can only be reached here when the URL is written exclusively
		// outside repository scope.
		if gitErr, ok := err.(*Error); ok && gitErr.Kind == ErrorKindCommand && gitErr.ExitCode == 2 {
			e := newError(op, ErrorKindNoRemote, dir, "git remote get-url",
				"remote is not configured in repository scope")
			e.Remote = name
			return "", e
		}
		return "", withRemote(err, name)
	}
	return url, nil
}

// writtenURLs returns the remote's raw written URLs, or an empty slice when
// no remote.<name>.url key exists. With localOnly it reads repository-local
// configuration only (AsWritten semantics); otherwise it uses the
// environment's full configuration visibility, matching what
// "git remote get-url" resolves. git config exits 1 for an absent key;
// other failures are real errors.
func writtenURLs(ctx context.Context, cfg config, dir, op, name string, localOnly bool) ([]string, error) {
	args := []string{"config"}
	if localOnly {
		args = append(args, "--local")
	}
	args = append(args, "--get-all", "remote."+name+".url")
	out, err := runGit(ctx, cfg, dir, op, "git config", args...)
	if err != nil {
		if gitErr, ok := err.(*Error); ok && gitErr.Kind == ErrorKindCommand && gitErr.ExitCode == 1 {
			return nil, nil
		}
		return nil, withRemote(err, name)
	}
	if out == "" {
		return nil, nil
	}
	return strings.Split(out, "\n"), nil
}

func noWrittenURL(op, dir, name string) *Error {
	e := newError(op, ErrorKindNoRemote, dir, "git config", "remote exists but has no written url")
	e.Remote = name
	return e
}

// withRemote tags an error with the remote it concerns when the error does
// not already carry one, so failures inside multi-remote operations like
// Remotes identify their remote.
func withRemote(err error, name string) error {
	if gitErr, ok := err.(*Error); ok && gitErr.Remote == "" {
		gitErr.Remote = name
	}
	return err
}

// remoteNames lists the configured remote names through "git remote". The
// listing is also the missing-remote probe for RemoteURL: it uses command
// vocabulary instead of parsing localized or credential-adjacent stderr.
// Note the listing includes remotes that exist only through a pushurl or a
// config remnant; it proves presence, not the existence of a URL.
func remoteNames(ctx context.Context, cfg config, dir, op string) ([]string, error) {
	out, err := runGit(ctx, cfg, dir, op, "git remote", "remote")
	if err != nil {
		return nil, err
	}
	var names []string
	for _, line := range strings.Split(out, "\n") {
		if line != "" {
			names = append(names, line)
		}
	}
	return names, nil
}
