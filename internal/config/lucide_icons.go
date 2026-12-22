package config

import (
	_ "embed"
	"strings"
	"sync"
)

//go:embed lucide_icons.gen.txt
var lucideIconData string

var lucideIcons = sync.OnceValue(func() map[string]struct{} { return parseLucideIconCatalog(lucideIconData) })

func parseLucideIconCatalog(data string) map[string]struct{} {
	icons := make(map[string]struct{})
	for line := range strings.SplitSeq(data, "\n") {
		if slug := strings.TrimSuffix(line, "\r"); slug != "" {
			icons[slug] = struct{}{}
		}
	}
	return icons
}

// HasLucideIcon reports whether the embedded catalog contains the exact slug.
func HasLucideIcon(slug string) bool {
	_, found := lucideIcons()[slug]
	return found
}
