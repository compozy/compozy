package worktree

import (
	"context"
	"slices"
	"strings"
)

// A shallow boundary looks like a root to rev-list but still names parents in the commit object.
func (g moveGit) moveShallowRoots(ctx context.Context, head string) ([]string, error) {
	shallow, err := g.value(ctx, "rev-parse", "--is-shallow-repository")
	if err != nil || shallow != "true" {
		return nil, err
	}
	roots, err := g.run(ctx, "rev-list", "--max-parents=0", head, "--")
	if err != nil {
		return nil, err
	}
	var boundaries []string
	for _, oid := range strings.Fields(roots) {
		raw, err := g.run(ctx, "cat-file", "commit", oid)
		if err != nil {
			return nil, err
		}
		header, _, _ := strings.Cut(raw, "\n\n")
		if strings.Contains(header, "\nparent ") {
			boundaries = append(boundaries, oid)
		}
	}
	return boundaries, nil
}

// A bundle cannot reconstruct missing parents. Exclude the shared tip or every truncated root.
func (estimate *MoveEstimate) CheckHistory(known []string) error {
	if len(estimate.ShallowRoots) == 0 || slices.Contains(known, estimate.Head) {
		return nil
	}
	for _, root := range estimate.ShallowRoots {
		if !slices.Contains(known, root) {
			return ErrMoveShallowRepository
		}
	}
	return nil
}
