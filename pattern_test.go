package remotekey_test

import (
	"errors"
	"testing"

	"github.com/procrastivity/remotekey"
)

func TestValidatePattern(t *testing.T) {
	valid := []string{
		"**",
		"example.com/**",
		"example.com/group/**",
		"example.com/group/repo",
		"example.com/Group/Repo",
		"example/group/repo",
		"example.com/~user/repo",
	}
	for _, pattern := range valid {
		if err := remotekey.ValidatePattern(pattern); err != nil {
			t.Errorf("ValidatePattern(%q): %v", pattern, err)
		}
	}

	invalid := []string{
		"",
		"example.com",
		"*/**",
		"example.com/*/**",
		"example.com/*/repo",
		"example.com/**/repo",
		"example.com/repo**",
		"example.com/group//**",
		"example.com/group/repo/",
		"example.com/group/repo.git",
		"EXAMPLE.COM/group/repo",
		"example.com/group/../repo",
		"example.com/group/re po",
		"/**",
	}
	for _, pattern := range invalid {
		err := remotekey.ValidatePattern(pattern)
		if err == nil {
			t.Errorf("ValidatePattern(%q) succeeded, want error", pattern)
			continue
		}
		var rkErr *remotekey.Error
		if !errors.As(err, &rkErr) || rkErr.Kind != remotekey.ErrorKindPattern {
			t.Errorf("ValidatePattern(%q) error = %#v, want ErrorKindPattern", pattern, err)
		}
	}
}

func TestValidatePatternCanonicalizesAliasesByRejection(t *testing.T) {
	aliases := remotekey.WithHostAliases(map[string]string{"example": "git.example.com"})
	if err := remotekey.ValidatePattern("git.example.com/group/**", aliases); err != nil {
		t.Fatalf("canonical alias target pattern rejected: %v", err)
	}
	if err := remotekey.ValidatePattern("example/group/**", aliases); err == nil {
		t.Fatal("non-canonical alias pattern accepted")
	} else {
		var rkErr *remotekey.Error
		if !errors.As(err, &rkErr) || rkErr.Kind != remotekey.ErrorKindPattern {
			t.Fatalf("alias pattern error = %#v, want ErrorKindPattern", err)
		}
	}
}

func TestRank(t *testing.T) {
	tests := []struct {
		pattern string
		key     string
		want    int
	}{
		{"**", "example.com/group/repo", 0},
		{"example.com/**", "example.com/group/repo", len("example.com") + 1},
		{"example.com/group/**", "example.com/group/repo", len("example.com/group") + 1},
		{"example.com/group/repo", "example.com/group/repo", len("example.com/group/repo") + 2},
		{"example.com/group/**", "example.com/group/nested/repo", len("example.com/group") + 1},
		{"example.com/group/**", "example.com/group", -1},
		{"example.com/Employer/**", "example.com/employer/repo", -1},
		{"example.com/Employer/**", "example.com/Employer-other/repo", -1},
		{"example.com/group/repo", "example.com/group/other", -1},
		{"**", "", -1},
		{"example.com/**", "", -1},
		{"example.com/group/repo", "", -1},
	}
	for _, tc := range tests {
		if got := remotekey.Rank(tc.pattern, tc.key); got != tc.want {
			t.Errorf("Rank(%q,%q) = %d, want %d", tc.pattern, tc.key, got, tc.want)
		}
	}
}

func TestRankToleratesInvalidPatterns(t *testing.T) {
	// Rank is a lexical primitive and does not report validation errors. These
	// invalid shapes simply do not match; Select and ValidatePattern are the
	// validation boundaries.
	for _, pattern := range []string{"", "example.com/*/**", "example.com/repo**", "EXAMPLE.COM/group/**"} {
		if got := remotekey.Rank(pattern, "example.com/group/repo"); got != -1 {
			t.Errorf("Rank(%q) = %d, want -1", pattern, got)
		}
	}
}

