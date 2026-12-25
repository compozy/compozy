package attachments

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/fileutil"
)

type retainedAttachment struct {
	contentPath string
	id          string
	sessionID   string
	createdAt   time.Time
	bytes       int64
}

// retentionUsage measures files against the retention bounds.
type retentionUsage struct {
	count int
	bytes int64
}

func (u retentionUsage) exceeds(limits AttachmentRetention) bool {
	return u.count > limits.MaxCount || u.bytes > limits.MaxBytes
}

// sweepLocked reads the store again and applies retention to it. A file that retention cannot remove
// stays indexed, and the error names it.
func (s *FilesystemAttachmentStore) sweepLocked(ctx context.Context) error {
	if err := s.rebuildIndexLocked(ctx); err != nil {
		return err
	}
	failures, err := s.enforceRetentionLocked(ctx, retentionUsage{})
	return errors.Join(errors.Join(failures...), err)
}

// reserveLocked makes room for an upload. A file that retention cannot remove refuses the upload only
// when the upload does not fit beside it.
func (s *FilesystemAttachmentStore) reserveLocked(ctx context.Context, reserved retentionUsage) error {
	if s.index == nil {
		if err := s.rebuildIndexLocked(ctx); err != nil {
			return err
		}
	}
	failures, err := s.enforceRetentionLocked(ctx, reserved)
	if err != nil {
		return errors.Join(err, errors.Join(failures...))
	}
	if len(failures) > 0 {
		s.logger.WarnContext(
			ctx,
			"Cannot apply retention to some session attachments. The next sweep tries again.",
			"attachments", len(failures),
			"error", errors.Join(failures...),
		)
	}
	return nil
}

// enforceRetentionLocked removes unpinned attachments, oldest first, while they are expired or while
// the store and the reserved upload exceed the bounds. It reads the pins of a session only before it
// removes a file of that session.
func (s *FilesystemAttachmentStore) enforceRetentionLocked(
	ctx context.Context,
	reserved retentionUsage,
) ([]error, error) {
	usage := reserved
	items := slices.SortedFunc(maps.Values(s.index), compareRetainedAttachments)
	for index := range items {
		usage.count++
		usage.bytes += items[index].bytes
	}
	now := s.now().UTC()
	pinsBySession := make(map[string]sessionPins)
	var failures []error
	for index := range items {
		item := &items[index]
		if now.Sub(item.createdAt) <= s.retention.MaxAge && !usage.exceeds(s.retention) {
			// Later items are newer, so none of them is expired.
			break
		}
		if err := attachmentContextErr(ctx); err != nil {
			return failures, err
		}
		pins, ok := pinsBySession[item.sessionID]
		if !ok {
			var err error
			if pins, err = s.pinsLocked(ctx, item.sessionID); err != nil {
				failures = append(
					failures,
					fmt.Errorf("read attachment retention pins for session %q: %w", item.sessionID, err),
				)
				// Nil pins keep each file of the session.
				pins = nil
			}
			pinsBySession[item.sessionID] = pins
		}
		if pins.contains(item.id) {
			continue
		}
		if err := s.removePair(item.contentPath); err != nil && !errors.Is(err, ErrNotFound) {
			failures = append(failures, fmt.Errorf("%w: remove retained attachment: %w", ErrPersistence, err))
			continue
		}
		delete(s.index, item.contentPath)
		usage.count--
		usage.bytes -= item.bytes
	}
	if reserved.count > 0 && usage.exceeds(s.retention) {
		return failures, fmt.Errorf(
			"%w: pending input or an unremovable file holds the retention capacity",
			ErrPersistence,
		)
	}
	return failures, nil
}

// rebuildIndexLocked reads each retained attachment from disk. It skips an entry that it cannot read,
// so one damaged file or directory cannot stop retention or an upload for the others.
func (s *FilesystemAttachmentStore) rebuildIndexLocked(ctx context.Context) error {
	if err := attachmentContextErr(ctx); err != nil {
		return err
	}
	workspaceEntries, err := os.ReadDir(s.root)
	if err != nil {
		return fmt.Errorf("%w: list attachment root: %w", ErrPersistence, err)
	}
	scan := attachmentScan{index: make(map[string]retainedAttachment), damaged: make(map[string]error)}
	for _, workspaceEntry := range workspaceEntries {
		if !workspaceEntry.IsDir() || !scopeIDPattern.MatchString(workspaceEntry.Name()) {
			continue
		}
		workspacePath := filepath.Join(s.root, workspaceEntry.Name())
		sessionEntries, err := os.ReadDir(workspacePath)
		if err != nil {
			scan.skip(workspacePath, fmt.Errorf("list attachment workspace: %w", err))
			continue
		}
		for _, sessionEntry := range sessionEntries {
			if !sessionEntry.IsDir() || !scopeIDPattern.MatchString(sessionEntry.Name()) {
				continue
			}
			if err := s.scanSession(ctx, filepath.Join(workspacePath, sessionEntry.Name()), &scan); err != nil {
				return err
			}
		}
	}
	s.reportDamagedLocked(ctx, scan.damaged)
	s.index = scan.index
	return nil
}

// attachmentScan collects the readable attachments of one disk pass and the entries that it skipped.
type attachmentScan struct {
	index   map[string]retainedAttachment
	damaged map[string]error
}

func (scan *attachmentScan) skip(path string, err error) {
	// A session deletion can remove an entry during the pass.
	if !errors.Is(err, os.ErrNotExist) {
		scan.damaged[path] = err
	}
}

