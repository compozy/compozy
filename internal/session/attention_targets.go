package session

import (
	"context"
	"errors"

	"github.com/compozy/compozy/internal/store"
)

type attentionTargetsReader interface {
	AttentionTargets(context.Context, string, string, string, []string) ([]store.AttentionTarget, error)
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
	cutoff := supervisionOccurrence.Load()
	rows, err := reader.AttentionTargets(ctx, profile, workspace, root, ids)
	if errors.Is(err, store.ErrSessionNotFound) {
		return nil, ErrSessionNotFound
	}
	for i := range rows {
		rows[i].SupervisionCutoff = cutoff
	}
	return rows, err
}
