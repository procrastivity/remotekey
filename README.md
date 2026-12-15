# remotekey

`remotekey` is a small pure-string Go module for **git remote identity, host
included, path case kept**. It turns supported git remote references into a
stable `<host>/<path>` key, validates and migrates stored keys, matches keys
against a deliberately small pattern language, and provides a shared
none/adopt/mismatch vocabulary for first adoption of an observed identity.

The module is `github.com/procrastivity/remotekey`.

```sh
go get github.com/procrastivity/remotekey
```

The root package and `remotekey/weburl` use only the Go standard library. They
never run `git`, inspect the filesystem, or use the network.

## Identity layers

The consumers of this module distinguish three identity layers:

- **Workspace**: a directory, identified by its clean absolute path. It may not
  be a git repository at all. Workspace identity is application-specific and is
  not part of this module.
- **Clone**: a local git repository, identified by clone-local facts such as
  its common git directory. A clone exists immediately after `git init` and
  need not have any remote. Discovering those facts requires subprocess git
  helpers.
- **Repo**: the project identified by a remote key. That identity can appear
  later, can be absent for a local-only clone, and can conflict with a previously
  stored identity. This module covers only the repo layer.

Subprocess git helpers (`remotekey/gitrepo`) are explicitly future work and are
not in this release. In particular, this release does not locate clones, read
`git config`, resolve `insteadOf`, or inspect submodules. When a submodule is
observed, its identity is the submodule's own remote; a future gitrepo helper
may expose the superproject for callers that need it. A filesystem-safe
`Key.PathForm` representation is also deliberately out of scope for v0.

## Keys

A canonical key has the form `<host>/<path>`:

- no scheme, userinfo, port, trailing slash, or trailing `.git`;
- host lower-cased and restricted to `[a-z0-9.-]`;
- single-label hosts allowed;
- IPv6 literal hosts refused;
- path case preserved;
- path segments restricted to `[A-Za-z0-9._~-]`;
- no empty, `.`, or `..` path segments;
- at most 20 path segments and 255 bytes for the complete key.

Dot-only hosts (`.` and `..`) are also refused. They fit the letter of the
host charset but collide with local path spellings and cannot round-trip
through `Normalize`.

Suffix removal is deliberately narrow: one trailing slash is removed before one
trailing `.git`. Inputs that still end in `.git`, end in a bare `.git` path
segment, or contain another empty segment are refused rather than collapsed
into a potentially wrong identity.

```go
key, err := remotekey.Normalize("ssh://git@example.com:2222/Team/Repo.git")
// key == "example.com/Team/Repo"
```

`Normalize` accepts:

- `scheme://[user@]host[:port]/path` for `ssh`, `http`, `https`, and `git`;
- scp-like `[user@]host:path`;
- a key-like `host/path` string.

Ports are always dropped. This intentionally makes ssh on a non-standard port
and https on the same host share one repository identity; the accepted cost is
that unrelated servers distinguished only by port collide.

Obvious local paths and `file` URL forms are refused. A string such as
`group/repo` is ambiguous with a relative filesystem path, but it is also
exactly the accepted key shape, so the narrow input grammar treats it as a
key. Apart from drive-letter local-path forms and `file:` inputs, any
colon-bearing string without `://` is likewise treated as scp-like, even if
its host happens to be named `https` or `git`; a URL must use the explicit
`scheme://` spelling. The drive-letter refusal means scp-like `c:path` is not
available for a host literally named `c`; write `ssh://c/path` or canonical
`c/path` instead. The same URL or key-like spelling is available for a host
literally named `file`.

Queries and fragments are outside the grammar and are refused rather than
silently discarded. Percent-encoded path bytes are not decoded; because `%` is
not in the key charset, such inputs are refused.

### Scp-like syntax versus legacy stored keys

Git's scp-like syntax has no port, but scp-like text whose first path segment
before a slash is all digits is byte-for-byte indistinguishable from a legacy
`<host>:<port>/<path>` stored key. `Normalize` rejects that ambiguous input
rather than guessing which meaning was intended:

```go
_, err := remotekey.Normalize("example.com:2222/team/repo")
// err != nil
```

A bare numeric path without a following slash is not the legacy shape and may
be valid. Only `Rekey`, whose input is explicitly a stored key, may make the
legacy-port interpretation:

```go
current, changed, err := remotekey.Rekey("example.com:2222/team/repo")
// current == "example.com/team/repo", changed == true
```

`Rekey` accepts both legacy port-bearing forms:

- `<scheme>:<host>:<port>/<path>`, where scheme is one of `ssh`, `http`,
  `https`, or `git`
- `<host>:<port>/<path>`

Current keys are returned unchanged with `changed == false`. `Rekey` validates
stored paths rather than applying remote-input cleanup again, so a trailing
slash or trailing `.git` is malformed data at rest and is rejected. Migration
can merge multiple old keys into one current key. Callers own the move,
collision detection, and merge decision; `Rekey` only computes the replacement
string.

