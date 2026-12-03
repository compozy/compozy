package redact

import (
	"math"
	"strings"
)

const (
	minimumEntropyTokenLength = 28
	minimumEntropyBitsPerRune = 3.6
)

var entropyCandidateBytes = func() [256]bool {
	var table [256]bool
	for c := byte('A'); c <= 'Z'; c++ {
		table[c] = true
	}
	for c := byte('a'); c <= 'z'; c++ {
		table[c] = true
	}
	for c := byte('0'); c <= '9'; c++ {
		table[c] = true
	}
	table['_'] = true
	table['+'] = true
	table['/'] = true
	table['='] = true
	return table
}()

func redactEntropyCandidates(value string) string {
	if len(value) < minimumEntropyTokenLength {
		return value
	}
	var redacted strings.Builder
	last := 0
	changed := false
	for i := 0; i < len(value); {
		if !entropyCandidateBytes[value[i]] {
			i++
			continue
		}
		start := i
		i++
		for i < len(value) && entropyCandidateBytes[value[i]] {
			i++
		}
		if i-start < minimumEntropyTokenLength {
			continue
		}
		candidate := value[start:i]
		if looksLikePathCandidate(value, start, candidate) || !looksLikeHighEntropySecret(candidate) {
			continue
		}
		if !changed {
			redacted.Grow(len(value))
			changed = true
		}
		redacted.WriteString(value[last:start])
		redacted.WriteString(Marker)
		last = i
	}
	if !changed {
		return value
	}
	redacted.WriteString(value[last:])
	return redacted.String()
}

func looksLikePathCandidate(value string, start int, candidate string) bool {
	if strings.HasPrefix(candidate, "/") || strings.Count(candidate, "/") > 1 {
		return true
	}
	return start > 0 && (value[start-1] == '/' || value[start-1] == '\\')
}

func looksLikeHighEntropySecret(candidate string) bool {
	if len(candidate) < minimumEntropyTokenLength || alreadyRedacted(candidate) {
		return false
	}
	counts, end, eligible := scanEntropyCandidate(candidate)
	if !eligible || end == 0 {
		return false
	}
	return shannonEntropyBits(&counts, end) >= minimumEntropyBitsPerRune
}

func scanEntropyCandidate(candidate string) ([128]int, int, bool) {
	// Candidate tokens from entropyCandidateBytes are strictly ASCII.
	var counts [128]int
	var hasLower, hasUpper, hasDigit bool
	allHex := true
	end := len(candidate)
	for end > 0 && candidate[end-1] == '=' {
		end--
	}
	for i := 0; i < len(candidate); i++ {
		c := candidate[i]
		switch {
		case c >= 'a' && c <= 'z':
			hasLower = true
			if c > 'f' {
				allHex = false
			}
		case c >= 'A' && c <= 'Z':
			hasUpper = true
			if c > 'F' {
				allHex = false
			}
		case c >= '0' && c <= '9':
			hasDigit = true
		default:
			allHex = false
		}
		if i < end && c < 128 {
			counts[c]++
		}
	}
	return counts, end, !allHex && hasLower && hasUpper && hasDigit
}

func shannonEntropyBits(counts *[128]int, totalRunes int) float64 {
	total := float64(totalRunes)
	var entropy float64
	for _, count := range counts {
		if count == 0 {
			continue
		}
		probability := float64(count) / total
		entropy -= probability * math.Log2(probability)
	}
	return entropy
}
