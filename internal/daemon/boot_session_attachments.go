package daemon

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	attachmentspkg "github.com/compozy/compozy/internal/attachments"
	"github.com/compozy/compozy/internal/store"
)

type sessionAttachmentRetentionPins struct {
	logger      *slog.Logger
	queue       sessionInputAttachmentPinStore
	sessionsDir string
}

type sessionInputAttachmentPinStore interface {
	ListPendingSessionInputs(ctx context.Context, sessionID string) ([]store.SessionInputQueueEntry, error)
}

func (p sessionAttachmentRetentionPins) PinnedAttachmentIDs(
	ctx context.Context,
	sessionID string,
) (map[string]struct{}, error) {
	pins := make(map[string]struct{})
	// Admission can transfer protection from staged metadata to the queue.
	// Read in that order so the transfer cannot fall between the two reads.
	if p.sessionsDir != "" {
		meta, err := store.ReadSessionMeta(store.SessionMetaFile(filepath.Join(p.sessionsDir, sessionID)))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			if p.logger != nil {
				p.logger.WarnContext(
					ctx,
					"Cannot read session metadata. Retaining session attachments.",
					"session_id",
					sessionID,
					"error",
					err,
				)
			}
			return nil, attachmentspkg.ErrRetainSession
		}
		if err == nil && meta.ID == sessionID && meta.Derivation != nil {
			first := meta.Derivation.FirstPrompt
			if !first.Failed && first.State == store.SessionDerivationFirstPromptStaged {
				for _, attachment := range first.Attachments {
					pins[attachment.ID] = struct{}{}
				}
			}
		}
	}
	if p.queue == nil {
		return pins, nil
	}
	entries, err := p.queue.ListPendingSessionInputs(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	for index := range entries {
		for _, attachment := range entries[index].Attachments {
			pins[attachment.ID] = struct{}{}
		}
	}
	return pins, nil
}

func (d *Daemon) bootSessionAttachments(
	ctx context.Context,
	state *bootState,
	cleanup *bootCleanup,
) error {
	retention := attachmentspkg.AttachmentRetention{
		MaxCount: state.cfg.Session.Attachments.Retention.MaxCount,
		MaxBytes: state.cfg.Session.Attachments.Retention.MaxBytes,
		MaxAge:   state.cfg.Session.Attachments.Retention.MaxAge,
	}
	limits := attachmentspkg.StoreLimits{
		MaxFileBytes: state.cfg.Session.Attachments.MaxFileBytes,
		AllowedMIME:  state.cfg.Session.Attachments.AllowedMIME,
	}
	retentionPins := sessionAttachmentRetentionPins{
		logger:      state.logger,
		queue:       sessionInputAttachmentPinStoreDependency(state.registry),
		sessionsDir: d.homePaths.SessionsDir,
	}
	attachmentStore, err := attachmentspkg.OpenFilesystemAttachmentStore(ctx, attachmentspkg.FilesystemStoreConfig{
		Root:          d.homePaths.SessionAttachmentsDir,
		Retention:     retention,
		Limits:        limits,
		RetentionPins: retentionPins,
		Logger:        state.logger,
	})
	if err != nil {
		return fmt.Errorf("daemon: open session attachment store: %w", err)
	}
	sweeper := attachmentspkg.NewSweeper(
		attachmentStore,
		attachmentspkg.SweepInterval,
		func(err error) {
			state.logger.Error("session attachment retention sweep failed", "error", err)
		},
	)
	if err := sweeper.Start(ctx); err != nil {
		return fmt.Errorf("daemon: start session attachment retention: %w", err)
	}
	cleanup.add(sweeper.Shutdown)
	state.sessionAttachments = attachmentStore
	state.runtimeWorkers.sessionAttachments = sweeper
	return nil
}

func sessionInputAttachmentPinStoreDependency(registry Registry) sessionInputAttachmentPinStore {
	queueStore, ok := registry.(sessionInputAttachmentPinStore)
	if !ok {
		return nil
	}
	return queueStore
}
