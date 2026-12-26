package cli

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	extensionpkg "github.com/compozy/compozy/internal/extension"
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
	registry localExtensionRegistry,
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

func localExtensionRecord(
	ctx context.Context,
	info *extensionpkg.ExtensionInfo,
	now func() time.Time,
	getenv func(string) string,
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
	var readiness extensionpkg.Readiness
	if manifest, err := extensionpkg.LoadManifest(filepath.Dir(info.ManifestPath)); err == nil {
		ext.Manifest = manifest
		readiness = extensionpkg.InputReadiness(manifest, extensionpkg.InputState{}, getenv)
		ext.Status.MissingEnv = readiness.MissingEnv
		ext.Status.MissingEnvChecked = len(manifest.RequiresEnv) > 0
	}
	payload := extensionpkg.DescribeExtension(ext, false, now())
	payload.DaemonEnv = readiness.DaemonEnvNames(ext.Manifest)
	contents, err := extensionpkg.InspectPackageContents(ctx, ext, payload.Profile)
	if err != nil {
		return ExtensionRecord{}, err
	}
	payload.Contents = contents
	return payload, nil
}
