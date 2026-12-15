package remotekey

import (
	"errors"
	"net/url"
	"strings"
)

const (
	// MaxPathSegments is the maximum number of repository path segments in a key.
	MaxPathSegments = 20
	// MaxKeyBytes is the maximum byte length of a complete key.
	MaxKeyBytes = 255
)

var acceptedSchemes = map[string]bool{
	"ssh":   true,
	"http":  true,
	"https": true,
	"git":   true,
}

// Validate reports whether key is a canonical remote key.
//
// A canonical key is <host>/<path>. Its host is lower-case ASCII using only
// [a-z0-9.-]. Single-label hosts are valid, except that dot-only hosts are
// refused because they collide with local path forms. IPv6 literals are not
// representable. Its path is case-sensitive, has one to MaxPathSegments
// segments, and every segment uses only [A-Za-z0-9._~-]. Empty, ".", and
// ".." segments are invalid. A canonical key has no scheme, userinfo, port,
// trailing slash, or trailing ".git", and is at most MaxKeyBytes bytes long.
func Validate(key string) error {
	return validateKey(key, "validate")
}

// Normalize converts a supported git remote reference to a canonical key.
//
// Accepted inputs are:
//
//   - scheme://[user@]host[:port]/path for ssh, http, https, and git;
//   - scp-like [user@]host:path;
//   - a key-like host/path string.
//
// Scheme, userinfo, and port are dropped. The host is lower-cased and then
// host aliases are resolved. One trailing slash and one trailing ".git" are
// removed, in that order. Path bytes are not percent-decoded: an escaped byte
// leaves '%' in the path and is refused because '%' is outside the key
// charset. Queries and fragments are outside the input grammar and are
// refused rather than silently discarded.
//
// Obvious local paths (absolute paths, dot-relative paths, tilde paths, and
// drive-letter paths) and file URL forms are refused. A slash-containing string
// with no colon or scheme is necessarily interpreted as key-like input; for
// example "group/repo" is indistinguishable from a relative filesystem path
// and is treated as a key.
//
// The scp-like syntax has no port, but scp-like text whose first path segment
// before a slash is all digits is indistinguishable from a legacy
// host:<port>/<path> stored key. Normalize rejects that ambiguous input rather
// than guessing which meaning was intended; use Rekey for stored legacy keys.
// A bare numeric path without a following slash is not the legacy shape.
func Normalize(raw string, opts ...Option) (string, error) {
	const op = "normalize"
	cfg := makeConfig(opts)
	if cfg.err != nil {
		return "", cfg.err
	}

	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", newError(op, ErrorKindEmpty, "remote input is empty")
	}
	if err := refuseQueryFragment(raw, op); err != nil {
		return "", err
	}

	if strings.Contains(raw, "://") {
		return normalizeURL(raw, cfg, op)
	}
	if isObviousLocalPath(raw) {
		return "", newError(op, ErrorKindShape, "local filesystem paths are not remote identities")
	}
	if len(raw) >= len("file:") && strings.EqualFold(raw[:len("file:")], "file:") {
		e := newError(op, ErrorKindUnsupportedScheme, "file URLs and file-path forms are not remote identities")
		e.Scheme = "file"
		return "", e
	}
	if strings.Contains(raw, ":") {
		return normalizeSCP(raw, cfg, op)
	}
	if strings.Contains(raw, "/") {
		host, path, _ := strings.Cut(raw, "/")
		return canonicalKey(host, path, cfg, op)
	}
	return "", newError(op, ErrorKindShape, "input is neither a supported URL, scp-like remote, nor key")
}

// Rekey converts a stored legacy key to the current portless key format.
// It returns the current key and whether it differs from stored.
//
// Rekey accepts both legacy port-bearing shapes:
//
//   - <scheme>:<host>:<port>/<path>, for example
//     "https:gitlab.example.com:8443/group/project";
//   - <host>:<port>/<path>, for example
//     "gitlab.example.com:2222/group/project".
//
// In both shapes the port is digits-only and is dropped; in the first shape
// scheme must be ssh, http, https, or git. A valid current key is returned
// unchanged with changed=false. Stored paths are validated rather than
// normalized again: a trailing slash or trailing ".git" is malformed data at
// rest and is rejected. Unlike Normalize, Rekey knows its input is a
// stored key, so it intentionally reads host:<digits>/ as a port.
// That reading would be wrong for scp-like remote syntax, where the digits are
// the first path segment.
//
// Migration can merge two distinct legacy keys into one current key (for
// example the same repository on ssh port 2222 and https port 443). Callers
// own the move, collision detection, and merge decision; Rekey only computes
// the replacement string.
func Rekey(stored string, opts ...Option) (current string, changed bool, err error) {
	const op = "rekey"
	cfg := makeConfig(opts)
	if cfg.err != nil {
		return "", false, cfg.err
	}

	stored = strings.TrimSpace(stored)
	if stored == "" {
		return "", false, newError(op, ErrorKindEmpty, "stored key is empty")
	}
	if err := refuseQueryFragment(stored, op); err != nil {
		return "", false, err
	}
	if strings.Contains(stored, "://") {
		return "", false, newError(op, ErrorKindShape, "Rekey accepts stored keys, not remote URLs")
	}

	if !strings.Contains(stored, ":") {
		if err := validateKey(stored, op); err != nil {
			return "", false, err
		}
		host, path, _ := strings.Cut(stored, "/")
		canonical, err := cfg.canonicalHost(host, op)
		if err != nil {
			return "", false, err
		}
		current = canonical + "/" + path
		if err := validateKey(current, op); err != nil {
			return "", false, err
		}
		return current, current != stored, nil
	}

	host, path, err := splitLegacyPortKey(stored, op)
	if err != nil {
		return "", false, err
	}
	current, err = storedCanonicalKey(host, path, cfg, op)
	if err != nil {
		return "", false, err
	}
	return current, current != stored, nil
}

