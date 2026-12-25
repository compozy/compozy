package sessiondb

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/sessiondb/sqlcgen"
)

type checkpointPruneRequest struct {
	before time.Time
	keep   int
}

func (s *SessionDB) SaveCheckpoint(ctx context.Context, cp store.SessionCheckpoint) error {
	if s == nil || ctx == nil {
		return errors.New("store: checkpoint write requires a database and context")
	}
	if strings.TrimSpace(cp.MessageID) == "" || cp.Sequence <= 0 || cp.Rewound {
		return store.ErrConversationRewindTargetInvalid
	}
	return s.enqueueWrite(ctx, sessionWriteRequest{
		ctx: ctx, kind: sessionWriteSaveCheckpoint, checkpoint: &cp, result: make(chan sessionWriteResult, 1),
	})
}

func (s *SessionDB) writeSessionCheckpoint(ctx context.Context, cp store.SessionCheckpoint) error {
	if cp.UpdatedAt.IsZero() {
		cp.UpdatedAt = s.now()
	}
	if cp.CreatedAt.IsZero() {
		cp.CreatedAt = cp.UpdatedAt
	}
	params := sqlcgen.SaveSessionCheckpointParams{
		MessageID:            cp.MessageID,
		TurnID:               cp.TurnID,
		Sequence:             cp.Sequence,
		CheckoutRoot:         cp.CheckoutRoot,
		CheckoutIdentityJson: cp.CheckoutIdentityJSON,
		HeadSha:              cp.HeadSHA,
		BaselineTreeOid:      cp.BaselineTreeOID,
		BaselineRef:          cp.BaselineRef,
		AfterTreeOid:         cp.AfterTreeOID,
		AfterRef:             cp.AfterRef,
		FileState:            cmp.Or(cp.FileState, "unavailable"),
		UnavailableReason:    cp.UnavailableReason,
		SkippedPathsJson: cmp.Or(
			cp.SkippedPathsJSON,
			"[]",
		),
		BaselineIgnoreRulesJson: cmp.Or(cp.BaselineIgnoreRulesJSON, "[]"),
		FilesChanged:            cp.FilesChanged,
		Insertions:              cp.Insertions,
		Deletions:               cp.Deletions,
		ChangedFilesJson:        cmp.Or(cp.ChangedFilesJSON, "[]"),
		CreatedAt:               store.FormatTimestamp(cp.CreatedAt),
		UpdatedAt:               store.FormatTimestamp(cp.UpdatedAt),
	}
	return store.ExecuteWrite(ctx, s.db, func(ctx context.Context, tx *store.WriteTx) error {
		changed, err := sqlcgen.New(tx).SaveSessionCheckpoint(ctx, params)
		if err != nil {
			return fmt.Errorf("store: save checkpoint: %w", err)
		}
		if changed != 1 {
			return store.ErrConversationRewindFenceConflict
		}
		return nil
	})
}

func (s *SessionDB) PruneCheckpoints(
	ctx context.Context, before time.Time, keep int,
) ([]store.SessionCheckpoint, error) {
	if s == nil || ctx == nil {
		return nil, errors.New("store: checkpoint pruning requires a database and context")
	}
	if keep < 0 {
		return nil, errors.New("store: checkpoint retention count cannot be negative")
	}
	result, err := s.enqueueSessionWrite(ctx, sessionWriteRequest{
		ctx: ctx, kind: sessionWritePruneCheckpoints, prune: &checkpointPruneRequest{before: before, keep: keep},
		result: make(chan sessionWriteResult, 1),
	})
	if err != nil {
		return nil, err
	}
	return result.pruned, nil
}

func (s *SessionDB) writePruneCheckpoints(
	ctx context.Context, req checkpointPruneRequest,
) ([]store.SessionCheckpoint, error) {
	var refs []store.SessionCheckpoint
	err := store.ExecuteWrite(ctx, s.db, func(ctx context.Context, tx *store.WriteTx) error {
		q := sqlcgen.New(tx)
		rows, err := q.ListPrunableCheckpoints(ctx, sqlcgen.ListPrunableCheckpointsParams{
			Cutoff: store.FormatTimestamp(req.before), KeepCount: int64(req.keep),
		})
		if err != nil {
			return fmt.Errorf("store: select expired checkpoints: %w", err)
		}
		refs = make([]store.SessionCheckpoint, 0, len(rows))
		now := store.FormatTimestamp(s.now())
		for _, row := range rows {
			cp, err := storedCheckpoint(row)
			if err != nil {
				return err
			}
			if err := q.PruneSessionCheckpoint(ctx, sqlcgen.PruneSessionCheckpointParams{
				MessageID: row.MessageID, UpdatedAt: now,
			}); err != nil {
				return fmt.Errorf("store: prune checkpoint: %w", err)
			}
			refs = append(refs, cp)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return refs, nil
}