## Host aliases

`WithHostAliases` maps alternate host names to one canonical host. This is
useful when a host is reachable by both a single-label local name and a fully
qualified name. The documentation-reserved single-label name `example` stands
in for such a local alias here:

```go
aliases := remotekey.WithHostAliases(map[string]string{
    "example": "git.example.com",
})
key, err := remotekey.Normalize("git@example:Team/Repo.git", aliases)
// key == "git.example.com/Team/Repo"
```

Alias chains are resolved and cycles are errors. `Validate` intentionally has
no alias option: it validates canonical key syntax only.

## Patterns and selection

The pattern language has exactly three forms:

- `**` matches every non-empty key;
- `<prefix>/**` matches strict descendants of `<prefix>`;
- an exact canonical key matches only itself.

Ranking is deterministic: no match is `-1`, `**` is `0`, a prefix match is
`len(base)+1`, and an exact match is `len(key)+2`. Empty keys match nothing,
not even `**`. Matching is case-sensitive.

`Select[T]` selects among generic candidates carrying patterns and returns a
typed `OutcomeNone`, `OutcomeMatch`, or `OutcomeAmbiguous` result. It validates
canonical patterns but deliberately does not take `Normalize` host-alias
options: callers should store patterns in the canonical host form produced by
whatever alias policy they use. Equal-specificity ties are ambiguous unless the
caller supplies a tie rank. This is the extension point for policy such as
"user configuration beats shipped configuration"; the module itself does not
decide what no match means, how routes are stored, or whether a route grants
trust.

## Adoption vocabulary

`CompareAdoption(stored, observed)` implements the common comparison
vocabulary:

- `none`: nothing to adopt, either because both keys agree or there is no
  observed key;
- `adopt`: no stored key and an observed key is present;
- `mismatch`: both are present and differ.

The caller decides how to act. In particular, a keyed clone is never silently
rebound by this module.

## Web URLs

Do not pass browser URLs to `Normalize`: a URL such as
`https://example.com/owner/repo/pull/7` is syntactically a valid path, so plain
normalization would incorrectly include page components in the repository key.
Use `remotekey/weburl` when the input is known to be a forge web URL.

- `weburl.GitLab` cuts GitLab repository subpages at the first `/-/` segment.
- `weburl.GitHub` uses the fixed owner/repository shape and recognizes common
  repository sections such as `pull`, `issues`, `blob`, and `tree`.

These parsers are syntactic. They prevent page suffixes from becoming part of a
key, but they cannot prove that a host runs a particular forge or that a
namespace/project path exists. Legacy GitLab page paths without `/-/` are
refused rather than guessed as nested groups.

## Errors

Failures return `*remotekey.Error` with an operation, kind, and structured
details such as the offending character, segment, host, or bound. The complete
input is deliberately not stored in the error because remote URLs can contain
credentials in userinfo.

## Development

`nix develop` enters a shell with Go plus the hygiene tools used below
(`shellcheck`, `pre-commit`, and `git-cliff`). The Makefile pins and runs
`gorelease` with `go run` when API checking is possible. Useful targets:

```sh
make fmt        # format Go files
make test       # run unit tests and fuzz seeds
make test-go123 # run tests with the pinned Go 1.23 toolchain
make lint       # go vet and shellcheck for contrib scripts
make check      # formatting check, vet, tests, and gorelease API validation
make hooks      # install pre-commit and commit-msg hooks
```

`make test-go123` uses Go's toolchain switching with a pinned `go1.23.12`
toolchain and may download that toolchain on first use. It is deliberately
separate from the offline-friendly `make check`; CI runs both.

`FuzzNormalize` is seeded with the specification tables, so normal `go test`
runs those seeds. Run an actual fuzzing session by hand or on a schedule:

```sh
go test -run '^$' -fuzz=FuzzNormalize -fuzztime=1m .
```

The `api` target uses `gorelease`. Before the first semver tag it runs with
`-base=none`; after tags exist it compares against the newest local `v*` tag.
`gorelease` requires a clean git worktree, so the target explains and skips
when run in a dirty development checkout. CI runs it on clean checkouts.

### Release tagging

Do not tag from a feature branch or a dirty worktree. The guarded target is:

```sh
make tag TAG=v0.0.0
```

It requires a clean worktree, requires the release branch (`main` by default),
checks that the tag does not already exist, runs `make check`, asks `gorelease`
to validate the proposed version, and creates an annotated tag. It does not
push. Review the tag and push it explicitly:

```sh
git push origin v0.0.0
```

A Go library is published as source through its semver tag and the Go module
proxy. There are no goreleaser binaries or Nix `buildGoModule` package outputs.
`git-cliff` can generate release notes with `make release-notes TAG=v0.0.0`.
If a bad tag is ever published, do not rewrite it: add a `retract` directive
in a subsequent `go.mod` release and publish a corrected tag.
