package remotekey

import (
	"sort"
	"strings"
)

// Option configures normalization and migration operations.
type Option func(*config)

type config struct {
	aliases map[string]string
	err     error
}

// WithHostAliases maps alternate host names to their canonical host name.
// Both keys and values are ASCII host names without a port, userinfo, or
// path. They are matched case-insensitively and stored in lower case, but
// surrounding whitespace is not trimmed. Two alias keys that fold to the same
// lower-case host are a configuration error.
//
// Aliases are useful when a host is reachable both by a single-label local
// name and by its fully qualified name:
//
//	remotekey.WithHostAliases(map[string]string{
//	    "example": "git.example.com",
//	})
//
// Alias chains are resolved. A cycle makes every operation that uses the
// option fail with ErrorKindAlias. Validate intentionally takes no options: it
// validates the canonical key syntax only.
func WithHostAliases(aliases map[string]string) Option {
	normalized := make(map[string]string, len(aliases))
	keys := make([]string, 0, len(aliases))
	for alias := range aliases {
		keys = append(keys, alias)
	}
	sort.Strings(keys)

	var firstErr error
	for _, alias := range keys {
		canonical := aliases[alias]
		a := strings.ToLower(alias)
		c := strings.ToLower(canonical)
		if err := validateHost(a, "host aliases"); err != nil {
			firstErr = aliasError("host aliases", "invalid alias host", err)
			break
		}
		if err := validateHost(c, "host aliases"); err != nil {
			firstErr = aliasError("host aliases", "invalid canonical host", err)
			break
		}
		if _, exists := normalized[a]; exists {
			err := newError("host aliases", ErrorKindAlias, "duplicate host alias after case folding")
			err.Host = a
			firstErr = err
			break
		}
		normalized[a] = c
	}
	if firstErr == nil {
		for _, start := range keys {
			host := strings.ToLower(start)
			seen := map[string]bool{}
			for {
				next, ok := normalized[host]
				if !ok {
					break
				}
				if seen[host] {
					err := newError("host aliases", ErrorKindAlias, "host alias cycle")
					err.Host = host
					firstErr = err
					break
				}
				seen[host] = true
				host = next
			}
			if firstErr != nil {
				break
			}
		}
	}

	return func(c *config) {
		if firstErr != nil {
			c.err = firstErr
			return
		}
		if c.aliases == nil {
			c.aliases = make(map[string]string, len(normalized))
		}
		for alias, canonical := range normalized {
			c.aliases[alias] = canonical
		}
	}
}

func aliasError(op, detail string, cause error) error {
	err := newError(op, ErrorKindAlias, detail)
	if cause == nil {
		return err
	}
	if structured, ok := cause.(*Error); ok {
		err.Host = structured.Host
		err.Segment = structured.Segment
		err.Char = structured.Char
		err.Offset = structured.Offset
		err.Limit = structured.Limit
		err.Actual = structured.Actual
		if structured.Detail != "" {
			err.Detail += ": " + structured.Detail
		}
		return err
	}
	err.Detail += ": " + cause.Error()
	return err
}

func makeConfig(opts []Option) config {
	c := config{}
	for _, opt := range opts {
		if opt != nil {
			opt(&c)
		}
	}
	return c
}

func (c config) canonicalHost(host, op string) (string, error) {
	if len(c.aliases) == 0 {
		return host, nil
	}
	seen := make(map[string]bool, len(c.aliases))
	for {
		next, ok := c.aliases[host]
		if !ok {
			return host, nil
		}
		if seen[host] {
			err := newError(op, ErrorKindAlias, "host alias cycle")
			err.Host = host
			return "", err
		}
		seen[host] = true
		host = next
	}
}
