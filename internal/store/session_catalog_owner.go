package store

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/workspaceaccess"
)

// SessionCatalogOwnerReader is the narrow durable-catalog read required for
// immutable owner authorization.
type SessionCatalogOwnerReader interface {
	ListSessions(ctx context.Context, query SessionListQuery) ([]SessionInfo, error)
}

// SessionOwner separates current catalog scope from immutable events.db ownership.
// A migrated Global session retains its original database owner in its creation witness.
type SessionOwner struct {
	SessionID        string
	ProfileID        string
	WorkspaceID      string
	DatabaseOwner    SessionDBOwner
	CreationIdentity *SessionCreationIdentity
	PermissionPolicy *FrozenPermissionPolicy
}

// BindMetadata proves the immutable owner before applying migrated catalog scope
// to an in-memory read. It does not rewrite metadata or its creation witness.
func (o SessionOwner) BindMetadata(meta *SessionMeta) error {
	if meta == nil {
		return errors.New("store: session metadata is required to prove ownership")
	}
	metadataOwner, err := meta.DatabaseOwner()
	if err != nil {
		return err
	}
	if metadataOwner != o.DatabaseOwner {
		return fmt.Errorf("%w: metadata owner %+v does not match catalog owner %+v",
			ErrSessionWorkspaceMismatch, metadataOwner, o.DatabaseOwner)
	}
	if o.CreationIdentity != nil && *o.CreationIdentity != (SessionCreationIdentity{
		CreationProfileRef: meta.CreationProfileRef,
		PolicySpecDigest:   meta.PolicySpecDigest,
		CreationDigest:     meta.CreationDigest,
	}) {
		return fmt.Errorf("%w: %s", ErrSessionCreationIdentityMismatch, meta.ID)
	}
	if meta.ProfileID != "" && meta.ProfileID != o.ProfileID {
		return fmt.Errorf("%w: metadata profile does not match catalog profile", ErrSessionWorkspaceMismatch)
	}
	meta.WorkspaceID = o.WorkspaceID
	meta.ProfileID = o.ProfileID
	intent := o.PermissionPolicy.canonical().policy
	if intent.WorkspacePathsMode != "" || intent.ToolsMode != "" || intent.MCPServersMode != "" {
		meta.Lineage = NormalizeSessionLineage(meta.ID, meta.Lineage)
		policy := meta.Lineage.PermissionPolicy.canonical().policy
		// An explicit mode in the document wins. The catalog supplies only an absent one.
		if intent.WorkspacePathsMode != "" && (meta.pathsModeMissing || policy.WorkspacePathsMode == "") {
			policy.WorkspacePathsMode = intent.WorkspacePathsMode
			meta.pathsModeMissing = false
		}
		if intent.ToolsMode != "" {
			policy.ToolsMode = intent.ToolsMode
		}
		if intent.MCPServersMode != "" {
			policy.MCPServersMode = intent.MCPServersMode
		}
		meta.Lineage.PermissionPolicy = freezeCanonicalPolicy(policy)
	}
	return nil
}

// LookupSessionOwner proves current scope and database ownership from the durable
// catalog. Global history requires its retained, content-verified creation witness.
func LookupSessionOwner(
	ctx context.Context,
	catalog SessionCatalogOwnerReader,
	creations SessionCreationStore,
	sessionID string,
) (SessionOwner, error) {
	if ctx == nil {
		return SessionOwner{}, errors.New("store: session catalog owner context is required")
	}
	if catalog == nil {
		return SessionOwner{}, errors.New("store: session catalog is required")
	}
	target := strings.TrimSpace(sessionID)
	if target == "" {
		return SessionOwner{}, errors.New("store: session id is required")
	}
	entries, err := catalog.ListSessions(ctx, SessionListQuery{
		ReadScope:          ReadScope{AllProfiles: true},
		ID:                 target,
		IncludeMoveTargets: true,
		Limit:              2,
	})
	if err != nil {
		return SessionOwner{}, fmt.Errorf("store: read catalog owner for session %q: %w", target, err)
	}

	var resolved SessionOwner
	found := false
	for i := range entries {
		entry := &entries[i]
		if strings.TrimSpace(entry.ID) != target {
			continue
		}
		owner := entry.catalogOwner(target)
		if found && (owner.WorkspaceID != resolved.WorkspaceID || owner.ProfileID != resolved.ProfileID) {
			return SessionOwner{}, fmt.Errorf("%w: %s", ErrSessionWorkspaceMismatch, target)
		}
		resolved = owner
		found = true
	}
	if !found {
		return SessionOwner{}, fmt.Errorf("%w: %s", ErrSessionNotFound, target)
	}
	return resolved.resolveDatabaseOwner(ctx, creations)
}

