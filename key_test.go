package remotekey_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/procrastivity/remotekey"
)

func TestNormalizeTable(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"scp with user", "git@example.com:Group/Repo.git", "example.com/Group/Repo"},
		{"scp without user", "example.com:Group/Repo.git", "example.com/Group/Repo"},
		{"https", "https://example.com/Group/Repo.git", "example.com/Group/Repo"},
		{"http", "http://example.com/Group/Repo.git", "example.com/Group/Repo"},
		{"git scheme", "git://example.com/Group/Repo.git", "example.com/Group/Repo"},
		{"ssh default port dropped", "ssh://git@example.com:22/team/repo/", "example.com/team/repo"},
		{"ssh non-default port dropped", "ssh://git@example.com:2222/team/repo", "example.com/team/repo"},
		{"https non-default port dropped", "https://example.com:8443/acme/widget.git", "example.com/acme/widget"},
		{"credentials dropped", "https://alice:secret@example.com/acme/widget.git", "example.com/acme/widget"},
		{"host lowercased", "https://ExAmPlE.COM/Acme/Widget", "example.com/Acme/Widget"},
		{"path case preserved", "git@example.com:CaseSensitive/Repo.git", "example.com/CaseSensitive/Repo"},
		{"tilde segment", "git@example.com:~user/repo.git", "example.com/~user/repo"},
		{"single-label host", "git@example:team/repo.git", "example/team/repo"},
		{"current key unchanged", "example.com/Acme/Widget", "example.com/Acme/Widget"},
		{"key-like uppercase host canonicalized", "EXAMPLE.COM/Acme/Widget", "example.com/Acme/Widget"},
		{"trailing slash without git suffix", "https://example.com/acme/widget/", "example.com/acme/widget"},
		{"git suffix before trailing slash", "https://example.com/acme/widget.git/", "example.com/acme/widget"},
		{"dot inside segment", "https://example.com/org/re.po", "example.com/org/re.po"},
		{"underscore and tilde", "https://example.com/org/re_po~/x-y", "example.com/org/re_po~/x-y"},
		{"outer whitespace", "  https://example.com/acme/widget.git\n", "example.com/acme/widget"},
		{"scp absolute path", "git@example.com:/team/repo.git", "example.com/team/repo"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := remotekey.Normalize(tc.input)
			if err != nil {
				t.Fatalf("Normalize(%q): %v", tc.input, err)
			}
			if got != tc.want {
				t.Fatalf("Normalize(%q) = %q, want %q", tc.input, got, tc.want)
			}
			if err := remotekey.Validate(got); err != nil {
				t.Fatalf("normalized output does not Validate: %v", err)
			}
			again, err := remotekey.Normalize(got)
			if err != nil || again != got {
				t.Fatalf("Normalize is not idempotent for %q: %q, %v", got, again, err)
			}
		})
	}
}

func TestNormalizeEquivalentInputs(t *testing.T) {
	inputs := []string{
		"git@example.com:acme/widget.git",
		"https://example.com/acme/widget.git",
		"http://example.com/acme/widget.git",
		"ssh://git@example.com/acme/widget.git",
		"git://example.com:9418/acme/widget.git",
		"ssh://git@example.com:2222/acme/widget.git",
		"https://alice:secret@example.com/acme/widget/",
	}
	want := "example.com/acme/widget"
	for _, input := range inputs {
		got, err := remotekey.Normalize(input)
		if err != nil || got != want {
			t.Errorf("Normalize(%q) = %q, %v; want %q", input, got, err, want)
		}
	}
}

