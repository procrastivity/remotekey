// Package weburl derives remote keys from forge repository web URLs.
//
// The root remotekey package is forge-neutral. This package contains the
// forge-specific path rules needed when the input is a browser URL rather
// than a git remote URL. It remains pure string processing.
//
// GitLab repository subpages cut the repository path at the first "/-/".
// GitHub repository pages use the fixed owner/repository shape, with a small
// vocabulary of known repository sections after those two segments. Neither
// function probes a host or proves that a repository exists; the caller chooses
// the function matching the forge it is parsing. The shape rules prevent page
// suffixes such as merge/pull request paths from becoming part of the key.
package weburl
