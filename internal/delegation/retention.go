package delegation

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/computers"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/worktree"
)

// A detached local queue still needs the pin until its checkout exists.
func (s *Source) releaseInputs(ctx context.Context, row *store.SourceDelegation) error {
	unlock, err := s.locks.acquire(ctx, row.DelegationID)
	if err != nil {
		return err
	}
	defer unlock()
	current, err := s.DB.SourceDelegation(ctx, row.DelegationID)
	if err != nil {
		return err
	}
	e, err := loadSend(current)
	if err != nil || e.transfer.Released {
		return err
	}
	if !validID.MatchString(current.DelegationID) {
		return errInvalid
	}
	if s.Roster != nil {
		ready, err := s.Roster.ReleaseRemoteInput(ctx, &current, e.req.Local.SessionID, e.req.CreatedAt)
		if err != nil || !ready {
			return err
		}
	}
	if err := os.RemoveAll(s.directory(e)); err != nil {
		return err
	}
	if root := e.req.ProjectRoot; root != "" {
		if err := dropProjectPins(ctx, s.Trees, root, current.DelegationID, e.req.Wire.Head); err != nil {
			return err
		}
	}
	e.transfer.Released = true
	next := current
	return s.save(ctx, e, &next, nil)
}

func (s *Source) Recover(ctx context.Context, logger *slog.Logger) error {
	if s.Home != "" {
		if err := errors.Join(
			s.recoverStages(ctx, inputStageRoot, s.reconcileInputPin),
			s.recoverStages(ctx, returnStageRoot, s.recoverReturnStage),
		); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			logger.WarnContext(ctx, "Cannot remove interrupted delegation files", "error", err)
		}
	}
	return s.releasePendingInputs(ctx, logger)
}

// Source.Plan uses "del-" and the 26 RFC 4648 base32 characters from rand.Text.
var sourceStageID = regexp.MustCompile(`^del-[A-Z2-7]{26}$`)

func (s *Source) recoverStages(
	ctx context.Context,
	root string,
	recoverStage func(context.Context, string) error,
) error {
	dir := filepath.Join(s.Home, root)
	files, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var failures error
	for _, file := range files {
		if !file.IsDir() || !sourceStageID.MatchString(file.Name()) {
			continue
		}
		unlock, err := s.locks.acquire(ctx, file.Name())
		if err != nil {
			return err
		}
		err = recoverStage(ctx, file.Name())
		unlock()
		if err != nil {
			failures = errors.Join(failures, err)
		}
	}
	return failures
}

func (s *Source) recoverReturnStage(ctx context.Context, id string) error {
	row, err := s.DB.SourceDelegation(ctx, id)
	switch {
	case errors.Is(err, store.ErrDelegationNotFound):
	case err != nil:
		return err
	case row.Attached != 0 && row.Phase == returning:
		if !validID.MatchString(row.SubagentID) {
			return errInvalid
		}
		if err := worktree.DiscardPackStages(
			filepath.Join(s.Home, "subagents", row.SubagentID),
			filesPart,
		); err != nil {
			return err
		}
		var r receipt
		if err := decode(row.ReturnJSON, &r); err != nil {
			return err
		}
		if r.SettledAt == nil || r.Retry {
			return nil
		}
	}
	return os.RemoveAll(filepath.Join(s.Home, returnStageRoot, id))
}

func (s *Source) releasePendingInputs(ctx context.Context, logger *slog.Logger) error {
	rows, err := s.DB.DelegationInputsToRelease(ctx)
	if err != nil {
		return err
	}
	for i := range rows {
		key := "release/" + rows[i].DelegationID
		if !s.retry.ready(key, s.Now()) {
			continue
		}
		err := s.releaseInputs(ctx, &rows[i])
		if ctx.Err() != nil {
			return ctx.Err()
		}
		s.retry.record(ctx, logger, key, s.Now(), err)
	}
	return nil
}

