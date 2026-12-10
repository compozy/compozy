package providerusage

import (
	"cmp"
	"slices"
	"strings"
)

func sortAgyWindows(windows []Window) {
	slices.SortFunc(windows, func(a, b Window) int {
		return cmp.Or(
			cmp.Compare(agyWindowFamily(a), agyWindowFamily(b)),
			cmp.Compare(a.ID, b.ID),
		)
	})
}

func agyWindowFamily(window Window) int {
	text := strings.ToLower(window.ID + " " + window.Label)
	if strings.Contains(text, "gemini") {
		return 0
	}
	if strings.HasPrefix(window.ID, "bucket:3p-") ||
		strings.Contains(text, "claude") || strings.Contains(text, "gpt") {
		return 1
	}
	return 2
}