func normalizeURL(raw string, cfg config, op string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		detail := "URL parse failure"
		var urlErr *url.Error
		if errors.As(err, &urlErr) && urlErr.Err != nil && !urlHasUserinfoHint(raw) {
			// url.Error.Error includes the complete input URL, including any
			// userinfo. Its underlying reason is usually safe punctuation detail,
			// but even that can quote a malformed userinfo escape, so use it only
			// when the authority does not appear to carry userinfo.
			detail += ": " + urlErr.Err.Error()
		}
		e := newError(op, ErrorKindShape, detail)
		return "", e
	}
	if !acceptedSchemes[u.Scheme] {
		e := newError(op, ErrorKindUnsupportedScheme, "scheme must be ssh, http, https, or git")
		e.Scheme = u.Scheme
		return "", e
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return "", newError(op, ErrorKindQueryFragment, "queries and fragments are not part of a remote key")
	}
	if u.User != nil && u.User.Username() == "" {
		return "", newError(op, ErrorKindShape, "remote URL has an empty userinfo")
	}
	if u.Host == "" {
		return "", newError(op, ErrorKindHost, "remote URL carries no host")
	}
	host := u.Hostname()
	if strings.Contains(host, ":") {
		e := newError(op, ErrorKindIPv6, "IPv6 literal hosts are refused")
		e.Host = host
		return "", e
	}
	if strings.HasSuffix(u.Host, ":") {
		return "", newError(op, ErrorKindHost, "remote URL has an empty port")
	}
	if host == "" {
		return "", newError(op, ErrorKindHost, "remote URL carries no host")
	}
	// u.Port() is validated by net/url and deliberately ignored. Dropping the
	// port is the key format's identity rule, regardless of whether it was the
	// scheme's default port.
	_ = u.Port()

	return canonicalKey(host, u.EscapedPath(), cfg, op)
}

func normalizeSCP(raw string, cfg config, op string) (string, error) {
	rest := raw
	if at := strings.LastIndex(rest, "@"); at >= 0 {
		if at == 0 {
			return "", newError(op, ErrorKindShape, "scp-like remote has an empty userinfo")
		}
		rest = rest[at+1:]
	}
	if strings.HasPrefix(rest, "[") {
		host := strings.TrimPrefix(rest, "[")
		if end := strings.Index(host, "]"); end >= 0 {
			host = host[:end]
		}
		e := newError(op, ErrorKindIPv6, "IPv6 literal hosts are refused")
		e.Host = host
		return "", e
	}
	host, path, ok := strings.Cut(rest, ":")
	if !ok {
		return "", newError(op, ErrorKindShape, "scp-like remote needs host:path")
	}
	if host == "" {
		return "", newError(op, ErrorKindHost, "scp-like remote carries no host")
	}
	if slash := strings.IndexByte(path, '/'); slash > 0 && allDigits(path[:slash]) {
		err := newError(op, ErrorKindShape, "scp-like input is indistinguishable from a legacy host:port key; use Rekey for stored keys")
		err.Segment = path[:slash]
		return "", err
	}
	return canonicalKey(host, path, cfg, op)
}

func canonicalKey(host, path string, cfg config, op string) (string, error) {
	host = strings.ToLower(host)
	if err := validateHost(host, op); err != nil {
		return "", err
	}
	canonical, err := cfg.canonicalHost(host, op)
	if err != nil {
		return "", err
	}

	path = strings.TrimPrefix(path, "/")
	path = strings.TrimSuffix(path, "/")
	if strings.HasSuffix(path, ".git") {
		path = strings.TrimSuffix(path, ".git")
		if path == "" || strings.HasSuffix(path, "/") {
			return "", newError(op, ErrorKindPath, "a path ending in the bare segment .git cannot be represented as a key")
		}
	}
	if path == "" {
		return "", newError(op, ErrorKindPath, "remote carries no repository path")
	}

	key := canonical + "/" + path
	if err := validateKey(key, op); err != nil {
		return "", err
	}
	return key, nil
}

