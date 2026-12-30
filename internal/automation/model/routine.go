package model

import (
	"strings"

	"github.com/compozy/compozy/internal/searchtext"
)

type trigram [3]rune

// RoutineIndex uses the same wording comparison for grouping requests and finding existing schedules.
// Each index belongs to one profile and workspace.
type RoutineIndex struct {
	postings map[trigram][]int
	sizes    []int
}

func routineTerms(text string) map[trigram]struct{} {
	runes := []rune(strings.Join(strings.Fields(searchtext.MatchKey(text)), " "))
	if len(runes) < 3 {
		return nil
	}
	terms := make(map[trigram]struct{}, len(runes)-2)
	for n := 0; n+3 <= len(runes); n++ {
		terms[trigram(runes[n:n+3])] = struct{}{}
	}
	return terms
}

// Group returns the nearest representative and adds a new one if none matches.
func (idx *RoutineIndex) Group(text string) int {
	terms := routineTerms(text)
	if len(terms) == 0 {
		return -1
	}
	if best := idx.match(terms); best >= 0 {
		return best
	}
	return idx.add(terms)
}

func (idx *RoutineIndex) Add(text string) {
	if terms := routineTerms(text); len(terms) > 0 {
		idx.add(terms)
	}
}

func (idx *RoutineIndex) Matches(text string) bool {
	return len(idx.sizes) != 0 && idx.match(routineTerms(text)) >= 0
}

func (idx *RoutineIndex) add(terms map[trigram]struct{}) int {
	if idx.postings == nil {
		idx.postings = make(map[trigram][]int)
	}
	index := len(idx.sizes)
	for term := range terms {
		idx.postings[term] = append(idx.postings[term], index)
	}
	idx.sizes = append(idx.sizes, len(terms))
	return index
}

func (idx *RoutineIndex) match(terms map[trigram]struct{}) int {
	counts := make(map[int]int)
	for part := range terms {
		for _, index := range idx.postings[part] {
			counts[index]++
		}
	}
	// A Dice coefficient of 0.70 admits small wording changes.
	best, score := -1, 0.70
	for index, shared := range counts {
		overlap := 2 * float64(shared) / float64(idx.sizes[index]+len(terms))
		if overlap > score || overlap == score && (best < 0 || index < best) {
			best, score = index, overlap
		}
	}
	return best
}