func TestSelectPrecedence(t *testing.T) {
	candidates := []remotekey.Candidate[string]{
		{Value: "catch-all", Patterns: []string{"**"}},
		{Value: "host", Patterns: []string{"example.com/**"}},
		{Value: "group", Patterns: []string{"example.com/Employer/**"}},
		{Value: "exact", Patterns: []string{"example.com/Employer/Special"}},
	}
	tests := []struct {
		key     string
		want    string
		pattern string
	}{
		{"example.com/Employer/Special", "exact", "example.com/Employer/Special"},
		{"example.com/Employer/Repo", "group", "example.com/Employer/**"},
		{"example.com/Other/Repo", "host", "example.com/**"},
		{"example.org/Other/Repo", "catch-all", "**"},
	}
	for _, tc := range tests {
		selection, err := remotekey.Select(tc.key, candidates)
		if err != nil {
			t.Fatalf("Select(%q): %v", tc.key, err)
		}
		if selection.Outcome != remotekey.OutcomeMatch || selection.Hit.Value != tc.want || selection.Hit.Pattern != tc.pattern {
			t.Errorf("Select(%q) = %#v, want %q through %q", tc.key, selection, tc.want, tc.pattern)
		}
	}
}

func TestSelectOutcomeNoneAndEmptyKey(t *testing.T) {
	candidates := []remotekey.Candidate[string]{
		{Value: "no-patterns"},
		{Value: "catch-all", Patterns: []string{"**"}},
	}
	selection, err := remotekey.Select("example.org/group/repo", candidates)
	if err != nil || selection.Outcome != remotekey.OutcomeMatch || selection.Hit.Value != "catch-all" {
		t.Fatalf("Select matching catch-all = %#v, %v", selection, err)
	}
	selection, err = remotekey.Select("", candidates)
	if err != nil {
		t.Fatal(err)
	}
	if selection.Outcome != remotekey.OutcomeNone || selection.Outcome.String() != "none" {
		t.Fatalf("Select empty key = %#v, want none", selection)
	}
}

func TestSelectAmbiguity(t *testing.T) {
	candidates := []remotekey.Candidate[string]{
		{Value: "first", Patterns: []string{"example.com/group/**"}},
		{Value: "second", Patterns: []string{"example.com/group/**"}},
		{Value: "catch-all", Patterns: []string{"**"}},
	}
	selection, err := remotekey.Select("example.com/group/repo", candidates)
	if err != nil {
		t.Fatal(err)
	}
	if selection.Outcome != remotekey.OutcomeAmbiguous || selection.Outcome.String() != "ambiguous" {
		t.Fatalf("Select tie = %#v, want ambiguous", selection)
	}
	if len(selection.Tied) != 2 || selection.Tied[0].Value != "first" || selection.Tied[1].Value != "second" {
		t.Fatalf("ambiguous tied hits = %#v", selection.Tied)
	}
}

func TestSelectTieRank(t *testing.T) {
	type route struct {
		name   string
		source string
	}
	candidates := []remotekey.Candidate[route]{
		{Value: route{name: "shipped", source: "shipped"}, Patterns: []string{"example.com/group/**"}},
		{Value: route{name: "user", source: "user"}, Patterns: []string{"example.com/group/**"}},
	}
	selection, err := remotekey.Select(
		"example.com/group/repo",
		candidates,
		remotekey.WithTieRank(func(r route) int {
			if r.source == "user" {
				return 2
			}
			return 1
		}),
	)
	if err != nil {
		t.Fatal(err)
	}
	if selection.Outcome != remotekey.OutcomeMatch || selection.Hit.Value.name != "user" {
		t.Fatalf("Select with tie rank = %#v, want user match", selection)
	}

	selection, err = remotekey.Select(
		"example.com/group/repo",
		candidates,
		remotekey.WithTieRank(func(_ route) int { return 1 }),
	)
	if err != nil {
		t.Fatal(err)
	}
	if selection.Outcome != remotekey.OutcomeAmbiguous || len(selection.Tied) != 2 {
		t.Fatalf("Select with equal tie ranks = %#v, want two-way ambiguity", selection)
	}
}

func TestSelectCandidateBestPatternAndInvalidPattern(t *testing.T) {
	candidates := []remotekey.Candidate[string]{
		{Value: "multi", Patterns: []string{"**", "example.com/group/**"}},
	}
	selection, err := remotekey.Select("example.com/group/repo", candidates)
	if err != nil {
		t.Fatal(err)
	}
	if selection.Outcome != remotekey.OutcomeMatch || selection.Hit.Pattern != "example.com/group/**" {
		t.Fatalf("Select multi-pattern candidate = %#v", selection)
	}

	bad := []remotekey.Candidate[string]{{Value: "bad", Patterns: []string{"example.com/*/repo"}}}
	if _, err := remotekey.Select("", bad); err == nil {
		t.Fatal("invalid pattern accepted even for an empty key")
	}
}
