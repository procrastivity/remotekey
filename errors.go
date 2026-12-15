package remotekey

import (
	"fmt"
	"strings"
)

// ErrorKind classifies a remotekey Error.
type ErrorKind string

const (
	// ErrorKindEmpty reports an empty input.
	ErrorKindEmpty ErrorKind = "empty"
	// ErrorKindShape reports input that does not have an accepted shape.
	ErrorKindShape ErrorKind = "shape"
	// ErrorKindUnsupportedScheme reports a URL scheme outside ssh, http, https, and git.
	ErrorKindUnsupportedScheme ErrorKind = "unsupported-scheme"
	// ErrorKindHost reports an invalid host.
	ErrorKindHost ErrorKind = "host"
	// ErrorKindIPv6 reports an IPv6 literal host, which keys do not represent.
	ErrorKindIPv6 ErrorKind = "ipv6"
	// ErrorKindPath reports an invalid repository path or path segment.
	ErrorKindPath ErrorKind = "path"
	// ErrorKindCharacter reports a character outside the host or path charset.
	ErrorKindCharacter ErrorKind = "character"
	// ErrorKindBound reports a segment-count or byte-length bound violation.
	ErrorKindBound ErrorKind = "bound"
	// ErrorKindQueryFragment reports a query string or fragment. Neither is part of
	// the narrow input grammar, so they are refused rather than discarded.
	ErrorKindQueryFragment ErrorKind = "query-fragment"
	// ErrorKindPattern reports an invalid match pattern.
	ErrorKindPattern ErrorKind = "pattern"
	// ErrorKindAlias reports an invalid host-alias configuration or alias cycle.
	ErrorKindAlias ErrorKind = "alias"
)

// Error is the structured error returned by this package.
//
// Operation is the operation that failed (for example "normalize" or
// "rekey"). Kind classifies the failure. Depending on Kind, Scheme, Host,
// Segment, Char, Offset, Limit, and Actual identify the offending part. Detail is a
// human-readable reason. The complete input string is deliberately not stored:
// remote URLs can contain credentials in userinfo.
type Error struct {
	Operation string
	Kind      ErrorKind
	Detail    string
	Scheme    string
	Host      string
	Segment   string
	Char      rune
	Offset    int
	Limit     int
	Actual    int
}

// Error returns a concise human-readable description.
func (e *Error) Error() string {
	var b strings.Builder
	b.WriteString("remotekey")
	if e.Operation != "" {
		b.WriteString(": ")
		b.WriteString(e.Operation)
	}
	if e.Kind != "" {
		b.WriteString(": ")
		b.WriteString(string(e.Kind))
	}
	if e.Scheme != "" {
		fmt.Fprintf(&b, ": scheme %q", e.Scheme)
	}
	if e.Host != "" {
		fmt.Fprintf(&b, ": host %q", e.Host)
	}
	if e.Segment != "" {
		fmt.Fprintf(&b, ": segment %q", e.Segment)
	}
	if e.Offset >= 0 {
		fmt.Fprintf(&b, ": character %q at byte %d", e.Char, e.Offset)
	}
	if e.Limit != 0 || e.Actual != 0 {
		fmt.Fprintf(&b, ": %d exceeds limit %d", e.Actual, e.Limit)
	}
	if e.Detail != "" {
		b.WriteString(": ")
		b.WriteString(e.Detail)
	}
	return b.String()
}

func newError(op string, kind ErrorKind, detail string) *Error {
	return &Error{Operation: op, Kind: kind, Detail: detail, Offset: -1}
}

func charError(op string, kind ErrorKind, char rune, offset int, detail string) *Error {
	return &Error{Operation: op, Kind: kind, Char: char, Offset: offset, Detail: detail}
}
