package remotekey

// Adoption is the comparison vocabulary for a stored key and a freshly
// observed key.
type Adoption int

const (
	// AdoptionNone means there is nothing to adopt: either both keys are the
	// same, or the observed side is absent.
	AdoptionNone Adoption = iota
	// AdoptionAdopt means there is no stored key and an observed key is present.
	AdoptionAdopt
	// AdoptionMismatch means both keys are present and different. The caller
	// decides what the mismatch means; this package never silently rebinds.
	AdoptionMismatch
)

// String returns the stable lower-case vocabulary word.
func (a Adoption) String() string {
	switch a {
	case AdoptionNone:
		return "none"
	case AdoptionAdopt:
		return "adopt"
	case AdoptionMismatch:
		return "mismatch"
	default:
		return "unknown"
	}
}

// CompareAdoption compares a stored key with an observed key using the common
// adoption rule: a keyless clone may adopt the first observed identity; a
// keyed clone is never silently rebound.
//
// The inputs are expected to be canonical keys already produced by Normalize.
// The comparison is deliberately byte-for-byte and does not validate them.
func CompareAdoption(stored, observed string) Adoption {
	switch {
	case observed == "":
		return AdoptionNone
	case stored == "":
		return AdoptionAdopt
	case stored == observed:
		return AdoptionNone
	default:
		return AdoptionMismatch
	}
}
