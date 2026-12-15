package weburl

import (
	"errors"
	"net/url"
	"strings"

	"github.com/procrastivity/remotekey"
)

var gitHubRepoSections = map[string]bool{
	"actions": true, "activity": true, "archive": true, "blob": true,
	"branches": true, "commit": true, "commits": true, "compare": true,
	"contributors": true, "deployments": true, "discussions": true,
	"environments": true, "forks": true, "graphs": true, "insights": true,
	"issues": true, "network": true, "packages": true, "projects": true,
	"pull": true, "pulls": true, "pulse": true, "releases": true,
	"security": true, "settings": true, "stargazers": true, "tags": true,
	"tree": true, "watchers": true, "wiki": true,
}

// These are well-known global GitLab/GitHub namespaces. The list is not a
// forge API and cannot prove that a two-segment path is not a repository;
// it exists to avoid the most misleading syntactic collisions.
var globalNamespaces = map[string]bool{
	"about": true, "activity": true, "admin": true, "api": true,
	"apps": true, "blog": true, "collections": true, "contact": true,
	"dashboard": true, "explore": true, "features": true, "groups": true,
	"help": true, "login": true, "marketplace": true, "new": true,
	"notifications": true, "oauth": true, "organizations": true, "orgs": true,
	"pricing": true, "profile": true, "projects": true, "search": true,
	"settings": true, "signup": true, "topics": true, "user": true,
	"users": true,
}

// Legacy GitLab repository pages predating the /-/ separator cannot be told
// apart from nested group names with certainty. They are refused rather than
// folded into a possibly wrong repository path.
var gitLabLegacySections = map[string]bool{
	"activity": true, "blob": true, "branches": true, "builds": true,
	"commit": true, "commits": true, "environments": true, "graphs": true,
	"issues": true, "jobs": true, "merge_requests": true, "pipelines": true,
	"releases": true, "settings": true, "tags": true, "tree": true,
	"wikis": true,
}

// GitHub derives a remote key from a GitHub-shaped repository web URL.
//
// The first two path segments are owner and repository. A longer path is
// accepted only when its third segment is a known repository section, so pull
// pages such as /owner/repo/pull/7 identify owner/repo while unrelated or
// unknown web pages are refused. The host is not restricted to github.com so
// GitHub Enterprise hosts can use the same shape; calling this function is the
// caller's assertion that the host is GitHub-shaped.
//
// Queries and fragments are outside the accepted grammar and are refused.
// Percent escapes are not decoded.
func GitHub(raw string, opts ...remotekey.Option) (string, error) {
	host, segments, err := parse(raw, "weburl github")
	if err != nil {
		return "", err
	}
	if len(segments) < 2 {
		return "", remotekeyError("weburl github", "GitHub repository URLs need owner/repository path segments")
	}
	if globalNamespaces[strings.ToLower(segments[0])] {
		return "", remotekeyError("weburl github", "path is a known non-repository GitHub namespace")
	}
	if len(segments) > 2 && !gitHubRepoSections[strings.ToLower(segments[2])] {
		return "", remotekeyError("weburl github", "path is not a recognized GitHub repository page")
	}
	return remotekey.Normalize(host+"/"+segments[0]+"/"+segments[1], opts...)
}