func TestNormalizeSCPLegacyPortAmbiguity(t *testing.T) {
	// Scp syntax has no port, but this spelling is byte-for-byte identical to
	// a legacy host:port/path stored key. Normalize must not guess which one
	// the caller meant; Rekey is the only operation with enough context to make
	// the stored-key reading.
	for _, input := range []string{
		"example.com:2222/team/repo",
		"git@example.com:2222/team/repo",
		"example.com:02222/team/repo",
		"example.com:2222/",
	} {
		_, err := remotekey.Normalize(input)
		if err == nil {
			t.Errorf("Normalize(%q) succeeded, want legacy-ambiguity error", input)
			continue
		}
		var rkErr *remotekey.Error
		if !errors.As(err, &rkErr) || rkErr.Kind != remotekey.ErrorKindShape || rkErr.Segment == "" {
			t.Errorf("Normalize(%q) error = %#v, want structured shape error with numeric segment", input, err)
		}
	}

	// Without a following slash there is no legacy host:port/path shape. An
	// absolute scp path also cannot be confused with that legacy shape because
	// the slash immediately follows the colon.
	for input, want := range map[string]string{
		"example.com:2222":          "example.com/2222",
		"example.com:/2222/team":    "example.com/2222/team",
		"example.com:2222team/repo": "example.com/2222team/repo",
		"git@example.com:team/2222": "example.com/team/2222",
	} {
		got, err := remotekey.Normalize(input)
		if err != nil || got != want {
			t.Errorf("Normalize(%q) = %q, %v; want %q", input, got, err, want)
		}
	}

	rekeyed, changed, err := remotekey.Rekey("example.com:2222/team/repo")
	if err != nil {
		t.Fatal(err)
	}
	if !changed || rekeyed != "example.com/team/repo" {
		t.Fatalf("Rekey legacy ambiguity = %q, %v; want example.com/team/repo, true", rekeyed, changed)
	}
}

func TestNormalizeHostAliases(t *testing.T) {
	aliases := remotekey.WithHostAliases(map[string]string{
		"example":           "git.example.com",
		"upper.example.com": "git.example.org",
		"chain.example.com": "example",
	})
	for input, want := range map[string]string{
		"git@example:team/repo.git":              "git.example.com/team/repo",
		"https://EXAMPLE/team/repo.git":          "git.example.com/team/repo",
		"example/team/repo":                      "git.example.com/team/repo",
		"https://upper.example.com/team/repo":    "git.example.org/team/repo",
		"git@chain.example.com:team/repo.git":    "git.example.com/team/repo",
		"https://git.example.com/team/repo":      "git.example.com/team/repo",
		"ssh://git@git.example.com:22/team/repo": "git.example.com/team/repo",
		"ssh://git@git.example.org:22/team/repo": "git.example.org/team/repo",
		"example.com/team/repo":                  "example.com/team/repo",
	} {
		got, err := remotekey.Normalize(input, aliases)
		if err != nil || got != want {
			t.Errorf("Normalize(%q) = %q, %v; want %q", input, got, err, want)
		}
	}
	cycleAliases := remotekey.WithHostAliases(map[string]string{
		"cycle1.example.com": "cycle2.example.com",
		"cycle2.example.com": "cycle1.example.com",
	})
	if _, err := remotekey.Normalize("git@cycle1.example.com:team/repo", cycleAliases); err == nil {
		t.Fatal("alias cycle accepted")
	} else {
		var rkErr *remotekey.Error
		if !errors.As(err, &rkErr) || rkErr.Kind != remotekey.ErrorKindAlias {
			t.Fatalf("alias cycle error = %#v, want ErrorKindAlias", err)
		}
	}
}

func TestHostAliasValidation(t *testing.T) {
	for name, aliases := range map[string]map[string]string{
		"bad alias":        {"bad_alias.example.com": "example.com"},
		"bad canonical":    {"short.example.com": "bad_alias.example.com"},
		"alias whitespace": {" short.example.com": "example.com"},
		"alias scheme":     {"short.example.com": "https://example.com"},
		"duplicate alias":  {"SHORT.example.com": "example.com", "short.example.com": "example.org"},
	} {
		option := remotekey.WithHostAliases(aliases)
		if _, err := remotekey.Normalize("git@example.com:group/repo", option); err == nil {
			t.Errorf("%s accepted by Normalize", name)
		}
		if err := remotekey.ValidatePattern("**", option); err == nil {
			t.Errorf("%s accepted by ValidatePattern", name)
		}
	}
}

