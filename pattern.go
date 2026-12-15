package remotekey

import (
	"errors"
	"strings"
)

// ValidatePattern reports whether pattern is valid in the remotekey pattern
// language. The language has exactly three forms:
//
//   - **, matching every non-empty key;
//   - <prefix>/**, matching keys strictly below prefix;
//   - an exact canonical key.
//
// Exact keys and prefix bases must already be canonical: they are accepted
// only when they round-trip through Normalize unchanged. A host-only prefix
// such as "example.com/**" is validated with a synthetic path segment because
// a key itself always requires a path. Matching is case-sensitive.
func ValidatePattern(pattern string, opts ...Option) error {
	const op = "validate pattern"
	if cfg := makeConfig(opts); cfg.err != nil {
		return cfg.err
	}
	if pattern == "" {
		return newError(op, ErrorKindPattern, "pattern is empty")
	}
	if pattern == "**" {
		return nil
	}

	prefix := strings.HasSuffix(pattern, "/**")
	base := strings.TrimSuffix(pattern, "/**")
	if prefix && base == "" {
		return newError(op, ErrorKindPattern, "prefix pattern has an empty base")
	}
	if !prefix && !strings.Contains(base, "/") {
		return newError(op, ErrorKindPattern, "exact pattern must be a full host/path key")
	}

	probe := base
	if prefix && !strings.Contains(base, "/") {
		probe = base + "/pattern-probe"
	}
	normalized, err := Normalize(probe, opts...)
	if err != nil {
		patternErr := newError(op, ErrorKindPattern, "pattern base is not a canonical key or key prefix")
		var structured *Error
		if errors.As(err, &structured) {
			patternErr.Scheme = structured.Scheme
			patternErr.Host = structured.Host
			patternErr.Segment = structured.Segment
			patternErr.Char = structured.Char
			patternErr.Offset = structured.Offset
			patternErr.Limit = structured.Limit
			patternErr.Actual = structured.Actual
			if structured.Detail != "" {
				patternErr.Detail += ": " + structured.Detail
			}
		}
		return patternErr
	}
	if normalized != probe {
		return newError(op, ErrorKindPattern, "pattern base must already be a normalized key or key prefix")
	}
	return nil
}

// Rank returns pattern's specificity for key.
//
// The result is -1 for no match, 0 for **, len(base)+1 for a matching
// <prefix>/** pattern, and len(key)+2 for an exact match. An empty key matches
// nothing, not even **. A prefix pattern matches only strict descendants of
// its base, not the base itself.
//
// Rank assumes pattern has already passed ValidatePattern and key is a
// canonical key produced by Normalize. Invalid patterns simply tend not to
// match; use ValidatePattern or Select when validation errors matter.
func Rank(pattern, key string) int {
	if key == "" {
		return -1
	}
	if pattern == "**" {
		return 0
	}
	if strings.HasSuffix(pattern, "/**") {
		base := strings.TrimSuffix(pattern, "/**")
		if base != "" && strings.HasPrefix(key, base+"/") {
			return len(base) + 1
		}
		return -1
	}
	if pattern == key {
		return len(key) + 2
	}
	return -1
}
