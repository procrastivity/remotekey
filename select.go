package remotekey

// Candidate is a value and the match patterns that select it.
// A candidate with no patterns never matches.
type Candidate[T any] struct {
	Value    T
	Patterns []string
}

// Hit describes a matching candidate value and the pattern that matched it.
type Hit[T any] struct {
	Value   T
	Pattern string
	Rank    int
}

// Outcome is the typed result vocabulary of Select.
type Outcome int

const (
	// OutcomeNone means no candidate pattern matched the key.
	OutcomeNone Outcome = iota
	// OutcomeMatch means exactly one best candidate remained after specificity and
	// optional tie-breaking.
	OutcomeMatch
	// OutcomeAmbiguous means two or more candidates tied at the best specificity and
	// tie rank.
	OutcomeAmbiguous
)

// String returns the stable lower-case outcome vocabulary word.
func (o Outcome) String() string {
	switch o {
	case OutcomeNone:
		return "none"
	case OutcomeMatch:
		return "match"
	case OutcomeAmbiguous:
		return "ambiguous"
	default:
		return "unknown"
	}
}

// Selection is the typed result of Select. Hit is meaningful only when the
// outcome is OutcomeMatch. Tied contains the equally best hits when the
// outcome is OutcomeAmbiguous.
type Selection[T any] struct {
	Outcome Outcome
	Hit     Hit[T]
	Tied    []Hit[T]
}

type selectConfig[T any] struct {
	tieRank func(T) int
}

// SelectOption configures Select.
type SelectOption[T any] func(*selectConfig[T])

// WithTieRank gives candidates of equal pattern specificity a caller-owned
// priority. Larger ranks win; equal ranks remain ambiguous. This is where
// policy such as "user configuration beats shipped configuration" belongs.
// Pattern specificity still dominates tie rank.
func WithTieRank[T any](rank func(T) int) SelectOption[T] {
	return func(c *selectConfig[T]) {
		c.tieRank = rank
	}
}

// Select chooses the best candidate for key. The key is expected to be a
// canonical key produced by Normalize; matching itself is lexical and empty
// keys match nothing.
//
// Every pattern in every candidate is validated before selection, even when
// key is empty, so malformed routing data cannot silently disappear. Select
// does not take Normalize host-alias options: patterns must already be
// canonical after the caller has applied whatever alias policy governs its
// routing data. Within a candidate carrying several patterns, only its
// highest-ranking pattern participates in candidate comparison. Exact matches
// outrank prefix matches, which outrank **, according to Rank. Without
// WithTieRank, any tie between different candidates is ambiguous.
func Select[T any](key string, candidates []Candidate[T], opts ...SelectOption[T]) (Selection[T], error) {
	cfg := selectConfig[T]{}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}

	bestRank := -1
	bestTieRank := 0
	var best []Hit[T]

	for _, candidate := range candidates {
		candidateHit := Hit[T]{Value: candidate.Value, Rank: -1}
		for _, pattern := range candidate.Patterns {
			if err := ValidatePattern(pattern); err != nil {
				return Selection[T]{}, err
			}
			rank := Rank(pattern, key)
			if rank > candidateHit.Rank {
				candidateHit.Pattern = pattern
				candidateHit.Rank = rank
			}
		}
		if candidateHit.Rank < 0 {
			continue
		}

		tieRank := 0
		if cfg.tieRank != nil {
			tieRank = cfg.tieRank(candidate.Value)
		}
		switch {
		case candidateHit.Rank > bestRank:
			bestRank = candidateHit.Rank
			bestTieRank = tieRank
			best = []Hit[T]{candidateHit}
		case candidateHit.Rank == bestRank:
			switch {
			case cfg.tieRank == nil || tieRank == bestTieRank:
				best = append(best, candidateHit)
			case tieRank > bestTieRank:
				bestTieRank = tieRank
				best = []Hit[T]{candidateHit}
			}
		}
	}

	switch len(best) {
	case 0:
		return Selection[T]{Outcome: OutcomeNone}, nil
	case 1:
		return Selection[T]{Outcome: OutcomeMatch, Hit: best[0]}, nil
	default:
		return Selection[T]{Outcome: OutcomeAmbiguous, Tied: best}, nil
	}
}
