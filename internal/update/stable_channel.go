package update

import (
	"context"
	"fmt"

	"github.com/compozy/compozy/internal/desktoprelease"
)

// The release builds stamp the first version that accepts both Apple teams.
var appleTeamBridge string

const stableGenerationURL = "https://api.github.com/repos/" + githubRepositorySlug +
	"/contents/desktop/generation.json?ref=channel-stable"

type releaseFetcher func(context.Context) (*Release, error)

// Older daemons use GitHub Latest even when the desktop feed points elsewhere.
func (m *Manager) releaseSource(installMethod string) (string, releaseFetcher, error) {
	cache := m.cachePath()
	if m.appleTeamBridge == "" || m.releaseTrack != releaseTrackStable {
		return cache, m.fetchLatestRelease, nil
	}
	if m.runtimeOS == runtimeOSDarwin {
		app, err := m.readAppTrack(nil, "")
		if err != nil {
			return "", nil, err
		}
		needsBridge := app == nil && installMethod == string(InstallMethodDesktopApp)
		if app != nil {
			order, err := compareVersions(app.CurrentVersion, m.appleTeamBridge)
			if err != nil {
				return "", nil, err
			}
			needsBridge = order < 0
		}
		if needsBridge {
			return cache + ".bridge", func(ctx context.Context) (*Release, error) {
				return m.ResolveReleaseByTag(ctx, "v"+m.appleTeamBridge)
			}, nil
		}
	}

	// A pre-bridge daemon must never read a later generation from the shared home.
	return cache + ".channel", m.fetchStableGeneration, nil
}

func (m *Manager) fetchStableGeneration(ctx context.Context) (*Release, error) {
	var file struct {
		Content  []byte `json:"content"`
		Encoding string `json:"encoding"`
	}
	if err := m.fetchGitHubJSON(ctx, stableGenerationURL, &file); err != nil {
		return nil, err
	}
	if file.Encoding != "base64" {
		return nil, fmt.Errorf("update: unsupported channel encoding %q", file.Encoding)
	}
	generation, err := desktoprelease.DecodeGeneration(file.Content)
	if err != nil {
		return nil, fmt.Errorf("update: read stable generation: %w", err)
	}
	if isPrereleaseVersion(generation.Version) {
		return nil, fmt.Errorf("update: stable generation names a prerelease %q", generation.Version)
	}
	return m.ResolveReleaseByTag(ctx, "v"+generation.Version)
}