func TestNormalizeRejects(t *testing.T) {
	longPath := make([]string, remotekey.MaxPathSegments+1)
	for i := range longPath {
		longPath[i] = "x"
	}
	longSegment := strings.Repeat("x", remotekey.MaxKeyBytes)

	tests := []struct {
		name  string
		input string
		kind  remotekey.ErrorKind
	}{
		{"empty", "", remotekey.ErrorKindEmpty},
		{"whitespace", "   ", remotekey.ErrorKindEmpty},
		{"no shape", "not-a-remote-at-all", remotekey.ErrorKindShape},
		{"absolute local path", "/tmp/repo", remotekey.ErrorKindShape},
		{"dot local path", "./repo", remotekey.ErrorKindShape},
		{"dot-dot local path", "../repo", remotekey.ErrorKindShape},
		{"tilde local path", "~/repo", remotekey.ErrorKindShape},
		{"drive-relative local path", "C:repo", remotekey.ErrorKindShape},
		{"drive local path", "C:/repo", remotekey.ErrorKindShape},
		{"drive backslash local path", `C:\repo`, remotekey.ErrorKindShape},
		{"file URL", "file:///tmp/repo", remotekey.ErrorKindUnsupportedScheme},
		{"opaque file URL", "file:/tmp/repo", remotekey.ErrorKindUnsupportedScheme},
		{"uppercase opaque file URL", "FILE:repo", remotekey.ErrorKindUnsupportedScheme},
		{"ftp URL", "ftp://example.com/repo", remotekey.ErrorKindUnsupportedScheme},
		{"empty URL userinfo", "https://@example.com/group/repo", remotekey.ErrorKindShape},
		{"empty scp userinfo", "@example.com:group/repo", remotekey.ErrorKindShape},
		{"no host", "https:///group/repo", remotekey.ErrorKindHost},
		{"port-only URL authority", "https://:8080/group/repo", remotekey.ErrorKindHost},
		{"no path", "https://example.com", remotekey.ErrorKindPath},
		{"empty port", "https://example.com:/group/repo", remotekey.ErrorKindHost},
		{"IPv6 URL", "https://[2001:db8::1]/group/repo", remotekey.ErrorKindIPv6},
		{"IPv6 URL with empty port", "https://[2001:db8::1]:/group/repo", remotekey.ErrorKindIPv6},
		{"IPv6 scp-like", "[2001:db8::1]:group/repo", remotekey.ErrorKindIPv6},
		{"dot host", "https://./group/repo", remotekey.ErrorKindHost},
		{"dot-dot host", "https://../group/repo", remotekey.ErrorKindHost},
		{"host underscore", "https://ex_ample.com/group/repo", remotekey.ErrorKindCharacter},
		{"host unicode", "https://éxample.com/group/repo", remotekey.ErrorKindCharacter},
		{"path space", "https://example.com/group/re po", remotekey.ErrorKindCharacter},
		{"path percent escape", "https://example.com/group/re%20po", remotekey.ErrorKindCharacter},
		{"path encoded slash", "https://example.com/group%2Frepo", remotekey.ErrorKindCharacter},
		{"path empty segment", "https://example.com/group//repo", remotekey.ErrorKindPath},
		{"path double trailing slash", "https://example.com/group/repo//", remotekey.ErrorKindPath},
		{"dot segment", "https://example.com/group/./repo", remotekey.ErrorKindPath},
		{"dot-dot segment", "https://example.com/group/../repo", remotekey.ErrorKindPath},
		{"bare .git path", "https://example.com/group/.git", remotekey.ErrorKindPath},
		{"double .git suffix", "https://example.com/group/repo.git.git", remotekey.ErrorKindPath},
		{"URL query", "https://example.com/group/repo?x=1", remotekey.ErrorKindQueryFragment},
		{"URL fragment", "https://example.com/group/repo#fragment", remotekey.ErrorKindQueryFragment},
		{"scp query", "git@example.com:group/repo?x=1", remotekey.ErrorKindQueryFragment},
		{"key fragment", "example.com/group/repo#fragment", remotekey.ErrorKindQueryFragment},
		{"too many segments", "https://example.com/" + strings.Join(longPath, "/"), remotekey.ErrorKindBound},
		{"too many bytes", "https://example.com/" + longSegment, remotekey.ErrorKindBound},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := remotekey.Normalize(tc.input)
			if err == nil {
				t.Fatalf("Normalize(%q) succeeded, want %s", tc.input, tc.kind)
			}
			var rkErr *remotekey.Error
			if !errors.As(err, &rkErr) {
				t.Fatalf("Normalize(%q) error type %T, want *remotekey.Error", tc.input, err)
			}
			if rkErr.Kind != tc.kind {
				t.Fatalf("Normalize(%q) kind = %q, want %q (error %v)", tc.input, rkErr.Kind, tc.kind, err)
			}
		})
	}
}

