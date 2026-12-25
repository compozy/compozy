package daemon

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/resources"
)

// loopDefinitionProblem is one Loop definition that does not load. The name is the folder name,
// because a Loop has the name of its folder.
type loopDefinitionProblem struct {
	name string
	path string
	err  error
}

// scanLoopResourceDir returns the valid Loops and one problem for each invalid definition. An
// unreadable root is an error, because its Loops are then unknown.
func scanLoopResourceDir(
	ctx context.Context,
	root string,
	source looppkg.Source,
) ([]looppkg.ResourceSpec, []loopDefinitionProblem, error) {
	files, problems, err := findLoopDefinitionFiles(ctx, root)
	if err != nil {
		return nil, nil, err
	}
	specs := make([]looppkg.ResourceSpec, 0, len(files))
	for _, file := range files {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		name := filepath.Base(filepath.Dir(file))
		spec, _, err := looppkg.ParseResourceFile(file, looppkg.ResourceParseOptions{
			Source: source,
		})
		if err == nil && name != spec.Name {
			err = fmt.Errorf("loop file %q defines name %q", file, spec.Name)
		}
		if err != nil {
			problems = append(problems, loopDefinitionProblem{name: name, path: file, err: err})
			continue
		}
		specs = append(specs, spec)
	}
	return specs, problems, nil
}

func findLoopDefinitionFiles(ctx context.Context, root string) ([]string, []loopDefinitionProblem, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	if strings.TrimSpace(root) == "" {
		return nil, nil, nil
	}
	info, err := os.Stat(root)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil, nil
		}
		return nil, nil, err
	}
	if !info.IsDir() {
		return nil, nil, fmt.Errorf("loop resource root %q is not a directory", root)
	}
	files := make([]string, 0)
	var problems []loopDefinitionProblem
	if err := filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if walkErr != nil {
			if path == root {
				return walkErr
			}
			if !errors.Is(walkErr, os.ErrNotExist) {
				problems = append(problems, loopDefinitionProblem{name: filepath.Base(path), path: path, err: walkErr})
			}
			return nil
		}
		if entry.IsDir() {
			return nil
		}
		if looppkg.IsDefinitionFileName(entry.Name()) {
			files = append(files, path)
		}
		return nil
	}); err != nil {
		return nil, nil, err
	}
	slices.Sort(files)
	return files, problems, nil
}

func appendLoopResources(
	desired *[]loopPublicationInput,
	scope resources.ResourceScope,
	sourceKey string,
	specs []looppkg.ResourceSpec,
) {
	if desired == nil {
		return
	}
	for _, spec := range specs {
		*desired = append(*desired, loopPublicationInput{
			sourceKey: sourceKey + "/" + strings.TrimSpace(spec.Name),
			scope:     scope,
			spec:      looppkg.CloneResourceSpec(spec),
		})
	}
}

func loopSourceForDiscoveryRoot(source compozyconfig.WorkspaceDiscoverySource) looppkg.Source {
	switch source {
	case compozyconfig.WorkspaceDiscoverySourceWorkspace:
		return looppkg.SourceWorkspace
	case compozyconfig.WorkspaceDiscoverySourceAdditional:
		return looppkg.SourceAdditional
	default:
		return looppkg.SourceUser
	}
}

func validateAndEncodeLoop(
	ctx context.Context,
	codec resources.KindCodec[looppkg.ResourceSpec],
	scope resources.ResourceScope,
	spec looppkg.ResourceSpec,
) (looppkg.ResourceSpec, []byte, error) {
	encoded, err := codec.Encode(spec)
	if err != nil {
		return looppkg.ResourceSpec{}, nil, err
	}
	validated, err := codec.DecodeAndValidate(ctx, scope.Normalize(), encoded)
	if err != nil {
		return looppkg.ResourceSpec{}, nil, err
	}
	canonical, err := codec.Encode(validated)
	if err != nil {
		return looppkg.ResourceSpec{}, nil, err
	}
	return validated, canonical, nil
}
