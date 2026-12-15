package gitrepo_test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/procrastivity/remotekey"
	"github.com/procrastivity/remotekey/gitrepo"
)

// Example composes the clone layer with the repo key layer: gitrepo
// discovers the remote URL of a local clone, and the root remotekey package
// normalizes it into a stable repository key.
func Example() {
	dir, err := exampleRepo()
	if err != nil {
		fmt.Println("setup:", err)
		return
	}

	clone, err := gitrepo.Locate(context.Background(), dir)
	if err != nil {
		fmt.Println("locate:", err)
		return
	}
	fmt.Println("clone common dir is absolute:", filepath.IsAbs(clone.CommonDir))

	url, err := gitrepo.RemoteURL(context.Background(), dir, "origin", gitrepo.Resolved)
	if err != nil {
		fmt.Println("remote url:", err)
		return
	}
	key, err := remotekey.Normalize(url)
	if err != nil {
		fmt.Println("normalize:", err)
		return
	}
	fmt.Println("key:", key)

	// Output:
	// clone common dir is absolute: true
	// key: example.com/Team/Repo
}

func exampleRepo() (string, error) {
	if _, err := exec.LookPath("git"); err != nil {
		return "", fmt.Errorf("git binary not available")
	}
	dir, err := os.MkdirTemp("", "gitrepo-example")
	if err != nil {
		return "", err
	}
	for _, args := range [][]string{
		{"init", "-q"},
		{"remote", "add", "origin", "git@example.com:Team/Repo.git"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			return "", fmt.Errorf("git %v: %w: %s", args, err, out)
		}
	}
	return dir, nil
}
