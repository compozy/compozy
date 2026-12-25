package worktree

import (
	"context"
	"fmt"
	"slices"
	"strings"
)

// A shallow boundary looks like a root to rev-list but still names parents in the commit object.
func (g moveGit) moveShallowRoots(ctx context.Context, head string) ([]string, error) {
	shallow, err := g.value(ctx, "rev-parse", "--is-shallow-repository")
	if err != nil {
		return nil, fmt.Errorf("read shallow repository status: %w", err)
	}
	if shallow != "true" {
		return nil, nil
	}
	roots, err := g.run(ctx, "rev-list", "--max-parents=0", head, "--")
	if err != nil {
		return nil, fmt.Errorf("list Git history roots: %w", err)
	}
	var boundaries []string
	for oid := range strings.FieldsSeq(roots) {
		raw, err := g.run(ctx, "cat-file", "commit", oid)
		if err != nil {
			return nil, fmt.Errorf("read Git root %s: %w", oid, err)
		}
		header, _, _ := strings.Cut(raw, "\n\n")
		if strings.Contains(header, "\nparent ") {
			boundaries = append(boundaries, oid)
		}
	}
	return boundaries, nil
}

// Only send edges between negotiable commits. Skipping intermediate commits
// keeps the inspection small while retaining every path through a merge.
func (g moveGit) moveHistory(ctx context.Context, head string, candidates []string) (MoveEstimate, error) {
	roots, err := g.moveShallowRoots(ctx, head)
	if err != nil {
		return MoveEstimate{}, fmt.Errorf("identify shallow boundaries: %w", err)
	}
	estimate := MoveEstimate{Head: head, ShallowRoots: roots}
	if len(roots) > 0 {
		candidates = append(slices.Clone(candidates), head)
		candidates = append(candidates, roots...)
		parents, err := g.run(ctx, "rev-list", "--parents", "--topo-order", "--reverse", head, "--")
		if err != nil {
			return MoveEstimate{}, fmt.Errorf("list shallow commit parents: %w", err)
		}
		estimate.ShallowParents = shallowCandidateParents(parents, roots, candidates)
	}
	slices.Sort(candidates)
	estimate.Candidates = slices.Compact(candidates)
	return estimate, nil
}

func shallowCandidateParents(history string, roots, candidates []string) map[string][]string {
	keep := make(map[string]bool, len(candidates))
	for _, id := range candidates {
		keep[id] = true
	}
	nearest := make(map[string][]string)
	for _, id := range roots {
		nearest[id] = []string{id}
	}
	edges := make(map[string][]string)
	for line := range strings.Lines(history) {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		id := fields[0]
		var parents []string
		for _, parent := range fields[1:] {
			parents = append(parents, nearest[parent]...)
		}
		if len(parents) == 0 {
			continue
		}
		slices.Sort(parents)
		nearest[id] = slices.Compact(parents)
		if keep[id] {
			edges[id] = nearest[id]
			nearest[id] = []string{id}
		}
	}
	return edges
}

// CheckHistory requires a shared commit on every path to a truncated root.
func (estimate *MoveEstimate) CheckHistory(known []string) error {
	if len(estimate.ShallowRoots) == 0 || slices.Contains(known, estimate.Head) {
		return nil
	}
	pending := slices.Clone(estimate.ShallowRoots)
	if len(estimate.ShallowParents[estimate.Head]) > 0 {
		pending = []string{estimate.Head}
	}
	covered := make(map[string]bool, len(known))
	for _, id := range known {
		covered[id] = true
	}
	for len(pending) > 0 {
		id := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if covered[id] {
			continue
		}
		if len(estimate.ShallowParents[id]) == 0 {
			return ErrMoveShallowRepository
		}
		covered[id] = true
		pending = append(pending, estimate.ShallowParents[id]...)
	}
	return nil
}

// CheckMoveHistory rechecks HEAD and open Git operations after a pending turn, before stopping any writers.
func (s *Service) CheckMoveHistory(ctx context.Context, wt Worktree, known []string) error {
	git, err := s.moveGit(wt.Path)
	if err != nil {
		return fmt.Errorf("open move source repository: %w", err)
	}
	if err := git.checkMoveOperation(ctx); err != nil {
		return err
	}
	head, err := git.resolveMoveRef(ctx, "HEAD")
	if err != nil {
		return fmt.Errorf("resolve move source HEAD: %w", err)
	}
	return git.checkMoveHistory(ctx, head, known)
}

func (g moveGit) checkMoveHistory(ctx context.Context, head string, known []string) error {
	estimate, err := g.moveHistory(ctx, head, slices.Clone(known))
	if err != nil {
		return fmt.Errorf("inspect negotiated history: %w", err)
	}
	return estimate.CheckHistory(known)
}