func (s *FilesystemAttachmentStore) scanSession(
	ctx context.Context,
	sessionPath string,
	scan *attachmentScan,
) error {
	entries, err := os.ReadDir(sessionPath)
	if err != nil {
		scan.skip(sessionPath, fmt.Errorf("list attachment session: %w", err))
	}
	for _, entry := range entries {
		item, err := s.retainedAttachmentFromEntry(ctx, sessionPath, entry)
		if ctxErr := attachmentContextErr(ctx); ctxErr != nil {
			return ctxErr
		}
		if err != nil {
			scan.skip(filepath.Join(sessionPath, entry.Name()), err)
			continue
		}
		if item != nil {
			scan.index[item.contentPath] = *item
		}
	}
	return attachmentContextErr(ctx)
}

// reportDamagedLocked logs one line when a pass finds an entry that the previous pass could read.
func (s *FilesystemAttachmentStore) reportDamagedLocked(ctx context.Context, damaged map[string]error) {
	previous := s.damaged
	s.damaged = damaged
	for _, path := range slices.Sorted(maps.Keys(damaged)) {
		if _, known := previous[path]; known {
			continue
		}
		relative, err := filepath.Rel(s.root, path)
		if err != nil {
			relative = filepath.Base(path)
		}
		s.logger.WarnContext(
			ctx,
			"Skipped damaged session attachments. The other attachments stay available.",
			"damaged", len(damaged),
			"attachment", relative,
			"error", damaged[path],
		)
		return
	}
}

// dropScopeLocked forgets the files of a scope that another owner removed from disk.
func (s *FilesystemAttachmentStore) dropScopeLocked(workspaceID string, sessionID string) {
	prefix := filepath.Join(s.root, workspaceID, sessionID) + string(filepath.Separator)
	maps.DeleteFunc(s.index, func(contentPath string, _ retainedAttachment) bool {
		return strings.HasPrefix(contentPath, prefix)
	})
}

func (s *FilesystemAttachmentStore) retainedAttachmentFromEntry(
	ctx context.Context,
	sessionPath string,
	entry os.DirEntry,
) (*retainedAttachment, error) {
	id := entry.Name()
	if entry.IsDir() {
		return nil, nil
	}
	if isAttachmentSidecarName(id) {
		return nil, removeOrphanedAttachmentSidecar(ctx, sessionPath, id)
	}
	if !attachmentIDPattern.MatchString(id) {
		return nil, nil
	}
	return s.readRetainedAttachment(ctx, sessionPath, id, entry)
}

func isAttachmentSidecarName(name string) bool {
	return strings.HasSuffix(name, ".json") &&
		attachmentIDPattern.MatchString(strings.TrimSuffix(name, ".json"))
}

func removeOrphanedAttachmentSidecar(ctx context.Context, sessionPath string, sidecarName string) error {
	contentPath := filepath.Join(sessionPath, strings.TrimSuffix(sidecarName, ".json"))
	if _, err := os.Lstat(contentPath); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("%w: inspect attachment content for sidecar: %w", ErrPersistence, err)
	}
	if err := attachmentContextErr(ctx); err != nil {
		return err
	}
	if err := fileutil.AtomicRemoveFile(
		filepath.Join(sessionPath, sidecarName),
	); err != nil &&
		!errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("%w: remove incomplete attachment sidecar: %w", ErrPersistence, err)
	}
	return nil
}

func (s *FilesystemAttachmentStore) readRetainedAttachment(
	ctx context.Context,
	sessionPath string,
	id string,
	entry os.DirEntry,
) (*retainedAttachment, error) {
	contentPath := filepath.Join(sessionPath, id)
	info, err := entry.Info()
	if err != nil {
		return nil, fmt.Errorf("%w: stat retained attachment: %w", ErrPersistence, err)
	}
	if err := attachmentContextErr(ctx); err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("%w: retained attachment is not a regular file", ErrCorrupt)
	}
	meta, err := readSidecar(ctx, contentPath)
	if err != nil {
		removed, cleanupErr := s.removeIncompleteAttachment(contentPath, err)
		if cleanupErr != nil {
			return nil, cleanupErr
		}
		if removed {
			return nil, nil
		}
		return nil, err
	}
	if meta.SHA256 != attachmentSHA256(id) || meta.Bytes != info.Size() || meta.CreatedAt.IsZero() {
		return nil, fmt.Errorf("%w: sidecar metadata mismatch", ErrCorrupt)
	}
	return &retainedAttachment{
		contentPath: contentPath,
		id:          id,
		sessionID:   filepath.Base(sessionPath),
		createdAt:   meta.CreatedAt.UTC(),
		bytes:       info.Size(),
	}, nil
}

func (s *FilesystemAttachmentStore) removeIncompleteAttachment(
	contentPath string,
	readErr error,
) (bool, error) {
	if !errors.Is(readErr, ErrCorrupt) {
		return false, nil
	}
	if _, err := os.Lstat(metaPath(contentPath)); err == nil {
		return false, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, fmt.Errorf("%w: inspect attachment sidecar: %w", ErrPersistence, err)
	}
	if err := s.removePair(contentPath); err != nil && !errors.Is(err, ErrNotFound) {
		return false, fmt.Errorf("%w: remove incomplete attachment: %w", ErrPersistence, err)
	}
	return true, nil
}

func compareRetainedAttachments(left retainedAttachment, right retainedAttachment) int {
	if compared := left.createdAt.Compare(right.createdAt); compared != 0 {
		return compared
	}
	return strings.Compare(left.contentPath, right.contentPath)
}
