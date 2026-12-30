package desktoprelease

import (
	"cmp"
	"context"
	"fmt"
	"path"
	"path/filepath"
	"slices"
)

func (a *Authority) publishAndVerifyInventory(
	ctx context.Context,
	dir, version string,
	withoutWindows bool,
) ([]Artifact, error) {
	local, err := InspectDesktopInventory(ctx, dir, version, withoutWindows)
	if err != nil {
		return nil, errorWithCode(ErrorInventoryIncomplete, err)
	}
	compatibilityArtifact, err := inspectArtifact(filepath.Join(dir, CompatibilityFile))
	if err != nil {
		return nil, errorWithCode(ErrorInventoryIncomplete, err)
	}
	local = append(local, compatibilityArtifact)
	if err := VerifyChecksumsCatalog(ctx, filepath.Join(dir, ChecksumsFile), local); err != nil {
		return nil, errorWithCode(ErrorVerificationFailed, err)
	}
	for _, artifact := range local {
		if err := a.backend.UploadAsset(ctx, version, filepath.Join(dir, artifact.Name), artifact); err != nil {
			return nil, errorWithCode(ErrorVerificationFailed, err)
		}
	}
	return a.verifyArtifacts(ctx, version, local)
}

func (a *Authority) verifyRemoteInventory(ctx context.Context, commit ChannelCommit) ([]Artifact, error) {
	version := commit.Generation.Version
	remote, err := a.backend.ReleaseInventory(ctx, version)
	if err != nil {
		return nil, errorWithCode(ErrorVerificationFailed, err)
	}
	byName := make(map[string]Artifact, len(remote))
	for _, artifact := range remote {
		if artifact.Size <= 0 {
			return nil, errorWithCode(
				ErrorInventoryIncomplete,
				fmt.Errorf("desktop release: release %s has empty artifact %s", version, artifact.Name),
			)
		}
		byName[artifact.Name] = artifact
	}
	_, hasWindows := commit.Files[path.Join(ChannelDirectory, ManifestWindows)]
	required := DesktopArtifactNames(version, !hasWindows)
	// Releases before the Arch Linux package published no pacman file. A new generation already
	// verified its exact local inventory, pacman file included, before its channel commit.
	if pacman := linuxPacmanArtifactName(version); byName[pacman].Name == "" {
		required = slices.DeleteFunc(required, func(name string) bool { return name == pacman })
	}
	required = append(required, CompatibilityFile)
	artifacts := make([]Artifact, 0, len(required))
	for _, name := range required {
		artifact, ok := byName[name]
		if !ok {
			return nil, errorWithCode(
				ErrorInventoryIncomplete,
				fmt.Errorf("desktop release: release %s is missing %s", version, name),
			)
		}
		artifacts = append(artifacts, artifact)
	}
	if err := bindWindowsManifestIntegrity(artifacts, commit, a.backend.Repository()); err != nil {
		return nil, errorWithCode(ErrorVerificationFailed, err)
	}
	return a.verifyArtifacts(ctx, version, artifacts)
}

func (a *Authority) verifyArtifacts(ctx context.Context, version string, artifacts []Artifact) ([]Artifact, error) {
	for _, artifact := range artifacts {
		if err := a.backend.VerifyAsset(ctx, version, artifact); err != nil {
			return nil, errorWithCode(ErrorVerificationFailed, err)
		}
	}
	slices.SortFunc(artifacts, func(a, b Artifact) int {
		return cmp.Compare(a.Name, b.Name)
	})
	return artifacts, nil
}
