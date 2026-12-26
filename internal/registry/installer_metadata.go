package registry

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/compozy/compozy/internal/extension/agentplugin"
	"github.com/compozy/compozy/internal/fileutil"
	"github.com/compozy/compozy/internal/frontmatter"
	yaml "gopkg.in/yaml.v3"
)

type installedPackage struct {
	parent      *fileutil.Directory
	name        string
	directory   *fileutil.Directory
	closeParent bool
}

func (p *installedPackage) Close() error {
	if p == nil || p.directory == nil {
		return nil
	}
	if err := p.directory.Close(); err != nil {
		return fmt.Errorf("registry: close installed package directory: %w", err)
	}
	return nil
}

func (p *installedPackage) CloseParent() error {
	if p == nil || !p.closeParent || p.parent == nil {
		return nil
	}
	p.closeParent = false
	if err := p.parent.Close(); err != nil {
		return fmt.Errorf("registry: close installed package parent directory: %w", err)
	}
	return nil
}

func (p *installedPackage) CloseAll() error {
	return errors.Join(p.Close(), p.CloseParent())
}

func loadInstalledPackageMetadata(
	ctx context.Context,
	rootParent *fileutil.Directory,
	rootName string,
	root *fileutil.Directory,
	manifestlessPluginName string,
) (*installedPackage, installedPackageMetadata, error) {
	if err := ctx.Err(); err != nil {
		return nil, installedPackageMetadata{}, err
	}
	_, manifestName, installed, err := locateInstallManifestRoot(
		ctx,
		rootParent,
		rootName,
		root,
		manifestlessPluginName != "",
	)
	if err != nil {
		return nil, installedPackageMetadata{}, err
	}
	if manifestName == "" {
		if err := agentplugin.ValidateName(manifestlessPluginName); err != nil {
			return nil, installedPackageMetadata{}, errors.Join(err, installed.CloseAll())
		}
		return installed, installedPackageMetadata{name: manifestlessPluginName}, nil
	}
	metadata, err := readInstalledPackageMetadata(ctx, installed.directory, manifestName)
	if err != nil {
		closeErr := installed.CloseAll()
		return nil, installedPackageMetadata{}, errors.Join(err, closeErr)
	}
	metadata.manifestPath = manifestName
	return installed, metadata, nil
}

func readInstalledPackageMetadata(
	ctx context.Context,
	root *fileutil.Directory,
	name string,
) (installedPackageMetadata, error) {
	if err := ctx.Err(); err != nil {
		return installedPackageMetadata{}, err
	}
	metadata, err := parseInstalledPackageMetadata(root, name)
	if err != nil {
		return installedPackageMetadata{}, err
	}
	if strings.TrimSpace(metadata.name) == "" {
		if filepath.Base(name) == installerAgentPluginManifestName {
			return installedPackageMetadata{}, invalidAgentPluginManifest(name, "name", "missing name")
		}
		return installedPackageMetadata{}, fmt.Errorf("registry: manifest %q is missing name", name)
	}
	return metadata, nil
}

func findInstallManifest(
	ctx context.Context, root *fileutil.Directory, allowManifestlessPlugin bool,
) (string, bool, error) {
	name, err := manifestNameAtRoot(root)
	if err != nil || name != "" || !allowManifestlessPlugin {
		return name, name != "", err
	}
	found, err := hasManifestlessPluginComponents(ctx, root)
	return "", found, err
}

