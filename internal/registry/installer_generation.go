package registry

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/fileutil"
)

// A source repository may include one built extension. Open both levels relative
// to the extraction directory so the normal no-follow move still owns publication.
func installedGeneration(
	ctx context.Context,
	root *fileutil.Directory,
) (result *installedPackage, manifest string, err error) {
	dist, err := root.OpenDirectory("dist")
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, fileutil.ErrNotDirectory) {
		return nil, "", nil
	}
	if err != nil {
		return nil, "", mapExtractionAccessError(err)
	}
	defer func() {
		if result == nil {
			err = errors.Join(err, dist.Close())
		}
	}()
	names, err := dist.ReadDir()
	if err != nil {
		return nil, "", fmt.Errorf("registry: read dist: %w", err)
	}
	slices.Sort(names)
	var candidates []string
	for _, name := range names {
		if err := ctx.Err(); err != nil {
			return nil, "", err
		}
		if !strings.HasPrefix(name, "gen-") || name == "gen-" {
			continue
		}
		dir, openErr := dist.OpenDirectory(name)
		if errors.Is(openErr, fileutil.ErrNotDirectory) {
			continue
		}
		if openErr != nil {
			return nil, "", mapExtractionAccessError(openErr)
		}
		found, findErr := extensionManifestAtRoot(ctx, dir)
		if err := errors.Join(findErr, dir.Close()); err != nil {
			return nil, "", err
		}
		if found != "" {
			manifest = found
			candidates = append(candidates, name)
		}
	}
	switch len(candidates) {
	case 0:
		return nil, "", nil
	case 1:
		dir, openErr := dist.OpenDirectory(candidates[0])
		if openErr != nil {
			return nil, "", mapExtractionAccessError(openErr)
		}
		validated, validateErr := manifestNameAtRoot(ctx, dir)
		if validateErr == nil && validated != manifest {
			validateErr = errInstallMissingManifest
		}
		if validateErr != nil {
			return nil, "", errors.Join(validateErr, dir.Close())
		}
		return &installedPackage{parent: dist, name: candidates[0], directory: dir, closeParent: true}, validated, nil
	default:
		return nil, "", fmt.Errorf(
			"registry: include only one generation in dist. Found %s",
			strings.Join(candidates, ", "),
		)
	}
}

func extensionManifestAtRoot(ctx context.Context, root *fileutil.Directory) (string, error) {
	for _, name := range []string{installerExtensionManifestName, installerExtensionJSONManifestName} {
		found, err := manifestFileExists(ctx, root, name)
		if err != nil {
			return "", fmt.Errorf("registry: inspect manifest %q: %w", name, err)
		}
		if found {
			return name, nil
		}
	}
	return "", nil
}
