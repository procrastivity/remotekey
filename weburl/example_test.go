package weburl_test

import (
	"fmt"

	"github.com/procrastivity/remotekey/weburl"
)

func ExampleGitLab() {
	key, err := weburl.GitLab("https://example.com/Group/Project/-/merge_requests/7")
	fmt.Println(key, err)
	// Output: example.com/Group/Project <nil>
}

func ExampleGitHub() {
	key, err := weburl.GitHub("https://example.com/Owner/Repo/pull/7")
	fmt.Println(key, err)
	// Output: example.com/Owner/Repo <nil>
}
