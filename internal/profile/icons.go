package profile

import "github.com/compozy/compozy/internal/config"

func isCatalogIcon(slug string) bool {
	return config.HasLucideIcon(slug)
}

// Remove in v0.5.0 after migrating persisted pre-1.61 Lucide names.
func canonicalIcon(slug string) string {
	switch slug {
	case "album":
		return "square-bookmark"
	case "book-marked":
		return "book-bookmark"
	case "building-2":
		return "building-complex"
	case "flip-horizontal-2":
		return "triangles-centerline-dashed-horizontal"
	case "flip-vertical-2":
		return "triangles-centerline-dashed-vertical"
	case "music":
		return "eighth-notes"
	case "music-2":
		return "eighth-note"
	case "music-3":
		return "half-note"
	case "music-4":
		return "sixteenth-notes"
	case "trash-2":
		return "trash"
	default:
		return slug
	}
}
