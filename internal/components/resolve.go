package components

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"

	"github.com/oklog/ulid/v2"

	"github.com/compozy/compozy/internal/api/contract"
	extensionpkg "github.com/compozy/compozy/internal/extension"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcriptblock"
)

var (
	ErrComponentServiceClosed = errors.New("components: service is shutting down")
	nodePathPattern           = regexp.MustCompile(`^root(/[0-9]+)*$`)
)

type resolveStore interface {
	Store
	ComponentByDedupeKey(context.Context, string, string) (store.ComponentRecord, error)
}

type ResolveRequest struct {
	EntryKey    string
	FenceIndex  int64
	NodePath    string
	Component   string
	Props       json.RawMessage
	SessionID   string
	WorkspaceID string
	ProfileID   string
}

type resolveFlight struct {
	record store.ComponentRecord
	err    error
	done   chan struct{}
}

// Resolve returns a durable snapshot, allowing concurrent callers to share its render.
func (s *Service) Resolve(ctx context.Context, req ResolveRequest) (store.ComponentRecord, error) {
	if err := ctx.Err(); err != nil {
		return store.ComponentRecord{}, err
	}
	if req.EntryKey == "" || len(req.EntryKey) > 512 || req.FenceIndex < 0 ||
		len(req.NodePath) > 256 || !nodePathPattern.MatchString(req.NodePath) {
		return store.ComponentRecord{}, fmt.Errorf(
			"%w: invalid entry_key, fence_index or node_path", extensionpkg.ErrComponentPropsInvalid,
		)
	}
	storage, ok := s.store.(resolveStore)
	if !ok {
		return store.ComponentRecord{}, errors.New("components: resolve storage is unavailable")
	}
	key := renderKey{
		sessionID: req.SessionID,
		dedupeKey: fmt.Sprintf("agent:%s:%d:%s", req.EntryKey, req.FenceIndex, req.NodePath),
	}
	flight, err := s.startResolve(storage, key, req)
	if err != nil {
		return store.ComponentRecord{}, err
	}
	select {
	case <-ctx.Done():
		return store.ComponentRecord{}, ctx.Err()
	case <-flight.done:
		return flight.record, flight.err
	}
}

func (s *Service) startResolve(storage resolveStore, key renderKey, req ResolveRequest) (*resolveFlight, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if flight := s.inFlight[key]; flight != nil {
		return flight, nil
	}
	if s.closing {
		return nil, ErrComponentServiceClosed
	}
	flight := &resolveFlight{done: make(chan struct{})}
	s.inFlight[key] = flight
	go func() {
		defer s.finish(key)
		defer close(flight.done)
		flight.record, flight.err = s.resolve(storage, key, req)
	}()
	return flight, nil
}

func (s *Service) resolve(storage resolveStore, key renderKey, req ResolveRequest) (store.ComponentRecord, error) {
	record, err := storage.ComponentByDedupeKey(s.ctx, key.sessionID, key.dedupeKey)
	if err != nil {
		return store.ComponentRecord{}, err
	}
	if record.BlockID != "" {
		if record.Status == store.ComponentPending {
			return s.completeResolve(storage, key, record, store.ComponentRenderInterrupted)
		}
		return record, nil
	}

	component, err := s.resolveComponent(req)
	if err != nil {
		return store.ComponentRecord{}, err
	}
	record, inserted, err := storage.ClaimComponent(s.ctx, key.sessionID, store.ComponentRecord{
		BlockID: "cb_" + ulid.Make().String(), DedupeKey: key.dedupeKey, Origin: transcriptblock.OriginAgent,
		ComponentID: component.ID, Extension: component.Extension, ExtensionVersion: component.ExtensionVersion,
		Title: component.Title, Live: component.Live, OpenUIName: component.OpenUIName,
		EntryKey: req.EntryKey, FenceIndex: req.FenceIndex, NodePath: req.NodePath,
		Props: req.Props, ClaimOwner: s.lifetimeID,
	})
	if err != nil || (!inserted && record.Status != store.ComponentPending) {
		return record, err
	}
	if !inserted {
		return s.completeResolve(storage, key, record, store.ComponentRenderInterrupted)
	}
	code := s.renderSnapshot(
		extensionpkg.ProfileInstanceKey(component.Extension, req.ProfileID, req.WorkspaceID),
		extensionpkg.ComponentRenderRequest{
			Component: component.Definition.ID, Props: req.Props,
			Context: extensionpkg.ComponentContext{
				SessionID: req.SessionID, Workspace: req.WorkspaceID, Origin: transcriptblock.OriginAgent,
			},
		},
		&record,
	)
	return s.completeResolve(storage, key, record, code)
}

func (s *Service) resolveComponent(req ResolveRequest) (CatalogEntry, error) {
	catalog, err := s.catalog(s.ctx, req.WorkspaceID, req.ProfileID)
	if err != nil {
		return CatalogEntry{}, err
	}
	index := slices.IndexFunc(catalog, func(entry CatalogEntry) bool { return entry.ID == req.Component })
	if index < 0 || len(catalog[index].Args) == 0 {
		return CatalogEntry{}, extensionpkg.ErrComponentUnknown
	}
	component := catalog[index]
	if component.Status == contract.ExtensionComponentInactive {
		return CatalogEntry{}, extensionpkg.ErrComponentExtensionInactive
	}
	if !component.agentCallable() {
		return CatalogEntry{}, extensionpkg.ErrComponentUnknown
	}
	return component, extensionpkg.ValidateAgentComponentProps(component.Definition, req.Props)
}

func (s *Service) completeResolve(
	storage resolveStore, key renderKey, record store.ComponentRecord, code string,
) (store.ComponentRecord, error) {
	record.Status, record.ErrorCode = store.ComponentOK, code
	if code != "" {
		record.Status = store.ComponentError
	}
	if err := storage.FinalizeComponent(s.ctx, key.sessionID, record); err != nil {
		return store.ComponentRecord{}, err
	}
	// Finalization revalidates the redacted block. Return exactly what was committed.
	result, err := storage.ComponentByDedupeKey(s.ctx, key.sessionID, key.dedupeKey)
	if err == nil && result.BlockID == "" {
		return store.ComponentRecord{}, store.ErrComponentClaimLost
	}
	return result, err
}