// GitLab derives a remote key from a GitLab-shaped repository web URL.
//
// The repository path is the full path before the first segment named "-".
// Without such a segment the whole path is treated as a repository root
// candidate, because GitLab supports nested groups. Known legacy page names
// after the first two segments are refused rather than mistaken for nested
// groups; modern GitLab pages use /-/ and are supported. At least a namespace
// and project segment are required.
//
// The host is deliberately not restricted: most GitLab instances are
// self-hosted. Calling this function is the caller's assertion that the host
// is GitLab-shaped. The parser is syntactic and cannot distinguish every
// global two-segment page from a real namespace/project path.
//
// Queries and fragments are outside the accepted grammar and are refused.
// Percent escapes are not decoded.
func GitLab(raw string, opts ...remotekey.Option) (string, error) {
	host, segments, err := parse(raw, "weburl gitlab")
	if err != nil {
		return "", err
	}
	if len(segments) < 2 {
		return "", remotekeyError("weburl gitlab", "GitLab repository URLs need namespace/project path segments")
	}
	if globalNamespaces[strings.ToLower(segments[0])] {
		return "", remotekeyError("weburl gitlab", "path is a known non-repository GitLab namespace")
	}

	end := len(segments)
	cut := false
	for i, segment := range segments {
		if segment == "-" {
			end = i
			cut = true
			break
		}
	}
	if cut {
		if end < 2 {
			return "", remotekeyError("weburl gitlab", "path before /-/ does not contain namespace/project")
		}
		segments = segments[:end]
	} else {
		for i := 2; i < len(segments); i++ {
			if gitLabLegacySections[strings.ToLower(segments[i])] {
				return "", remotekeyError("weburl gitlab", "legacy repository page paths without /-/ are refused")
			}
		}
	}
	return remotekey.Normalize(host+"/"+strings.Join(segments, "/"), opts...)
}

func parse(raw, op string) (host string, segments []string, err error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil, remotekeyErrorKind(op, remotekey.ErrorKindEmpty, "web URL is empty")
	}
	if i := strings.IndexAny(raw, "?#"); i >= 0 {
		return "", nil, remotekeyErrorKind(op, remotekey.ErrorKindQueryFragment, "queries and fragments are refused rather than silently discarded")
	}
	u, err := url.Parse(raw)
	if err != nil {
		detail := "URL parse failure"
		var urlErr *url.Error
		if errors.As(err, &urlErr) && urlErr.Err != nil && !hasUserinfoHint(raw) {
			// Do not copy url.Error.Error: it includes the complete input,
			// including any userinfo. Even the underlying reason can quote a
			// malformed userinfo escape, so omit it when userinfo is present.
			detail += ": " + urlErr.Err.Error()
		}
		return "", nil, remotekeyError(op, detail)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		err := remotekeyErrorKind(op, remotekey.ErrorKindUnsupportedScheme, "web URL scheme must be http or https")
		err.Scheme = u.Scheme
		return "", nil, err
	}
	if u.User != nil && u.User.Username() == "" {
		return "", nil, remotekeyError(op, "web URL has an empty userinfo")
	}
	if u.Host == "" {
		return "", nil, remotekeyErrorKind(op, remotekey.ErrorKindHost, "web URL carries no host")
	}
	host = u.Hostname()
	if strings.Contains(host, ":") {
		return "", nil, remotekeyErrorKind(op, remotekey.ErrorKindIPv6, "IPv6 literal hosts are refused")
	}
	if strings.HasSuffix(u.Host, ":") {
		return "", nil, remotekeyErrorKind(op, remotekey.ErrorKindHost, "web URL has an empty port")
	}
	if host == "" {
		return "", nil, remotekeyErrorKind(op, remotekey.ErrorKindHost, "web URL carries no host")
	}
	path := u.EscapedPath()
	path = strings.TrimPrefix(path, "/")
	path = strings.TrimSuffix(path, "/")
	if path == "" {
		return "", nil, remotekeyErrorKind(op, remotekey.ErrorKindPath, "web URL carries no repository path")
	}
	segments = strings.Split(path, "/")
	for _, segment := range segments {
		if segment == "" {
			return "", nil, remotekeyErrorKind(op, remotekey.ErrorKindPath, "web URL path contains an empty segment")
		}
	}
	return host, segments, nil
}

func hasUserinfoHint(raw string) bool {
	rest := raw
	if i := strings.Index(rest, "://"); i >= 0 {
		rest = rest[i+3:]
	}
	if i := strings.Index(rest, "/"); i >= 0 {
		rest = rest[:i]
	}
	return strings.Contains(rest, "@")
}

func remotekeyError(op, detail string) *remotekey.Error {
	return remotekeyErrorKind(op, remotekey.ErrorKindShape, detail)
}

func remotekeyErrorKind(op string, kind remotekey.ErrorKind, detail string) *remotekey.Error {
	return &remotekey.Error{Operation: op, Kind: kind, Detail: detail, Offset: -1}
}