// storedCanonicalKey validates and rehosts an already normalized stored path.
// Unlike canonicalKey, it does not trim slashes or a .git suffix: stored keys
// are data at rest, not fresh remote syntax, so malformed stored data must be
// reported rather than silently rewritten.
func storedCanonicalKey(host, path string, cfg config, op string) (string, error) {
	if err := validateHost(host, op); err != nil {
		return "", err
	}
	canonical, err := cfg.canonicalHost(host, op)
	if err != nil {
		return "", err
	}
	key := canonical + "/" + path
	if err := validateKey(key, op); err != nil {
		return "", err
	}
	return key, nil
}

func validateKey(key, op string) error {
	if key == "" {
		return newError(op, ErrorKindEmpty, "key is empty")
	}
	if len(key) > MaxKeyBytes {
		return &Error{Operation: op, Kind: ErrorKindBound, Detail: "key is too long", Limit: MaxKeyBytes, Actual: len(key), Offset: -1}
	}
	host, path, ok := strings.Cut(key, "/")
	if !ok {
		return newError(op, ErrorKindShape, "key must have the form host/path")
	}
	if err := validateHost(host, op); err != nil {
		return err
	}
	if strings.HasSuffix(path, ".git") {
		e := newError(op, ErrorKindPath, "canonical keys do not end in .git")
		e.Segment = lastSegment(path)
		return e
	}
	return validatePath(path, op)
}

func validateHost(host, op string) error {
	if host == "" {
		return newError(op, ErrorKindHost, "host is empty")
	}
	if host == "." || host == ".." {
		err := newError(op, ErrorKindHost, "dot-only host names are refused because they collide with local path forms")
		err.Host = host
		return err
	}
	for offset, r := range host {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '.' || r == '-' {
			continue
		}
		err := charError(op, ErrorKindCharacter, r, offset, "host characters must be lower-case ASCII letters, digits, dot, or hyphen")
		err.Host = host
		return err
	}
	return nil
}

func validatePath(path, op string) error {
	if path == "" {
		return newError(op, ErrorKindPath, "repository path is empty")
	}
	segments := strings.Split(path, "/")
	if len(segments) > MaxPathSegments {
		return &Error{Operation: op, Kind: ErrorKindBound, Detail: "too many path segments", Limit: MaxPathSegments, Actual: len(segments), Offset: -1}
	}
	for _, segment := range segments {
		if segment == "" {
			return newError(op, ErrorKindPath, "repository path contains an empty segment")
		}
		if segment == "." || segment == ".." {
			err := newError(op, ErrorKindPath, "dot and dot-dot path segments are refused")
			err.Segment = segment
			return err
		}
		for offset, r := range segment {
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '~' || r == '-' {
				continue
			}
			err := charError(op, ErrorKindCharacter, r, offset, "path segment characters must be ASCII letters, digits, dot, underscore, tilde, or hyphen")
			err.Segment = segment
			return err
		}
	}
	return nil
}

func splitLegacyPortKey(stored, op string) (host, path string, err error) {
	rest := stored
	if scheme, after, ok := strings.Cut(stored, ":"); ok && acceptedSchemes[scheme] && strings.Contains(beforeSlash(after), ":") {
		rest = after
	}

	slash := strings.Index(rest, "/")
	if slash < 0 {
		return "", "", newError(op, ErrorKindShape, "legacy key must have the form host:port/path or scheme:host:port/path")
	}
	authority := rest[:slash]
	path = rest[slash+1:]
	hostpart, port, ok := strings.Cut(authority, ":")
	if !ok || hostpart == "" {
		return "", "", newError(op, ErrorKindShape, "legacy key must carry host:port before the path")
	}
	if port == "" {
		return "", "", newError(op, ErrorKindShape, "legacy key port is empty")
	}
	for offset, r := range port {
		if r < '0' || r > '9' {
			return "", "", charError(op, ErrorKindCharacter, r, offset, "legacy key port must contain digits only")
		}
	}
	return hostpart, path, nil
}

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func urlHasUserinfoHint(raw string) bool {
	rest := raw
	if i := strings.Index(rest, "://"); i >= 0 {
		rest = rest[i+3:]
	}
	return strings.Contains(beforeSlash(rest), "@")
}

func beforeSlash(s string) string {
	if i := strings.Index(s, "/"); i >= 0 {
		return s[:i]
	}
	return s
}

func refuseQueryFragment(raw, op string) error {
	if i := strings.IndexAny(raw, "?#"); i >= 0 {
		err := charError(op, ErrorKindQueryFragment, rune(raw[i]), i, "queries and fragments are refused rather than silently discarded")
		return err
	}
	return nil
}

func isObviousLocalPath(raw string) bool {
	if strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "./") || strings.HasPrefix(raw, "../") || raw == "." || raw == ".." || strings.HasPrefix(raw, "~/") {
		return true
	}
	if len(raw) >= 2 && ((raw[0] >= 'a' && raw[0] <= 'z') || (raw[0] >= 'A' && raw[0] <= 'Z')) && raw[1] == ':' {
		// This also refuses drive-relative Windows paths such as C:repo. A
		// single-letter host can still be written as ssh://c/path or c/path.
		return true
	}
	return false
}

func lastSegment(path string) string {
	return path[strings.LastIndex(path, "/")+1:]
}
