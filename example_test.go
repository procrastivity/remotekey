package remotekey_test

import (
	"fmt"

	"github.com/procrastivity/remotekey"
)

func ExampleNormalize() {
	key, err := remotekey.Normalize("ssh://git@example.com:2222/Team/Repo.git")
	fmt.Println(key, err)
	// Output: example.com/Team/Repo <nil>
}

func ExampleNormalize_scpLike() {
	key, err := remotekey.Normalize("git@example.com:Team/Repo.git")
	fmt.Println(key, err)
	// Output: example.com/Team/Repo <nil>
}

func ExampleNormalize_legacyAmbiguity() {
	_, err := remotekey.Normalize("example.com:2222/Team/Repo")
	fmt.Println(err != nil)
	// Output: true
}

func ExampleWithHostAliases() {
	aliases := remotekey.WithHostAliases(map[string]string{
		"example": "git.example.com",
	})
	key, err := remotekey.Normalize("git@example:Team/Repo.git", aliases)
	fmt.Println(key, err)
	// Output: git.example.com/Team/Repo <nil>
}

func ExampleRekey() {
	current, changed, err := remotekey.Rekey("https:example.com:8443/Team/Repo")
	fmt.Println(current, changed, err)
	// Output: example.com/Team/Repo true <nil>
}

func ExampleValidatePattern() {
	for _, pattern := range []string{"example.com/**", "example.com/Team/Repo", "**"} {
		fmt.Println(pattern, remotekey.ValidatePattern(pattern) == nil)
	}
	// Output:
	// example.com/** true
	// example.com/Team/Repo true
	// ** true
}

func ExampleSelect() {
	candidates := []remotekey.Candidate[string]{
		{Value: "personal", Patterns: []string{"example.com/**"}},
		{Value: "work", Patterns: []string{"example.com/Employer/**"}},
	}
	selection, err := remotekey.Select("example.com/Employer/Repo", candidates)
	fmt.Println(selection.Outcome, selection.Hit.Value, err)
	// Output: match work <nil>
}

func ExampleCompareAdoption() {
	fmt.Println(remotekey.CompareAdoption("", "example.com/Team/Repo"))
	fmt.Println(remotekey.CompareAdoption("example.com/Team/Repo", "example.com/Team/Other"))
	// Output:
	// adopt
	// mismatch
}
