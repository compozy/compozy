package attachments

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/fileutil"
)

const (
	attachmentFileMode = 0o600
	attachmentDirMode  = 0o700
)

type attachmentWriteFile func(path string, content []byte, perm os.FileMode) error

// FilesystemAttachmentStore retains immutable content-addressed session attachments.
type FilesystemAttachmentStore struct {
	root          string
	retention     AttachmentRetention
	maxFileBytes  int64
	allowedMIME   []string
	now           func() time.Time
	writeFile     attachmentWriteFile
	retentionPins RetentionPinSource
	stagingPins   map[string]map[string][]string
	deletedScopes map[string]struct{}
	logger        *slog.Logger
	// index holds the readable attachments by content path. A nil index was not read from disk yet.
	index   map[string]retainedAttachment
	damaged map[string]error
	mu      sync.Mutex
}

var _ Store = (*FilesystemAttachmentStore)(nil)
var _ ScopeLease = (*FilesystemAttachmentStore)(nil)

// AcquireScopeLease blocks attachment mutations until the caller releases the lease.
// An empty session ID reserves the whole workspace; the filesystem store currently
// serializes all scopes through one mutex so workspace deletion cannot race a Put.
func (s *FilesystemAttachmentStore) AcquireScopeLease(
	ctx context.Context,
	workspaceID string,
	sessionID string,
) (ScopeLeaseGuard, error) {
	if err := attachmentContextErr(ctx); err != nil {
		return nil, err
	}
	workspaceID = scopeWorkspaceID(workspaceID)
	if _, err := sanitizeScopeID(workspaceID, "workspace"); err != nil {
		return nil, err
	}
	if sessionID != "" {
		if _, err := sanitizeScopeID(sessionID, "session"); err != nil {
			return nil, err
		}
	}
	s.mu.Lock()
	if err := attachmentContextErr(ctx); err != nil {
		s.mu.Unlock()
		return nil, err
	}
	return &filesystemScopeLeaseGuard{
		store:  s,
		scopes: []attachmentScope{{workspaceID: workspaceID, sessionID: sessionID}},
	}, nil
}

type attachmentScope struct {
	workspaceID string
	sessionID   string
}

type filesystemScopeLeaseGuard struct {
	store   *FilesystemAttachmentStore
	scopes  []attachmentScope
	deleted bool
	once    sync.Once
}

func (g *filesystemScopeLeaseGuard) MarkDeleted() {
	if g == nil || g.store == nil {
		return
	}
	g.deleted = true
}

func (g *filesystemScopeLeaseGuard) Release() {
	if g == nil || g.store == nil {
		return
	}
	g.once.Do(func() {
		if g.deleted {
			for _, scope := range g.scopes {
				g.store.deletedScopes[attachmentScopeKey(scope.workspaceID, scope.sessionID)] = struct{}{}
				g.store.dropScopeLocked(scope.workspaceID, scope.sessionID)
			}
		}
		g.store.mu.Unlock()
	})
}

func attachmentScopeKey(workspaceID string, sessionID string) string {
	return workspaceID + "\x00" + sessionID
}

// OpenFilesystemAttachmentStore opens the canonical store and applies retention before use.
// A retention failure is logged and does not stop the open, because the periodic sweep repeats it.
func OpenFilesystemAttachmentStore(
	ctx context.Context,
	config FilesystemStoreConfig,
) (*FilesystemAttachmentStore, error) {
	if strings.TrimSpace(config.Root) == "" {
		return nil, fmt.Errorf("attachment root is required")
	}
	if err := config.Retention.Validate(); err != nil {
		return nil, err
	}
	if err := ValidateSize(0, config.Limits.MaxFileBytes); err != nil {
		return nil, err
	}
	allowed, err := NormalizeAllowedMIME(config.Limits.AllowedMIME)
	if err != nil {
		return nil, err
	}
	store := &FilesystemAttachmentStore{
		root:          filepath.Clean(config.Root),
		retention:     config.Retention,
		maxFileBytes:  config.Limits.MaxFileBytes,
		allowedMIME:   allowed,
		now:           time.Now,
		writeFile:     fileutil.AtomicWriteFile,
		retentionPins: config.RetentionPins,
		deletedScopes: make(map[string]struct{}),
		logger:        config.Logger,
	}
	if store.logger == nil {
		store.logger = slog.Default()
	}
	if err := store.ensureRoot(ctx); err != nil {
		return nil, err
	}
	if err := store.Sweep(ctx); err != nil {
		if ctxErr := attachmentContextErr(ctx); ctxErr != nil {
			return nil, ctxErr
		}
		store.logger.WarnContext(
			ctx,
			"Cannot apply session attachment retention when the store opens. The next sweep tries again.",
			"error", err,
		)
	}
	return store, nil
}