func (t *Target) Maintain(ctx context.Context, s *Source, logger *slog.Logger) {
	inputs := time.NewTicker(10 * time.Second)
	defer inputs.Stop()
	prune := time.NewTicker(time.Hour)
	defer prune.Stop()
	retire := func() {
		if err := t.retention(ctx, logger); err != nil {
			logger.WarnContext(ctx, "Cannot retire expired delegations", "error", err)
		}
	}
	retire()
	for {
		select {
		case <-ctx.Done():
			return
		case <-inputs.C:
			if s.retry.ready("release-list", s.Now()) {
				err := s.releasePendingInputs(ctx, logger)
				s.retry.record(ctx, logger, "release-list", s.Now(), err)
			}
		case <-prune.C:
			retire()
		}
	}
}

func (t *Target) retention(ctx context.Context, logger *slog.Logger) error {
	rows, err := t.DB.TargetDelegations(ctx)
	if err != nil {
		return err
	}
	seen := map[string]error{}
	for i := range rows {
		row := &rows[i]
		if t.AccountLink == nil || row.SourceUnlinkedAt != "" {
			continue
		}
		source := row.SourceComputerID
		if _, ok := seen[source]; !ok {
			lookup, cancel := context.WithTimeout(ctx, 5*time.Second)
			seen[source] = t.AccountLink(lookup, source)
			cancel()
		}
		if errors.Is(seen[source], computers.ErrNotFound) {
			next := *row
			next.SourceUnlinkedAt = timestamp(t.Now())
			next.UpdatedAt = next.SourceUnlinkedAt
			err := t.DB.SaveTargetDelegation(ctx, row, &next)
			if !errors.Is(err, store.ErrDelegationConflict) {
				t.retry.record(ctx, logger, "unlink/"+source+"/"+row.DelegationID, t.Now(), err)
			}
		}
	}
	cutoff := t.Now().Add(-14 * 24 * time.Hour)
	expired, err := t.DB.ExpiredTargetDelegations(ctx, cutoff)
	if err != nil {
		return err
	}
	for i := range expired {
		row := &expired[i]
		key := "retire/" + row.SourceComputerID + "/" + row.DelegationID
		err := t.retire(ctx, row, logger)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		t.retry.record(ctx, logger, key, t.Now(), err)
	}
	return t.DB.PruneSourceDelegations(ctx, cutoff)
}

func (t *Target) retire(ctx context.Context, row *store.TargetDelegation, logger *slog.Logger) error {
	if !validID.MatchString(row.SourceComputerID) || !validID.MatchString(row.DelegationID) {
		return errInvalid
	}
	unlock, err := t.locks.acquire(ctx, row.SourceComputerID+"/"+row.DelegationID)
	if err != nil {
		return err
	}
	defer unlock()
	e, err := t.load(ctx, row.SourceComputerID, row.DelegationID)
	if err != nil {
		return err
	}
	if e.row.UpdatedAt != row.UpdatedAt {
		return nil
	}
	// Expiry is the last attempt. Git problems must not retain private results indefinitely.
	if err := t.dropPins(ctx, e); err != nil {
		logger.WarnContext(ctx, "Cannot release expired delegation pins", "delegation_id", row.DelegationID)
	}
	if err := os.RemoveAll(t.directory(e)); err != nil {
		return err
	}
	return t.DB.DeleteExpiredTargetDelegation(ctx, row)
}

// Only interrupted uploads are temporary. Accepted parts remain under journal ownership.
func (t *Target) discardInterruptedUploads(e *entry) error {
	if !validID.MatchString(e.row.SourceComputerID) || !validID.MatchString(e.row.DelegationID) {
		return errInvalid
	}
	dir := t.directory(e)
	if err := errors.Join(worktree.DiscardPackStages(dir, filesPart),
		worktree.DiscardPackStages(filepath.Join(dir, outputDir), collectedDir)); err != nil {
		return err
	}
	files, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, file := range files {
		if !strings.HasPrefix(file.Name(), ".incoming-") {
			continue
		}
		path := filepath.Join(dir, file.Name())
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}