func locateInstallManifestRoot(
	ctx context.Context,
	rootParent *fileutil.Directory,
	rootName string,
	root *fileutil.Directory,
	allowManifestlessPlugin bool,
) (_ *fileutil.Directory, _ string, packageRoot *installedPackage, err error) {
	if rootParent == nil || root == nil {
		return nil, "", nil, ErrArchiveRootRequired
	}
	currentParent := rootParent
	currentName := rootName
	current := root
	closeCurrentOnError := false
	descended := false
	defer func() {
		err = closeInstallManifestSearchOnError(err, rootParent, currentParent, current, closeCurrentOnError)
	}()

	for {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, "", nil, ctxErr
		}
		manifestName, found, findErr := findInstallManifest(ctx, current, allowManifestlessPlugin)
		if findErr != nil {
			return nil, "", nil, findErr
		}
		if found {
			return currentParent, manifestName, &installedPackage{
				parent:      currentParent,
				name:        currentName,
				directory:   current,
				closeParent: currentParent != rootParent,
			}, nil
		}

		generation, manifest, genErr := installedGeneration(ctx, current)
		if genErr != nil {
			return nil, "", nil, genErr
		}
		if generation != nil {
			if closeCurrentOnError {
				closeCurrentOnError = false
				if closeErr := current.Close(); closeErr != nil {
					return nil, "", nil, errors.Join(closeErr, generation.CloseAll())
				}
			}
			if currentParent != rootParent {
				parent := currentParent
				currentParent = rootParent
				if closeErr := parent.Close(); closeErr != nil {
					return nil, "", nil, errors.Join(closeErr, generation.CloseAll())
				}
			}
			return generation.parent, manifest, generation, nil
		}

		nextName, descend, descendErr := singleExtractionDirectory(current)
		if descendErr != nil {
			return nil, "", nil, descendErr
		}
		if !descend || descended {
			return nil, "", nil, fmt.Errorf("%w: %q", errInstallMissingManifest, currentName)
		}

		next, openErr := current.OpenDirectory(nextName)
		if openErr != nil {
			return nil, "", nil, fmt.Errorf(
				"registry: open extracted directory %q: %w",
				nextName,
				mapExtractionAccessError(openErr),
			)
		}
		if closeCurrentOnError {
			if closeErr := currentParent.Close(); closeErr != nil {
				if nextCloseErr := next.Close(); nextCloseErr != nil {
					return nil, "", nil, errors.Join(
						fmt.Errorf("registry: close superseded extraction parent: %w", closeErr),
						fmt.Errorf("registry: close extracted child after parent failure: %w", nextCloseErr),
					)
				}
				return nil, "", nil, fmt.Errorf("registry: close superseded extraction parent: %w", closeErr)
			}
		}
		currentParent = current
		currentName = nextName
		current = next
		closeCurrentOnError = true
		descended = true
	}
}

func closeInstallManifestSearchOnError(
	cause error,
	rootParent *fileutil.Directory,
	currentParent *fileutil.Directory,
	current *fileutil.Directory,
	closeCurrent bool,
) error {
	if cause == nil {
		return nil
	}
	if closeCurrent {
		if err := current.Close(); err != nil {
			cause = errors.Join(cause, fmt.Errorf("registry: close manifest search directory: %w", err))
		}
	}
	if currentParent != rootParent {
		if err := currentParent.Close(); err != nil {
			cause = errors.Join(cause, fmt.Errorf("registry: close manifest search parent: %w", err))
		}
	}
	return cause
}

func manifestNameAtRoot(root *fileutil.Directory) (string, error) {
	extensionName, err := extensionManifestAtRoot(root)
	if err != nil {
		return "", err
	}
	hasSkillManifest, err := manifestFileExists(root, installerSkillManifestName)
	if err != nil {
		return "", fmt.Errorf("registry: inspect manifest %q: %w", installerSkillManifestName, err)
	}
	hasAgentPluginManifest, err := manifestFileExists(root, installerAgentPluginManifestName)
	if err != nil {
		return "", fmt.Errorf("registry: inspect manifest %q: %w", installerAgentPluginManifestName, err)
	}
	switch {
	case extensionName != "" && hasSkillManifest:
		return "", fmt.Errorf(
			"registry: archive root contains both %s and %s",
			extensionName,
			installerSkillManifestName,
		)
	case extensionName != "":
		return extensionName, nil
	case hasSkillManifest:
		return installerSkillManifestName, nil
	case hasAgentPluginManifest:
		content, readErr := readExtractionFile(root, installerAgentPluginManifestName)
		if readErr != nil {
			return "", fmt.Errorf("registry: read manifest %q: %w", installerAgentPluginManifestName, readErr)
		}
		status, declared := agentplugin.ClassifyManifestContent(content)
		switch status {
		case agentplugin.SchemaSupported:
			return installerAgentPluginManifestName, nil
		case agentplugin.SchemaUnsupportedVersion:
			return "", &agentplugin.SchemaUnsupportedError{Path: installerAgentPluginManifestName, Declared: declared}
		default:
			if err := validateInstallerClientSchema(content, installerAgentPluginManifestName); err != nil {
				return "", err
			}
			return installerAgentPluginManifestName, nil
		}
	default:
		return clientManifestNameAtRoot(root)
	}
}

func singleExtractionDirectory(root *fileutil.Directory) (string, bool, error) {
	names, err := root.ReadDir()
	if err != nil {
		return "", false, fmt.Errorf("registry: read extracted root: %w", err)
	}
	directoryName := ""
	fileCount := 0
	for _, name := range names {
		directory, openErr := root.OpenDirectory(name)
		if openErr == nil {
			if closeErr := directory.Close(); closeErr != nil {
				return "", false, fmt.Errorf("registry: close extracted directory %q: %w", name, closeErr)
			}
			directoryName = name
			continue
		}
		if !errors.Is(openErr, fileutil.ErrNotDirectory) {
			return "", false, fmt.Errorf(
				"registry: inspect extracted entry %q: %w",
				name,
				mapExtractionAccessError(openErr),
			)
		}
		file, fileErr := root.OpenRegularFile(name)
		if fileErr != nil {
			return "", false, fmt.Errorf(
				"registry: inspect extracted file %q: %w",
				name,
				mapExtractionAccessError(fileErr),
			)
		}
		if closeErr := file.Close(); closeErr != nil {
			return "", false, fmt.Errorf("registry: close extracted file %q: %w", name, closeErr)
		}
		fileCount++
	}
	return directoryName, directoryName != "" && fileCount == 0 && len(names) == 1, nil
}

