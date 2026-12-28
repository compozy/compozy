package session

import (
	"context"

	"github.com/compozy/compozy/internal/store"
)

type attentionTargetsReader interface {
	AttentionTargets(context.Context, string, string, []string) ([]store.AttentionTarget, error)
}

// AttentionTargets includes folded members and delegated children regardless of their display filters.
func (m *Manager) AttentionTargets(
	ctx context.Context,
	profile, workspace, root string,
	ids []string,
) ([]store.AttentionTarget, error) {
	reader, ok := m.sessionCatalog.(attentionTargetsReader)
	if !ok {
		return nil, ErrAttentionSeenUnavailable
	}
	rows, err := reader.AttentionTargets(ctx, profile, workspace, ids)
	if err != nil || root == "" {
		return rows, err
	}
	children := make(map[string][]store.AttentionTarget)
	var family []store.AttentionTarget
	for _, r := range rows {
		if r.ID == root {
			family = append(family, r)
		}
		children[r.ParentID] = append(children[r.ParentID], r)
	}
	if len(family) == 0 {
		return nil, ErrSessionNotFound
	}
	seen := map[string]bool{root: true}
	for i := 0; i < len(family); i++ {
		for _, child := range children[family[i].ID] {
			if !seen[child.ID] && child.WorkspaceID == family[0].WorkspaceID {
				seen[child.ID] = true
				family = append(family, child)
			}
		}
	}
	return family, nil
}
