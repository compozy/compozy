package providerenv

import (
	"context"
	"path/filepath"

	compozyconfig "github.com/compozy/compozy/internal/config"
)

// IsolatedGeminiSourceHome restricts policy imports to the managed provider directory.
func IsolatedGeminiSourceHome(ctx context.Context, paths compozyconfig.HomePaths, providerName string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	_, home, err := isolatedProviderHome(paths, providerName)
	if err != nil {
		return "", err
	}
	if err := validatePrivateDirUnder(paths.HomeDir, filepath.Join(home, ".gemini")); err != nil {
		return "", err
	}
	return home, nil
}

// PrepareGeminiVertexHome creates persistent provider state without following managed-directory symlinks.
func PrepareGeminiVertexHome(ctx context.Context, paths compozyconfig.HomePaths, identity string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	_, home, err := isolatedProviderHome(paths, "gemini-vertex-"+identity)
	if err != nil {
		return "", err
	}
	if err := ensurePrivateDirUnder(paths.HomeDir, filepath.Join(home, ".gemini")); err != nil {
		return "", err
	}
	return home, nil
}
