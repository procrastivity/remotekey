package remotekey_test

import (
	"testing"

	"github.com/procrastivity/remotekey"
)

// FuzzNormalize is seeded from the normalization and rejection tables. Plain
// `go test` runs the seeds only; use `go test -fuzz=FuzzNormalize` for a real
// fuzzing session.
func FuzzNormalize(f *testing.F) {
	seeds := []string{
		"",
		"   ",
		"git@example.com:Group/Repo.git",
		"example.com:Group/Repo.git",
		"example.com:2222/team/repo",
		"example.com:2222",
		"example.com:/2222/team/repo",
		"https:example.com:8443/group/repo",
		"ssh:example.com:2222/group/repo",
		"example.com/Group/Repo",
		"example/group/repo",
		"https://example.com/Group/Repo.git",
		"http://example.com/group/repo",
		"ssh://git@example.com:22/team/repo/",
		"ssh://git@example.com:2222/team/repo",
		"git://example.com:9418/team/repo",
		"https://alice:secret@example.com/acme/widget.git",
		"git@example.com:~user/re_po-x.y.git",
		"https://example.com/group/../repo",
		"https://example.com/group//repo",
		"https://example.com/group/repo?x=1",
		"https://example.com/group/repo#fragment",
		"https://[2001:db8::1]/group/repo",
		"file:///tmp/repo",
		"/tmp/repo",
		"./repo",
		"../repo",
		"~/repo",
		"C:/repo",
		"not-a-remote-at-all",
		"https://example.com/group/re%20po",
		"https://example.com/group/repo.git.git",
	}
	for _, seed := range seeds {
		f.Add(seed)
	}

	f.Fuzz(func(t *testing.T, input string) {
		key, err := remotekey.Normalize(input)
		if err != nil {
			return
		}
		if err := remotekey.Validate(key); err != nil {
			t.Fatalf("Normalize(%q) = %q, but Validate rejects it: %v", input, key, err)
		}
		again, err := remotekey.Normalize(key)
		if err != nil {
			t.Fatalf("Normalize(%q) = %q, but Normalize rejects that output: %v", input, key, err)
		}
		if again != key {
			t.Fatalf("Normalize is not idempotent: Normalize(%q) = %q, Normalize(%q) = %q", input, key, key, again)
		}
		current, changed, err := remotekey.Rekey(key)
		if err != nil {
			t.Fatalf("Normalize(%q) = %q, but Rekey rejects that current key: %v", input, key, err)
		}
		if changed || current != key {
			t.Fatalf("Rekey changed current key %q to %q", key, current)
		}
	})
}
