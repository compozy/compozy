package attachments

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
)

// StagingStore protects both scopes until the session metadata owns the child references.
type StagingStore interface {
	Store
	RegisterStagingPins(string, map[string][]string)
	ReleaseStagingPins(string)
	PutStagedBatch(context.Context, []PutRequest) ([]AttachmentRef, error)
	DiscardStagedSession(string, string) error
}

var _ StagingStore = (*FilesystemAttachmentStore)(nil)

func (s *FilesystemAttachmentStore) RegisterStagingPins(token string, scopes map[string][]string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stagingPins == nil {
		s.stagingPins = make(map[string]map[string][]string)
	}
	pins := make(map[string][]string, len(scopes))
	for session, ids := range scopes {
		pins[session] = slices.Clone(ids)
	}
	s.stagingPins[token] = pins
}

func (s *FilesystemAttachmentStore) ReleaseStagingPins(token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.stagingPins, token)
}

// ErrRetainSession requests conservative retention for a single unreadable session.
var ErrRetainSession = errors.New("attachments: retain all files for this session")

type sessionPins map[string]struct{}

func (pins sessionPins) contains(id string) bool {
	// A nil set from pinsLocked preserves this session in both sweeps and capacity checks.
	_, pinned := pins[id]
	return pins == nil || pinned
}

func (s *FilesystemAttachmentStore) pinsLocked(ctx context.Context, session string) (sessionPins, error) {
	pins := make(map[string]struct{})
	if s.retentionPins != nil {
		durable, err := s.retentionPins.PinnedAttachmentIDs(ctx, session)
		if errors.Is(err, ErrRetainSession) {
			return nil, nil
		}
		if err != nil {
			return nil, fmt.Errorf("read attachment retention pins for session %q: %w", session, err)
		}
		maps.Copy(pins, durable)
	}
	for _, batch := range s.stagingPins {
		for _, id := range batch[session] {
			pins[id] = struct{}{}
		}
	}
	return pins, nil
}

// Check all unique targets and pinned content under the same lock as publication.
func (s *FilesystemAttachmentStore) PutStagedBatch(ctx context.Context, batch []PutRequest) ([]AttachmentRef, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sizes := make(map[string]int64)
	for _, req := range batch {
		ws, id, _, _, _, _, err := s.validatePutRequest(ctx, req)
		if err != nil {
			return nil, err
		}
		if s.scopeDeleted(ws, id) {
			return nil, ErrNotFound
		}
		sizes[s.contentPath(ws, id, attachmentID(req.Data))] = int64(len(req.Data))
	}
	if err := s.requireBatchCapacityLocked(ctx, sizes); err != nil {
		return nil, err
	}
	refs := make([]AttachmentRef, 0, len(batch))
	for _, req := range batch {
		ws, id, mime, kind, w, h, err := s.validatePutRequest(ctx, req)
		if err != nil {
			return nil, err
		}
		ref, err := s.putLocked(ctx, req, ws, id, mime, kind, w, h)
		if err != nil {
			return nil, err
		}
		refs = append(refs, ref)
	}
	return refs, nil
}

// requireBatchCapacityLocked refuses a batch that does not fit beside the pinned attachments. It counts
// the oldest files out first and reads their pins only while the store and the batch exceed the bounds.
// Unreadable pins keep each file of their session, so they refuse the batch only when no other file yields.
func (s *FilesystemAttachmentStore) requireBatchCapacityLocked(ctx context.Context, sizes map[string]int64) error {
	if s.index == nil {
		if err := s.rebuildIndexLocked(ctx); err != nil {
			return err
		}
	}
	usage := retentionUsage{count: len(sizes)}
	for _, size := range sizes {
		usage.bytes += size
	}
	others := make([]retainedAttachment, 0, len(s.index))
	for contentPath, item := range s.index {
		if _, batched := sizes[contentPath]; !batched {
			others = append(others, item)
			usage.count++
			usage.bytes += item.bytes
		}
	}
	slices.SortFunc(others, compareRetainedAttachments)
	bySession := make(map[string]sessionPins)
	var unreadable error
	for index := range others {
		if !usage.exceeds(s.retention) {
			return nil
		}
		item := &others[index]
		pins, ok := bySession[item.sessionID]
		if !ok {
			var err error
			if pins, err = s.pinsLocked(ctx, item.sessionID); err != nil {
				if ctxErr := attachmentContextErr(ctx); ctxErr != nil {
					return ctxErr
				}
				unreadable = errors.Join(unreadable, err)
				// Nil pins keep each file of the session.
				pins = nil
			}
			bySession[item.sessionID] = pins
		}
		if !pins.contains(item.id) {
			usage.count--
			usage.bytes -= item.bytes
		}
	}
	if usage.exceeds(s.retention) {
		return errors.Join(
			fmt.Errorf("%w: attachment batch exceeds retention capacity", ErrTooLarge),
			unreadable,
		)
	}
	return nil
}

func (s *FilesystemAttachmentStore) DiscardStagedSession(workspaceID, sessionID string) error {
	ws, id, err := sanitizeScopeIDs(workspaceID, sessionID)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.stagingPins[id][id]; !ok {
		return ErrInvalidID
	}
	root, err := os.OpenRoot(s.root)
	if err != nil {
		return err
	}
	removeErr := root.RemoveAll(filepath.Join(ws, id))
	if removeErr == nil {
		s.dropScopeLocked(ws, id)
	}
	return errors.Join(removeErr, root.Close())
}

// A single lease prevents a family delete from acquiring the store mutex twice.
func (s *FilesystemAttachmentStore) AcquireScopeBatch(
	ctx context.Context,
	workspace string,
	ids []string,
) (ScopeLeaseGuard, error) {
	scopes := make([]attachmentScope, 0, len(ids))
	for _, id := range ids {
		ws, session, err := sanitizeScopeIDs(workspace, id)
		if err != nil {
			return nil, err
		}
		scopes = append(scopes, attachmentScope{workspaceID: ws, sessionID: session})
	}
	s.mu.Lock()
	if err := attachmentContextErr(ctx); err != nil {
		s.mu.Unlock()
		return nil, err
	}
	return &filesystemScopeLeaseGuard{store: s, scopes: scopes}, nil
}