func TestNormalizeAcceptsBoundsExactly(t *testing.T) {
	segments := make([]string, remotekey.MaxPathSegments)
	for i := range segments {
		segments[i] = "x"
	}
	segmentKey := "example.com/" + strings.Join(segments, "/")
	if err := remotekey.Validate(segmentKey); err != nil {
		t.Fatalf("20-segment boundary key rejected: %v", err)
	}

	// example.com plus its separating slash is 12 bytes. Twenty path segments
	// have 19 internal slashes, so their letters must add 224 bytes for an
	// exact 255-byte key: sixteen 11-byte segments and four 12-byte segments.
	segments = make([]string, remotekey.MaxPathSegments)
	for i := range segments {
		width := 11
		if i >= 16 {
			width = 12
		}
		segments[i] = strings.Repeat("x", width)
	}
	byteKey := "example.com/" + strings.Join(segments, "/")
	if len(byteKey) != remotekey.MaxKeyBytes {
		t.Fatalf("test construction is %d bytes, want %d", len(byteKey), remotekey.MaxKeyBytes)
	}
	if err := remotekey.Validate(byteKey); err != nil {
		t.Fatalf("255-byte boundary key rejected: %v", err)
	}
	got, err := remotekey.Normalize("https://example.com/" + strings.Join(segments, "/"))
	if err != nil || got != byteKey {
		t.Fatalf("Normalize 255-byte boundary = %q, %v", got, err)
	}
}

func TestValidate(t *testing.T) {
	valid := []string{
		"example.com/group/repo",
		"example.com/Group/Repo",
		"example/group/repo",
		"example.com/~user/re_po-x.y",
		"a/b",
	}
	for _, key := range valid {
		if err := remotekey.Validate(key); err != nil {
			t.Errorf("Validate(%q): %v", key, err)
		}
	}

	invalid := []string{
		"",
		"example.com",
		"example.com/",
		"EXAMPLE.COM/group/repo",
		"example.com/group/repo/",
		"example.com/group/repo.git",
		"example.com/group//repo",
		"example.com/group/../repo",
		"example.com/group/re po",
		"ex_ample.com/group/repo",
	}
	for _, key := range invalid {
		if err := remotekey.Validate(key); err == nil {
			t.Errorf("Validate(%q) succeeded, want error", key)
		}
	}
}

func TestErrorsDoNotCarryCredentials(t *testing.T) {
	for _, input := range []string{
		"https://alice:secret@example.com/group/re po",
		"https://alice:secret@example.com:abc/group/repo",
		"https://alice:sec%zzret@example.com/group/repo",
	} {
		_, err := remotekey.Normalize(input)
		if err == nil {
			t.Fatalf("Normalize(%q) succeeded, want error", input)
		}
		if strings.Contains(err.Error(), "alice") || strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "%zz") {
			t.Fatalf("error leaks userinfo: %q", err)
		}
	}
}

