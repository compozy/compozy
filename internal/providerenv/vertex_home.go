package providerenv

import (
	"path/filepath"

	compozyconfig "github.com/compozy/compozy/internal/config"
)

// PrepareGeminiVertexHome creates persistent provider state without following managed-directory symlinks.
func PrepareGeminiVertexHome(paths compozyconfig.HomePaths, identity string) (string, error) {
	_, home, err := isolatedProviderHome(paths, "gemini-vertex-"+identity)
	if err != nil {
		return "", err
	}
	if err := ensurePrivateDirUnder(paths.HomeDir, filepath.Join(home, ".gemini")); err != nil {
		return "", err
	}
	return home, nil
}
