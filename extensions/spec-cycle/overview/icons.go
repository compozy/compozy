package overview

import (
	"html/template"
	"strings"
	"sync"
)

// The icons are a fixed Lucide subset, one "name<TAB>SVG children" line each. See
// assets/LUCIDE-LICENSE.txt for the license notice.
var iconPaths = sync.OnceValue(func() map[string]string {
	data := mustAsset("assets/lucide-icons.tsv")
	icons := make(map[string]string)
	for line := range strings.Lines(data) {
		name, paths, ok := strings.Cut(strings.TrimSpace(line), "\t")
		if ok {
			icons[name] = paths
		}
	}
	return icons
})

// KnownIcon reports whether name is one of the embedded icons.
func KnownIcon(name string) bool {
	_, ok := iconPaths()[name]
	return ok
}

// icon returns the inline SVG for name. An unknown or empty name returns nothing.
func icon(name string) template.HTML {
	paths, ok := iconPaths()[name]
	if !ok {
		return ""
	}
	//nolint:gosec // The paths come from the embedded icon file, never from authored text.
	return template.HTML(`<svg class="i" viewBox="0 0 24 24" aria-hidden="true" focusable="false">` + paths + `</svg>`)
}