func TestErrorDetails(t *testing.T) {
	_, err := remotekey.Normalize("https://example.com/group/../repo")
	if err == nil {
		t.Fatal("expected error")
	}
	var rkErr *remotekey.Error
	if !errors.As(err, &rkErr) {
		t.Fatalf("error type %T", err)
	}
	if rkErr.Segment != ".." || rkErr.Kind != remotekey.ErrorKindPath {
		t.Fatalf("structured path error = %#v", rkErr)
	}
	if !strings.Contains(err.Error(), `".."`) || !strings.Contains(err.Error(), "dot-dot") {
		t.Fatalf("unhelpful error %q", err)
	}

	_, err = remotekey.Normalize("https://example.com/group/re po")
	if err == nil {
		t.Fatal("expected error")
	}
	if !errors.As(err, &rkErr) || rkErr.Char != '%' || rkErr.Offset != 2 || rkErr.Segment != "re%20po" {
		t.Fatalf("structured character error = %#v", rkErr)
	}

	_, err = remotekey.Normalize("https://example.com/" + strings.Repeat("x", remotekey.MaxKeyBytes))
	if err == nil {
		t.Fatal("expected error")
	}
	if !errors.As(err, &rkErr) || rkErr.Kind != remotekey.ErrorKindBound || rkErr.Limit != remotekey.MaxKeyBytes || rkErr.Actual <= rkErr.Limit {
		t.Fatalf("structured bound error = %#v", rkErr)
	}
}

func TestRekey(t *testing.T) {
	tests := []struct {
		name    string
		stored  string
		want    string
		changed bool
	}{
		{"current unchanged", "example.com/group/repo", "example.com/group/repo", false},
		{"current case preserved", "example.com/Group/Repo", "example.com/Group/Repo", false},
		{"host port", "example.com:2222/group/repo", "example.com/group/repo", true},
		{"https scheme host port", "https:example.com:8443/group/repo", "example.com/group/repo", true},
		{"ssh scheme host port", "ssh:example.com:2222/group/repo", "example.com/group/repo", true},
		{"http scheme host port", "http:example.com:8080/group/repo", "example.com/group/repo", true},
		{"git scheme host port", "git:example.com:9418/group/repo", "example.com/group/repo", true},
		{"single-label host", "example:2222/group/repo", "example/group/repo", true},
		{"leading zero port", "example.com:02222/group/repo", "example.com/group/repo", true},
		{"numeric first path segment preserved", "example.com:2222/2222/repo", "example.com/2222/repo", true},
		{"tilde path", "example.com:2222/~user/repo", "example.com/~user/repo", true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, changed, err := remotekey.Rekey(tc.stored)
			if err != nil {
				t.Fatalf("Rekey(%q): %v", tc.stored, err)
			}
			if got != tc.want || changed != tc.changed {
				t.Fatalf("Rekey(%q) = %q, %v; want %q, %v", tc.stored, got, changed, tc.want, tc.changed)
			}
		})
	}
}

func TestRekeyMergesAreCallerOwned(t *testing.T) {
	inputs := []string{
		"ssh:example.com:2222/group/repo",
		"example.com:2222/group/repo",
		"https:example.com:443/group/repo",
	}
	seen := map[string]int{}
	for _, input := range inputs {
		current, changed, err := remotekey.Rekey(input)
		if err != nil || !changed {
			t.Fatalf("Rekey(%q) = %q, %v, %v", input, current, changed, err)
		}
		seen[current]++
	}
	if len(seen) != 1 || seen["example.com/group/repo"] != len(inputs) {
		t.Fatalf("legacy keys did not merge to one current key: %#v", seen)
	}
}

