package daemon

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/modelcatalog"
	"github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/store"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

type modelCatalogDefaultExecutionContextSetter interface {
	SetDefaultExecutionContext(modelcatalog.CatalogExecutionContext) error
}

func (r *modelCatalogRuntime) resolveCatalogExecutionContext(
	requested modelcatalog.CatalogExecutionContext,
) (modelcatalog.CatalogExecutionContext, error) {
	if requested.Scope == "" {
		requested.ProfileID = strings.TrimSpace(requested.ProfileID)
		if requested.ProfileID == "" {
			requested.ProfileID = store.DefaultProfileID
		}
		requested.WorkspaceID = strings.TrimSpace(requested.WorkspaceID)
		if requested.WorkspaceID == "" {
			requested.Scope = modelcatalog.ExecutionScopeProfile
		} else {
			requested.Scope = modelcatalog.ExecutionScopeWorkspace
		}
	}
	if strings.TrimSpace(requested.CommandFingerprint) != "" {
		return modelcatalog.CatalogExecutionContext{}, errors.New(
			"daemon: model catalog request execution context cannot set command fingerprint",
		)
	}
	normalized, err := modelcatalog.NormalizeCatalogExecutionScope(requested)
	if err != nil {
		return modelcatalog.CatalogExecutionContext{}, fmt.Errorf(
			"daemon: invalid model catalog execution context: %w",
			err,
		)
	}
	r.rememberCatalogExecutionContext(normalized)
	return normalized, nil
}

func (r *modelCatalogRuntime) rememberCatalogExecutionContext(
	executionContext modelcatalog.CatalogExecutionContext,
) {
	if r == nil {
		return
	}
	key := catalogExecutionScopeKey(executionContext)
	r.executionContextMu.Lock()
	defer r.executionContextMu.Unlock()
	if r.executionContexts == nil {
		r.executionContexts = make(map[string]modelcatalog.CatalogExecutionContext)
	}
	r.executionContexts[key] = executionContext
}

func (r *modelCatalogRuntime) catalogExecutionContexts() []modelcatalog.CatalogExecutionContext {
	if r == nil {
		return nil
	}
	r.executionContextMu.RLock()
	defer r.executionContextMu.RUnlock()
	keys := slices.Sorted(maps.Keys(r.executionContexts))
	contexts := make([]modelcatalog.CatalogExecutionContext, 0, len(keys))
	for _, key := range keys {
		contexts = append(contexts, r.executionContexts[key])
	}
	return contexts
}

func catalogExecutionScopeKey(executionContext modelcatalog.CatalogExecutionContext) string {
	return strings.Join([]string{
		string(executionContext.Scope),
		executionContext.ProfileID,
		executionContext.WorkspaceID,
	}, "\x00")
}

// Drop only profiles confirmed deleted. Transient lookup failures must stop the generation.
func (r *modelCatalogRuntime) activeCatalogExecutionContexts(
	ctx context.Context,
) ([]modelcatalog.CatalogExecutionContext, error) {
	contexts := r.catalogExecutionContexts()
	if r.profileNames == nil {
		return contexts, nil
	}
	deleted := map[string]bool{}
	active := contexts[:0]
	for _, scope := range contexts {
		id := scope.ProfileID
		if _, seen := deleted[id]; !seen && id != "" && id != store.DefaultProfileID {
			_, err := r.profileNames.ProfileName(ctx, id)
			if err != nil && !errors.Is(err, profile.ErrNotFound) {
				return nil, fmt.Errorf("daemon: check catalog profile: %w", err)
			}
			deleted[id] = err != nil
		}
		if !deleted[id] {
			active = append(active, scope)
		}
	}
	r.executionContextMu.Lock()
	maps.DeleteFunc(
		r.executionContexts,
		func(_ string, scope modelcatalog.CatalogExecutionContext) bool { return deleted[scope.ProfileID] },
	)
	r.executionContextMu.Unlock()
	return active, nil
}

// Deleted registrations leave the sweep. A temporarily inaccessible root may recover on a later refresh.
func (r *modelCatalogRuntime) skipUnavailableWorkspace(scope modelcatalog.CatalogExecutionContext, err error) bool {
	if scope.WorkspaceID == "" || err == nil {
		return false
	}
	if !errors.Is(err, workspacepkg.ErrWorkspaceNotFound) {
		return workspacepkg.IsRootUnavailable(err)
	}
	r.executionContextMu.Lock()
	defer r.executionContextMu.Unlock()
	maps.DeleteFunc(r.executionContexts, func(_ string, remembered modelcatalog.CatalogExecutionContext) bool {
		return remembered.WorkspaceID == scope.WorkspaceID
	})
	return true
}