func parseInstalledPackageMetadata(root *fileutil.Directory, manifestName string) (installedPackageMetadata, error) {
	content, err := readInstalledManifest(root, manifestName)
	if err != nil {
		return installedPackageMetadata{}, fmt.Errorf("registry: read manifest %q: %w", manifestName, err)
	}
	switch filepath.Base(manifestName) {
	case installerSkillManifestName:
		var meta skillManifestHeader
		parts, err := frontmatter.Split(content)
		if err != nil {
			return installedPackageMetadata{}, fmt.Errorf("registry: parse skill manifest %q: %w", manifestName, err)
		}
		if err := yaml.Unmarshal(parts.Metadata, &meta); err != nil {
			return installedPackageMetadata{}, fmt.Errorf("registry: decode skill manifest %q: %w", manifestName, err)
		}
		return installedPackageMetadata{
			name: strings.TrimSpace(meta.Name), version: strings.TrimSpace(meta.Version), verifyContent: parts.Body,
		}, nil
	case installerExtensionManifestName, installerExtensionJSONManifestName:
		var meta extensionManifestHeader
		if manifestName == installerExtensionJSONManifestName {
			err = json.Unmarshal(content, &meta)
		} else {
			_, err = toml.Decode(string(content), &meta)
		}
		if err != nil {
			return installedPackageMetadata{}, fmt.Errorf(
				"registry: decode extension manifest %q: %w",
				manifestName,
				err,
			)
		}
		return installedPackageMetadata{
			name:    firstNonEmpty(meta.Name, meta.Extension.Name),
			version: firstNonEmpty(meta.Version, meta.Extension.Version), verifyContent: string(content),
		}, nil
	case installerAgentPluginManifestName:
		var meta agentPluginManifestHeader
		if err := json.Unmarshal(content, &meta); err != nil {
			manifestErr := invalidAgentPluginManifest(manifestName, "$", err.Error())
			manifestErr.Cause = err
			return installedPackageMetadata{}, manifestErr
		}
		return installedPackageMetadata{
			name: strings.TrimSpace(
				meta.Name,
			),
			version:       strings.TrimSpace(meta.Version),
			verifyContent: string(content),
		}, nil
	default:
		return installedPackageMetadata{}, fmt.Errorf("registry: unsupported manifest %q", manifestName)
	}
}

func readExtractionFile(root *fileutil.Directory, name string) (content []byte, err error) {
	file, err := root.OpenRegularFile(name)
	if err != nil {
		return nil, mapExtractionAccessError(err)
	}
	defer func() {
		if closeErr := file.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("registry: close extraction file %q: %w", name, closeErr))
		}
	}()
	content, err = io.ReadAll(file)
	if err != nil {
		return nil, fmt.Errorf("registry: read extraction file %q: %w", name, err)
	}
	return content, nil
}

func verifyInstallerContent(content string) error {
	trimmed := strings.TrimSpace(content)
	if trimmed == "" {
		return nil
	}
	messages := make([]string, 0, len(installerVerificationRules))
	seen := make(map[string]struct{}, len(installerVerificationRules))
	for _, rule := range installerVerificationRules {
		if !rule.regex.MatchString(trimmed) {
			continue
		}
		if _, ok := seen[rule.key]; ok {
			continue
		}
		seen[rule.key] = struct{}{}
		messages = append(messages, rule.message)
	}
	if len(messages) == 0 {
		return nil
	}
	return fmt.Errorf("%w: %s", errVerificationBlocked, strings.Join(messages, "; "))
}

func manifestFileExists(root *fileutil.Directory, name string) (bool, error) {
	file, err := root.OpenRegularFile(name)
	switch {
	case err == nil:
		if closeErr := file.Close(); closeErr != nil {
			return false, fmt.Errorf("close manifest %q: %w", name, closeErr)
		}
		return true, nil
	case errors.Is(err, io.EOF):
		return false, nil
	case errors.Is(err, fileutil.ErrNotDirectory):
		return false, fmt.Errorf("manifest %q must be a regular file", name)
	case errors.Is(err, fileutil.ErrDirectory), errors.Is(err, fileutil.ErrNotRegular):
		return false, fmt.Errorf("manifest %q must be a regular file", name)
	case errors.Is(err, fileutil.ErrSymlink):
		return false, mapExtractionAccessError(err)
	case errors.Is(err, os.ErrNotExist):
		return false, nil
	default:
		return false, mapExtractionAccessError(err)
	}
}