func TestRekeyHostAlias(t *testing.T) {
	aliases := remotekey.WithHostAliases(map[string]string{"example": "git.example.com"})
	got, changed, err := remotekey.Rekey("example:2222/group/repo", aliases)
	if err != nil || !changed || got != "git.example.com/group/repo" {
		t.Fatalf("Rekey legacy alias = %q, %v, %v", got, changed, err)
	}
	got, changed, err = remotekey.Rekey("example/group/repo", aliases)
	if err != nil || !changed || got != "git.example.com/group/repo" {
		t.Fatalf("Rekey current alias = %q, %v, %v", got, changed, err)
	}
	got, changed, err = remotekey.Rekey("git.example.com/group/repo", aliases)
	if err != nil || changed || got != "git.example.com/group/repo" {
		t.Fatalf("Rekey canonical alias target = %q, %v, %v", got, changed, err)
	}
}

func TestRekeyHostAliasErrors(t *testing.T) {
	tests := []struct {
		name    string
		aliases map[string]string
	}{
		{"cycle", map[string]string{"a.example.com": "b.example.com", "b.example.com": "a.example.com"}},
		{"duplicate after case folding", map[string]string{"example": "git.example.com", "EXAMPLE": "git.example.com"}},
		{"invalid alias host", map[string]string{"ex ample": "git.example.com"}},
		{"invalid canonical host", map[string]string{"example": "git example.com"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := remotekey.Rekey("example.com/group/repo", remotekey.WithHostAliases(tc.aliases))
			if err == nil {
				t.Fatal("invalid host aliases accepted")
			}
			var rkErr *remotekey.Error
			if !errors.As(err, &rkErr) || rkErr.Kind != remotekey.ErrorKindAlias {
				t.Fatalf("alias error = %#v, want ErrorKindAlias", err)
			}
		})
	}
}

func TestRekeyRejects(t *testing.T) {
	for _, input := range []string{
		"",
		"   ",
		"https://example.com:8443/group/repo",
		"git@example.com:group/repo",
		"example.com:abc/group/repo",
		"example.com:/group/repo",
		"example.com:2222",
		"example.com/group/repo.git",
		"example.com:2222/group/repo.git",
		"example.com:2222/group/repo/",
		"EXAMPLE.COM/group/repo",
		"EXAMPLE.COM:2222/group/repo",
		"file:example.com:2222/group/repo",
		"nonsense:example.com:2222/group/repo",
		"example.com/group/repo?x=1",
	} {
		if _, _, err := remotekey.Rekey(input); err == nil {
			t.Errorf("Rekey(%q) succeeded, want error", input)
		}
	}
}

func TestVocabularyUnknownStrings(t *testing.T) {
	if got := remotekey.Adoption(99).String(); got != "unknown" {
		t.Errorf("unknown Adoption string = %q", got)
	}
	if got := remotekey.Outcome(99).String(); got != "unknown" {
		t.Errorf("unknown Outcome string = %q", got)
	}
}

func TestCompareAdoption(t *testing.T) {
	tests := []struct {
		stored, observed string
		want             remotekey.Adoption
		word             string
	}{
		{"", "", remotekey.AdoptionNone, "none"},
		{"", "example.com/group/repo", remotekey.AdoptionAdopt, "adopt"},
		{"example.com/group/repo", "", remotekey.AdoptionNone, "none"},
		{"example.com/group/repo", "example.com/group/repo", remotekey.AdoptionNone, "none"},
		{"example.com/group/repo", "example.com/group/other", remotekey.AdoptionMismatch, "mismatch"},
		{"example.com/group/repo", "example.com/group/Repo", remotekey.AdoptionMismatch, "mismatch"},
	}
	for _, tc := range tests {
		if got := remotekey.CompareAdoption(tc.stored, tc.observed); got != tc.want || got.String() != tc.word {
			t.Errorf("CompareAdoption(%q,%q) = %v (%q), want %v (%q)", tc.stored, tc.observed, got, got, tc.want, tc.word)
		}
	}
}
