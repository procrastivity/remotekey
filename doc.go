// Package remotekey provides git remote identity, host included, path case kept.
//
// A remote key is a stable, readable identity for a repository remote in the
// form <host>/<path>. The package is pure string processing: it does not run
// git, inspect the filesystem, or use network access.
//
// Normalize accepts the remote syntaxes commonly written in git
// configuration: ssh, http, https, and git URLs; scp-like [user@]host:path;
// and an already canonical key. The canonical key drops the URL scheme,
// userinfo, and port, then removes one trailing slash before one trailing
// ".git" suffix. Hosts are lower-case ASCII names. Path case is significant
// and preserved.
//
// Validate checks whether a string is already a canonical key. Rekey migrates
// legacy stored keys that still carry a port. ValidatePattern and Rank implement
// the exact, <prefix>/**, and ** pattern language, and Select chooses among
// generic candidates carrying those patterns. CompareAdoption gives callers a
// common none/adopt/mismatch vocabulary for first observation and rebind
// protection. Forge-specific browser URL parsing lives in remotekey/weburl.
//
// The submodule remote is the identity of the submodule itself; no parent
// repository is implied. Helpers that invoke git to locate clones or read
// remotes live in the separate remotekey/gitrepo package; this package
// remains pure string processing and never shells out.
package remotekey
