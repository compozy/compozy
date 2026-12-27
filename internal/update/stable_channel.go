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

func (m *Manager) usesStableGeneration() bool {
	return m.appleTeamBridge != "" && m.releaseTrack == releaseTrackStable
}

func (m *Manager) needsMacBridge(app *AppTrackState) (bool, error) {
	if app == nil || m.runtimeOS != runtimeOSDarwin || !m.usesStableGeneration() {
		return false, nil
	}
	order, err := compareVersions(app.CurrentVersion, m.appleTeamBridge)
	return order < 0, err
}

// bridgePromoted reports that the channel reached the bridge. A public release is not an offer before its promotion.
func (m *Manager) bridgePromoted(promoted *Release) (bool, error) {
	order, err := compareVersions(promoted.Version, m.appleTeamBridge)
	return order >= 0, err
}

// lookupOffer returns the promoted release, or the bridge that an older Mac app must install first.
func (m *Manager) lookupOffer(ctx context.Context, opts CheckOptions, bridge bool) (releaseLookup, error) {
	channel, err := m.lookupRelease(ctx, opts, false)
	if err != nil || !bridge || channel.latest == nil || (channel.refreshErr != nil && !opts.AllowCachedOnFailure) {
		return channel, err
	}
	promoted, err := m.bridgePromoted(channel.latest)
	if err != nil {
		return releaseLookup{}, err
	}
	if !promoted || channel.latest.Version == "v"+m.appleTeamBridge {
		return channel, nil
	}
	offer, err := m.lookupRelease(ctx, opts, true)
	if err == nil && offer.refreshErr == nil {
		offer.refreshErr = channel.refreshErr
	}
	return offer, err
}

// A pre-bridge daemon must never read a later generation from the shared home.
func (m *Manager) releaseSource(bridge bool) (string, releaseFetcher, *refreshAttempt) {
	cache := m.cachePath()
	if !m.usesStableGeneration() {
		return cache, m.fetchLatestRelease, &m.channelAttempt
	}
	if bridge {
		return cache + ".bridge", func(ctx context.Context) (*Release, error) {
			return m.ResolveReleaseByTag(ctx, "v"+m.appleTeamBridge)
		}, &m.bridgeAttempt
	}
	return cache + ".channel", m.fetchStableGeneration, &m.channelAttempt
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
