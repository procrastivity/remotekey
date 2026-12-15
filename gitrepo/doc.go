// Package gitrepo discovers clone-local facts about local git repositories by
// invoking the git binary.
//
// The consumers of this module distinguish three identity layers:
//
//   - Workspace: a directory, identified by its clean absolute path. It may
//     not be a git repository at all. Workspace identity is
//     application-specific and lives outside this module.
//   - Clone: a local git repository, identified by clone-local facts such as
//     its common git directory. A clone exists immediately after "git init"
//     and need not have any commits or remotes.
//   - Repo: the project identified by a remote key, which may appear later,
//     may be absent for a local-only clone, and may conflict with a
//     previously stored identity.
//
// This package covers the clone layer. It deliberately does not normalize or
// validate remote URLs: callers compose it with the root remotekey package,
// for example by feeding the result of RemoteURL into remotekey.Normalize.
//
// # Submodules
//
// A submodule is a clone of its own. Locate, Remotes, and RemoteURL report
// the submodule's own facts, and a submodule's remote identity is its own
// remote, never the outer repository's. Superproject is the explicit escape
// hatch for callers that need the outer repository's working tree.
//
// # Subprocess behavior
//
// Every operation invokes git as a subprocess with the given directory as its
// working directory and reports what git reports. Operations never write to
// the repository. Because all operations are local queries, they neither use
// the network nor prompt for credentials. The rev-parse --path-format option
// requires git 2.31 or newer; older installations fail with ErrorKindCommand.
//
// The inherited environment is partially sanitized even in the default mode:
// all GIT_* variables are stripped, because process-wide overrides such as
// GIT_DIR or GIT_WORK_TREE are incompatible with an API that takes an
// explicit directory argument, and GIT_TERMINAL_PROMPT is set to 0 so a git
// invocation can never block on a terminal prompt. User and system git
// configuration files are still honored, so Resolved remote URLs apply the
// caller's insteadOf rules exactly like git run by hand in a shell. The
// WithHermeticEnv option additionally isolates the invocation from user and
// system configuration for daemons that must agree on results regardless of
// HOME.
//
// # Errors
//
// Failures return *Error with an operation, a kind, and structured details.
// Git standard error is never copied into errors: remote URLs can carry
// credentials in userinfo, and stderr lines frequently echo them. Error
// classification uses exit statuses, command vocabulary, and a narrow stderr
// probe for the "not a git repository" condition instead.
package gitrepo
