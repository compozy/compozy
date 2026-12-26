package cli

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	extensionpkg "github.com/compozy/compozy/internal/extension"
	"github.com/compozy/compozy/internal/extensioninput"
)

func prepareExtensionInstall(path string) (preparedExtensionInstall, error) {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return preparedExtensionInstall{}, cliErrorf("extension: install path is required")
	}

	absPath, err := filepath.Abs(trimmed)
	if err != nil {
		return preparedExtensionInstall{}, wrapCLIError("extension: resolve install path %q", err, path)
	}

	info, err := os.Stat(absPath)
	if err != nil {
		return preparedExtensionInstall{}, wrapCLIError("extension: stat install path %q", err, absPath)
	}
	if !info.IsDir() {
		return preparedExtensionInstall{}, cliErrorf("extension: install path %q must be a directory", absPath)
	}

	manifest, err := extensionpkg.LoadManifest(absPath)
	if err != nil {
		if decodeErr, ok := errors.AsType[*extensionpkg.ManifestDecodeError](err); ok {
			return preparedExtensionInstall{}, localExtensionManifestDecodeError{decodeErr}
		}
		return preparedExtensionInstall{}, err
	}
	checksum, err := extensionpkg.ComputeDirectoryChecksum(absPath)
	if err != nil {
		return preparedExtensionInstall{}, err
	}

	return preparedExtensionInstall{
		Path:     absPath,
		Manifest: manifest,
		Checksum: checksum,
	}, nil
}

func installPreparedExtension(
	homePaths compozyconfig.HomePaths,
	registry extensionpkg.LifecycleRegistry,
	prepared preparedExtensionInstall,
	installedAt time.Time,
	allowUnverified bool,
	replace bool,
) error {
	if registry == nil {
		return cliErrorf("extension: registry is required")
	}
	if prepared.Manifest == nil {
		return cliErrorf("extension: manifest is required")
	}
	if !allowUnverified {
		return extensionpkg.NewExtensionChecksumUnverifiedError(prepared.Manifest.Name, prepared.Path)
	}
	opts := []extensionpkg.InstallOption{
		extensionpkg.WithInstallProvenance(extensionpkg.LocalPathProvenance(
			prepared.Manifest,
			prepared.Path,
			prepared.Checksum,
			installedAt,
			allowUnverified,
		)),
	}
	if replace {
		opts = append(opts, extensionpkg.WithInstallReplaceExisting())
	}
	return extensionpkg.InstallLocalManaged(
		homePaths,
		registry,
		prepared.Manifest,
		prepared.Path,
		prepared.Checksum,
		opts...,
	)
}

func (registry localExtensionRegistry) localExtensionRecord(
	ctx context.Context,
	info *extensionpkg.ExtensionInfo,
	now func() time.Time,
	getenv func(string) string,
	profile extensionpkg.ProfileLens,
) (ExtensionRecord, error) {
	ext := &extensionpkg.Extension{
		Info: *info,
		Status: extensionpkg.ExtensionStatus{
			Name:    info.Name,
			Version: info.Version,
			Source:  info.Source,
			Enabled: info.Enabled,
		},
	}
	var daemonEnv []string
	if manifest, err := extensionpkg.LoadManifest(filepath.Dir(info.ManifestPath)); err == nil {
		ext.Manifest = manifest
		if len(manifest.RequiresEnv) > 0 {
			state, err := registry.localInputState(ctx, info.Name, profile.ID)
			if err != nil {
				return ExtensionRecord{}, err
			}
			readiness := extensionpkg.InputReadiness(manifest, state, getenv)
			// Vault bindings take precedence over the shell. Only the daemon can validate their values.
			bound := func(name string) bool { return state.BoundEnv[name] }
			ext.Status.MissingEnv = slices.DeleteFunc(readiness.MissingEnv, bound)
			ext.Status.MissingEnvChecked = true
			daemonEnv = slices.DeleteFunc(readiness.DaemonEnvNames(manifest), bound)
		}
	}
	payload := extensionpkg.DescribeExtensionForProfile(ext, false, now(), profile.Name)
	payload.DaemonEnv = daemonEnv
	contents, err := extensionpkg.InspectPackageContents(ctx, ext, payload.Profile)
	if err != nil {
		return ExtensionRecord{}, err
	}
	payload.Contents = contents
	return payload, nil
}

// Offline reads have no workspace. Typed inputs belong to the exact profile.
// Only bare requires_env bindings can come from the user layer.
func (registry localExtensionRegistry) localInputState(
	ctx context.Context, name, profileID string,
) (extensionpkg.InputState, error) {
	rows, err := registry.db.ExtensionInputs.List(ctx, extensioninput.Instance{Extension: name, ProfileID: profileID})
	if err != nil {
		return extensionpkg.InputState{}, err
	}
	bindings, err := registry.db.ResolveEnvBindings(ctx, name, profileID, "")
	if err != nil {
		return extensionpkg.InputState{}, err
	}
	state := extensionpkg.InputState{
		Values:   make(map[string]extensionpkg.InputValueRecord, len(rows)),
		BoundEnv: make(map[string]bool, len(bindings)),
	}
	for id, row := range rows {
		state.Values[id] = extensionpkg.InputValueRecord{Type: row.Type, Value: row.Value, Active: row.Active}
	}
	for _, binding := range bindings {
		if binding.MCPServer == "" && !binding.Inactive && (binding.InputID == "" || binding.ProfileID == profileID) {
			state.BoundEnv[binding.EnvName] = true
		}
	}
	return state, nil
}