// Open returns a reader for retained bytes after enforcing workspace and session scope.
func (s *FilesystemAttachmentStore) Open(
	ctx context.Context,
	workspaceID string,
	sessionID string,
	id string,
) (reader io.ReadCloser, ref AttachmentRef, err error) {
	contentPath, err := s.validatedContentPath(ctx, workspaceID, sessionID, id)
	if err != nil {
		return nil, AttachmentRef{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := requireRegularAttachment(contentPath); err != nil {
		return nil, AttachmentRef{}, err
	}
	file, err := os.Open(contentPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, AttachmentRef{}, ErrNotFound
		}
		return nil, AttachmentRef{}, fmt.Errorf("open attachment: %w", err)
	}
	defer func() {
		if err != nil {
			if closeErr := file.Close(); closeErr != nil {
				err = errors.Join(err, fmt.Errorf("close attachment: %w", closeErr))
			}
		}
	}()
	content, err := readOpenAttachment(ctx, file, id)
	if err != nil {
		return nil, AttachmentRef{}, err
	}
	meta, err := readMetaForContent(ctx, contentPath, id, content)
	if err != nil {
		return nil, AttachmentRef{}, err
	}
	if err := s.requireRetainedLocked(ctx, sessionID, id, meta.CreatedAt); err != nil {
		return nil, AttachmentRef{}, err
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return nil, AttachmentRef{}, fmt.Errorf("rewind attachment: %w", err)
	}
	if err := attachmentContextErr(ctx); err != nil {
		return nil, AttachmentRef{}, err
	}
	return file, attachmentRef(id, meta), nil
}

// Stat returns retained metadata after enforcing workspace and session scope.
func (s *FilesystemAttachmentStore) Stat(
	ctx context.Context,
	workspaceID string,
	sessionID string,
	id string,
) (AttachmentRef, error) {
	contentPath, err := s.validatedContentPath(ctx, workspaceID, sessionID, id)
	if err != nil {
		return AttachmentRef{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	meta, err := s.readMeta(ctx, contentPath, id)
	if err != nil {
		return AttachmentRef{}, err
	}
	if err := s.requireRetainedLocked(ctx, sessionID, id, meta.CreatedAt); err != nil {
		return AttachmentRef{}, err
	}
	return attachmentRef(id, meta), nil
}

// Delete removes one retained attachment and its sidecar metadata.
func (s *FilesystemAttachmentStore) Delete(
	ctx context.Context,
	workspaceID string,
	sessionID string,
	id string,
) error {
	if err := attachmentContextErr(ctx); err != nil {
		return err
	}
	workspaceID, sessionID, err := sanitizeScopeIDs(workspaceID, sessionID)
	if err != nil {
		return err
	}
	if !attachmentIDPattern.MatchString(id) {
		return fmt.Errorf("%w: %q", ErrInvalidID, id)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	contentPath := s.contentPath(workspaceID, sessionID, id)
	if _, err := s.readMeta(ctx, contentPath, id); err != nil {
		return err
	}
	if err := s.removePair(contentPath); err != nil {
		return err
	}
	delete(s.index, contentPath)
	return nil
}

// Sweep removes expired and over-budget attachments in deterministic creation order.
func (s *FilesystemAttachmentStore) Sweep(ctx context.Context) error {
	if err := attachmentContextErr(ctx); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sweepLocked(ctx)
}

// requireRetainedLocked hides an expired attachment that no pin protects, before a sweep removes it.
func (s *FilesystemAttachmentStore) requireRetainedLocked(
	ctx context.Context,
	sessionID string,
	id string,
	createdAt time.Time,
) error {
	if s.now().UTC().Sub(createdAt) <= s.retention.MaxAge {
		return nil
	}
	pins, err := s.pinsLocked(ctx, sessionID)
	if err != nil {
		return fmt.Errorf("read attachment retention pins for session %q: %w", sessionID, err)
	}
	if !pins.contains(id) {
		return ErrNotFound
	}
	return nil
}

func (s *FilesystemAttachmentStore) validatedContentPath(
	ctx context.Context,
	workspaceID string,
	sessionID string,
	id string,
) (string, error) {
	if err := attachmentContextErr(ctx); err != nil {
		return "", err
	}
	workspaceID, sessionID, err := sanitizeScopeIDs(workspaceID, sessionID)
	if err != nil {
		return "", err
	}
	if !attachmentIDPattern.MatchString(id) {
		return "", fmt.Errorf("%w: %q", ErrInvalidID, id)
	}
	return s.contentPath(workspaceID, sessionID, id), nil
}

func (s *FilesystemAttachmentStore) publish(
	ctx context.Context,
	contentPath string,
	data []byte,
	meta attachmentMeta,
) error {
	if err := attachmentContextErr(ctx); err != nil {
		return err
	}
	if err := s.writeFile(contentPath, data, attachmentFileMode); err != nil {
		return s.cleanupFailedPublish(contentPath, err)
	}
	if err := attachmentContextErr(ctx); err != nil {
		return s.cleanupFailedPublish(contentPath, err)
	}
	encoded, err := json.Marshal(meta)
	if err != nil {
		return s.cleanupFailedPublish(contentPath, err)
	}
	if err := attachmentContextErr(ctx); err != nil {
		return s.cleanupFailedPublish(contentPath, err)
	}
	if err := s.writeFile(metaPath(contentPath), encoded, attachmentFileMode); err != nil {
		return s.cleanupFailedPublish(contentPath, err)
	}
	stored, err := readAttachmentFile(ctx, contentPath, filepath.Base(contentPath))
	if err != nil {
		return s.cleanupFailedPublish(contentPath, err)
	}
	if !bytes.Equal(stored, data) {
		return s.cleanupFailedPublish(contentPath, ErrCorrupt)
	}
	return nil
}

func (s *FilesystemAttachmentStore) cleanupFailedPublish(contentPath string, cause error) error {
	cleanupErr := s.removePair(contentPath)
	if cleanupErr != nil && !errors.Is(cleanupErr, os.ErrNotExist) && !errors.Is(cleanupErr, ErrNotFound) {
		return errors.Join(
			fmt.Errorf("%w: publish attachment: %w", ErrPersistence, cause),
			fmt.Errorf("remove failed attachment %q: %w", contentPath, cleanupErr),
		)
	}
	return fmt.Errorf("%w: publish attachment: %w", ErrPersistence, cause)
}

func attachmentID(content []byte) string {
	digest := sha256.Sum256(content)
	return "att_" + hex.EncodeToString(digest[:])
}

func attachmentContextErr(ctx context.Context) error {
	if ctx == nil {
		return errors.New("attachment context is required")
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	default:
		return nil
	}
}
