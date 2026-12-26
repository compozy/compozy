package registry

import (
	"strings"

	"github.com/compozy/compozy/internal/diagnostics"
)

// AssetSelectionError exposes only bounded archive names to callers of a failed update.
type AssetSelectionError struct {
	archives []string
}

// NewAssetSelectionError limits untrusted names before they reach a diagnostic or a terminal.
func NewAssetSelectionError(names []string) *AssetSelectionError {
	archives := make([]string, 0, min(len(names), 8))
	for _, name := range names[:min(len(names), 8)] {
		safe := strings.Map(func(r rune) rune {
			if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("._-+", r) {
				return r
			}
			return '_'
		}, diagnostics.RedactAndBound(name, 96))
		archives = append(archives, safe)
	}
	return &AssetSelectionError{archives: archives}
}

func (e *AssetSelectionError) Error() string {
	if len(e.archives) == 0 {
		return "This release has no .tar.gz assets. Use --version to select another release."
	}
	return "Multiple .tar.gz assets match. Repeat the original command for this package only. " +
		"Add --asset <archive>. Choose from " + strings.Join(e.archives, ", ")
}
