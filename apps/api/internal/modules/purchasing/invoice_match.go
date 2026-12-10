package purchasing

import (
	"slices"
	"strings"
	"unicode"

	"github.com/google/uuid"
)

// candidate is an item (or supplier) a name read from an invoice may be matched to.
type candidate struct {
	ID   uuid.UUID
	Name string
	norm string
}

func newCandidate(id uuid.UUID, name string) candidate {
	return candidate{ID: id, Name: name, norm: normName(name)}
}

// normName lower-cases a name, keeps letters and digits, and collapses every other run into one space, so "GULA  Pasir
// 1kg." and "Gula pasir 1kg" compare equal.
func normName(s string) string {
	var b strings.Builder
	space := true
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			space = false
		} else if !space {
			b.WriteByte(' ')
			space = true
		}
	}
	return strings.TrimSpace(b.String())
}

// suggest returns the candidate a name most likely means, or false. It is a guess the owner confirms, never a
// decision: an equal name wins; otherwise the candidate that shares the most words with the name, provided at least
// half of the words of the name are shared. Ties go to the earlier candidate, so the answer does not depend on map
// order.
func suggest(name string, cands []candidate) (candidate, bool) {
	n := normName(name)
	if n == "" {
		return candidate{}, false
	}
	for _, c := range cands {
		if c.norm == n {
			return c, true
		}
	}
	words := strings.Fields(n)
	var best candidate
	bestShared := 0
	for _, c := range cands {
		shared := 0
		cw := strings.Fields(c.norm)
		for _, w := range words {
			if slices.Contains(cw, w) {
				shared++
			}
		}
		if shared*2 >= len(words) && shared > bestShared {
			best, bestShared = c, shared
		}
	}
	return best, bestShared > 0
}