func (entry *SessionInfo) catalogOwner(target string) SessionOwner {
	owner := SessionOwner{
		SessionID: target, ProfileID: strings.TrimSpace(entry.ProfileID),
		WorkspaceID: strings.TrimSpace(entry.WorkspaceID),
	}
	kind := LineageKindRoot
	if entry.Lineage != nil {
		kind = entry.Lineage.Kind
		owner.PermissionPolicy = entry.Lineage.PermissionPolicy
	}
	if policy := owner.PermissionPolicy.canonical().policy; policy.WorkspacePathsMode == "" {
		policy.WorkspacePathsMode = EffectivePathsMode("", kind, entry.SessionType, 0)
		owner.PermissionPolicy = freezeCanonicalPolicy(policy)
	}
	return owner
}

// ResolveCatalogOwner proves database ownership from an already selected durable catalog row.
func (entry *SessionInfo) ResolveCatalogOwner(
	ctx context.Context,
	creations SessionCreationStore,
) (SessionOwner, error) {
	return entry.catalogOwner(strings.TrimSpace(entry.ID)).resolveDatabaseOwner(ctx, creations)
}

// BindCatalogMetadata uses a single row already selected by the durable
// catalog. It applies the same creation witness and owner checks as a lookup.
func (entry *SessionInfo) BindCatalogMetadata(
	ctx context.Context, creations SessionCreationStore, meta *SessionMeta,
) error {
	if ctx == nil || meta == nil {
		return errors.New("store: context and session metadata are required")
	}
	id := strings.TrimSpace(meta.ID)
	if entry == nil || id == "" || strings.TrimSpace(entry.ID) != id {
		return fmt.Errorf("%w: %s", ErrSessionNotFound, id)
	}
	owner, err := entry.ResolveCatalogOwner(ctx, creations)
	if err != nil {
		return err
	}
	return owner.BindMetadata(meta)
}

func (o SessionOwner) resolveDatabaseOwner(
	ctx context.Context, creations SessionCreationStore,
) (SessionOwner, error) {
	target := o.SessionID
	databaseWorkspaceID := o.WorkspaceID
	if databaseWorkspaceID == "" {
		if creations == nil {
			return SessionOwner{}, errors.New("store: Global session ownership requires the creation catalog")
		}
		identity, err := creations.GetSessionCreationIdentity(ctx, target)
		if err != nil {
			return SessionOwner{}, fmt.Errorf("store: read Global session creation identity: %w", err)
		}
		profile, err := creations.GetSessionCreationProfile(ctx, identity.CreationProfileRef)
		if err != nil {
			return SessionOwner{}, fmt.Errorf("store: read Global session creation profile: %w", err)
		}
		if profile.WorkspaceID == workspaceaccess.UserSelector && profile.ProfileID != o.ProfileID {
			return SessionOwner{}, fmt.Errorf(
				"%w: User creation profile does not match catalog profile",
				ErrSessionWorkspaceMismatch,
			)
		}
		databaseWorkspaceID = profile.WorkspaceID
		o.CreationIdentity = &identity
	}
	dbOwner, err := (SessionDBOwner{SessionID: target, WorkspaceID: databaseWorkspaceID}).Normalize()
	if err != nil {
		return SessionOwner{}, fmt.Errorf("store: normalize catalog database owner for session %q: %w", target, err)
	}
	o.DatabaseOwner = dbOwner
	return o, nil
}
