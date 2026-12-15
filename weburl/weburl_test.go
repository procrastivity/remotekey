package weburl_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/procrastivity/remotekey"
	"github.com/procrastivity/remotekey/weburl"
)

func TestGitLab(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"repository root", "https://example.com/group/project", "example.com/group/project"},
		{"nested groups", "https://example.com/group/subgroup/project", "example.com/group/subgroup/project"},
		{"repository root trailing slash", "https://example.com/group/project/", "example.com/group/project"},
		{"merge request page", "https://example.com/group/project/-/merge_requests/7", "example.com/group/project"},
		{"nested merge request page", "https://example.com/group/subgroup/project/-/merge_requests/7", "example.com/group/subgroup/project"},
		{"pipeline page", "https://example.com/group/project/-/pipelines/42", "example.com/group/project"},
		{"file page", "https://example.com/group/project/-/blob/main/dir/file.go", "example.com/group/project"},
		{"case preserved", "https://example.com/Group/Project/-/merge_requests/7", "example.com/Group/Project"},
		{"port dropped", "https://example.com:8443/group/project/-/tree/main", "example.com/group/project"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := weburl.GitLab(tc.input)
			if err != nil {
				t.Fatalf("GitLab(%q): %v", tc.input, err)
			}
			if got != tc.want {
				t.Fatalf("GitLab(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

func TestGitLabRejectsNonRepositoryPaths(t *testing.T) {
	for _, input := range []string{
		"",
		"https://example.com",
		"https://example.com/group",
		"https://example.com/explore/projects",
		"https://example.com/settings/profile",
		"https://example.com/group/project/merge_requests/7",
		"https://example.com/group/project/issues/7",
		"https://example.com/-/explore",
		"https://example.com/group//project",
		"https://example.com/group/pro%6ject",
		"https://example.com/group/project?x=1",
		"https://example.com/group/project#notes",
		"https://@example.com/group/project",
		"ssh://example.com/group/project",
		"file:///example.com/group/project",
		"https://[2001:db8::1]/group/project",
	} {
		if got, err := weburl.GitLab(input); err == nil {
			t.Errorf("GitLab(%q) = %q, want error", input, got)
		}
	}
}

func TestWebURLAuthorityErrorKinds(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  remotekey.ErrorKind
	}{
		{"port-only authority", "https://:8080/group/project", remotekey.ErrorKindHost},
		{"IPv6 with empty port", "https://[2001:db8::1]:/group/project", remotekey.ErrorKindIPv6},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := weburl.GitLab(tc.input)
			if err == nil {
				t.Fatal("invalid authority accepted")
			}
			var rkErr *remotekey.Error
			if !errors.As(err, &rkErr) || rkErr.Kind != tc.want {
				t.Fatalf("authority error = %#v, want %v", err, tc.want)
			}
		})
	}
}

func TestGitHub(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"repository root", "https://example.com/Owner/Repo", "example.com/Owner/Repo"},
		{"repository root trailing slash", "https://example.com/Owner/Repo/", "example.com/Owner/Repo"},
		{"pull page", "https://example.com/Owner/Repo/pull/7", "example.com/Owner/Repo"},
		{"pulls index", "https://example.com/Owner/Repo/pulls", "example.com/Owner/Repo"},
		{"issue page", "https://example.com/Owner/Repo/issues/7", "example.com/Owner/Repo"},
		{"file page", "https://example.com/Owner/Repo/blob/main/dir/file.go", "example.com/Owner/Repo"},
		{"tree page", "https://example.com/Owner/Repo/tree/main/dir", "example.com/Owner/Repo"},
		{"actions page", "https://example.com/Owner/Repo/actions/runs/1", "example.com/Owner/Repo"},
		{"port dropped", "https://example.com:8443/Owner/Repo/pull/7", "example.com/Owner/Repo"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := weburl.GitHub(tc.input)
			if err != nil {
				t.Fatalf("GitHub(%q): %v", tc.input, err)
			}
			if got != tc.want {
				t.Fatalf("GitHub(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

func TestGitHubRejectsNonRepositoryPaths(t *testing.T) {
	for _, input := range []string{
		"",
		"https://example.com",
		"https://example.com/Owner",
		"https://example.com/settings/profile",
		"https://example.com/features/actions",
		"https://example.com/Owner/Repo/not-a-repo-page/more",
		"https://example.com/Owner//Repo/pull/7",
		"https://example.com/Owner/Repo/pull/7?x=1",
		"https://example.com/Owner/Repo/pull/7#diff",
		"ssh://example.com/Owner/Repo",
		"file:///example.com/Owner/Repo",
		"https://[2001:db8::1]/Owner/Repo",
	} {
		if got, err := weburl.GitHub(input); err == nil {
			t.Errorf("GitHub(%q) = %q, want error", input, got)
		}
	}
}

func TestWebURLErrorsDoNotCarryCredentials(t *testing.T) {
	_, err := weburl.GitLab("https://alice:sec%zzret@example.com/group/project")
	if err == nil {
		t.Fatal("malformed userinfo escape accepted")
	}
	if strings.Contains(err.Error(), "alice") || strings.Contains(err.Error(), "%zz") {
		t.Fatalf("error leaks userinfo: %q", err)
	}
}

func TestWebURLUsesHostAliases(t *testing.T) {
	// Host aliases are passed through to remotekey.Normalize for self-hosted
	// forges whose short and fully-qualified names must share one key.
	aliases := map[string]string{"forge.example.com": "example.org"}
	got, err := weburl.GitLab("https://forge.example.com/group/project/-/merge_requests/7", remotekey.WithHostAliases(aliases))
	if err != nil {
		t.Fatal(err)
	}
	if want := "example.org/group/project"; got != want {
		t.Fatalf("GitLab with alias = %q, want %q", got, want)
	}
}
