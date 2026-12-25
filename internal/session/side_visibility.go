package session

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/store"
)

type sideFamilyReader interface {
	SessionSideAncestry(context.Context, string, string, string) (*store.SessionLineage, error)
}

func (m *Manager) sideFamilyMember(
	ctx context.Context, sessionID, workspaceID, profileID string, lineage *store.SessionLineage,
) bool {
	hidden, err := m.sideFamilyMembership(ctx, sessionID, workspaceID, profileID, lineage)
	return err == nil && hidden
}

// sideFamilyMembership uses durable ancestry when a parent's metadata is missing.
func (m *Manager) sideFamilyMembership(
	ctx context.Context, sessionID, workspaceID, profileID string, lineage *store.SessionLineage,
) (bool, error) {
	return m.sideFamilyMembershipIn(ctx, sessionID, workspaceID, profileID, lineage, nil)
}

// Each workspace detail request owns its index. Durable fallback reads are also profile-scoped.
type sideFamilyKey struct {
	profileID string
	sessionID string
}

type sideFamilyEntry struct {
	lineage    *store.SessionLineage
	missing    error
	classified bool
	hidden     bool
}

func (m *Manager) sideFamilyMembershipIn(
	ctx context.Context, sessionID, workspaceID, profileID string, lineage *store.SessionLineage,
	parents map[sideFamilyKey]sideFamilyEntry,
) (bool, error) {
	child := strings.TrimSpace(sessionID)
	seen := map[string]bool{child: true}
	hidden := false
	for lineage != nil {
		if isSideLineage(lineage) {
			hidden = true
			break
		}
		if err := ctx.Err(); err != nil {
			return false, err
		}
		parent := store.HierarchyParentSessionID(lineage)
		if parent == "" || seen[parent] {
			break
		}
		key := sideFamilyKey{profileID, parent}
		entry, ok := parents[key]
		if !ok {
			var err error
			entry, err = m.readSideParent(ctx, parent, workspaceID, profileID)
			if err != nil {
				return false, err
			}
			if parents != nil {
				parents[key] = entry
			}
		}
		if entry.missing != nil {
			m.warnMissingAncestor(ctx, child, parent, entry.missing)
		}
		if entry.classified {
			hidden = entry.hidden
			break
		}
		seen[parent] = true
		child, lineage = parent, entry.lineage
	}
	if parents != nil {
		for id := range seen {
			key := sideFamilyKey{profileID, id}
			entry := parents[key]
			entry.classified, entry.hidden = true, hidden
			parents[key] = entry
		}
	}
	return hidden, nil
}

func (m *Manager) readSideParent(ctx context.Context, parent, workspaceID, profileID string) (sideFamilyEntry, error) {
	if active, ok := m.Get(parent); ok && active != nil {
		active.mu.RLock()
		ws, prof, lineage := active.WorkspaceID, active.ProfileID, active.Lineage
		active.mu.RUnlock()
		if ws != workspaceID || prof != profileID {
			return sideFamilyEntry{}, nil
		}
		return sideFamilyEntry{lineage: lineage}, nil
	}
	meta, err := m.readSessionMetaReadOnly(ctx, parent)
	// A mismatched identity also matches ErrSessionNotFound. A corrupt parent must fail the read.
	if errors.Is(err, errSessionMetaIdentityMismatch) {
		return sideFamilyEntry{}, fmt.Errorf("session: read side ancestry %s: %w", parent, err)
	}
	if errors.Is(err, ErrSessionNotFound) || errors.Is(err, store.ErrSessionNotFound) {
		if reader, ok := m.sessionCatalog.(sideFamilyReader); ok {
			lineage, readErr := reader.SessionSideAncestry(ctx, parent, workspaceID, profileID)
			if readErr != nil {
				return sideFamilyEntry{}, fmt.Errorf("session: read durable side ancestry %s: %w", parent, readErr)
			}
			if lineage != nil {
				return sideFamilyEntry{lineage: lineage}, nil
			}
		}
		return sideFamilyEntry{missing: err}, nil
	}
	if err != nil {
		return sideFamilyEntry{}, fmt.Errorf("session: read side ancestry %s: %w", parent, err)
	}
	if meta.WorkspaceID != workspaceID || meta.ProfileID != profileID {
		return sideFamilyEntry{}, nil
	}
	return sideFamilyEntry{lineage: meta.Lineage}, nil
}

// warnMissingAncestor logs each dangling child-to-parent edge once per manager.
func (m *Manager) warnMissingAncestor(ctx context.Context, child, parent string, err error) {
	if m.logger == nil {
		return
	}
	if previous, warned := m.missingAncestorWarned.Swap(child, parent); warned && previous == parent {
		return
	}
	m.logger.WarnContext(
		ctx,
		"session: side ancestry parent is missing; treating the edge as absent",
		"session_id", child, "parent_session_id", parent, "error", err,
	)
}
