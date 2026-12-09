package sessionmove

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
)

func party(computer session.MoveComputer, sessionID string) contract.ComputerMoveParty {
	return contract.ComputerMoveParty{
		ComputerID:   computer.ComputerID,
		ComputerName: computer.Name,
		SessionID:    sessionID,
	}
}

func moveRuntime(runtime session.MoveRuntime) *contract.ComputerMoveRuntime {
	if runtime.Provider == "" {
		return nil
	}
	return &contract.ComputerMoveRuntime{Provider: runtime.Provider, Model: runtime.Model, Fallback: runtime.Fallback}
}

func journalView(row *store.SessionMove) Journal {
	facts := session.ReadMoveJournalFacts(row)
	status := contract.ComputerMoveStatusResponse{
		MoveID:  row.MoveID,
		Phase:   row.Phase,
		Attempt: row.Attempt,
		Source: party(
			session.MoveComputer{ComputerID: row.SourceComputerID, Name: row.SourceComputerName},
			row.SourceSessionID,
		),
		Target: party(
			session.MoveComputer{ComputerID: row.TargetComputerID, Name: row.TargetComputerName},
			row.TargetSessionID,
		),
		Branch:          facts.Git.Branch,
		TargetBranch:    facts.Git.TargetBranch,
		UnpushedCommits: facts.Git.UnpushedCommits,
		StagedFiles:     facts.Git.Staged,
		UnstagedFiles:   facts.Git.Unstaged,
		Bytes:           facts.Bytes,
		Stopped:         PublicWriters(facts.StoppedWriters),
		Runtime:         moveRuntime(facts.Runtime),
		RetainedUntil:   row.RetainedUntil,
		Progress: contract.ComputerMoveProgress{
			MoveID:      row.MoveID,
			Phase:       row.Phase,
			Attempt:     row.Attempt,
			PrepareStep: row.PrepareStep,
			BytesTotal:  facts.Bytes,
		},
		PhaseHistory: []contract.ComputerMovePhaseEntry{
			{Phase: row.Phase, Attempt: row.Attempt, At: row.PhaseEnteredAt, Error: row.ErrorCode},
		},
	}
	status.PendingReason, status.DeadlineAt = row.PendingReason, row.DeadlineAt
	if row.PendingReason == "writers_changed" {
		status.Writers = &contract.ComputerMoveWritersPayload{
			Revision:  row.WritersRevision,
			Current:   PublicWriters(facts.CurrentWriters),
			Confirmed: PublicWriters(facts.ConfirmedWriters),
		}
	}
	if row.Role == store.MoveRoleTarget {
		status.Target.Profile = row.ProfileID
		if row.Phase == store.MovePrepared || row.Phase == store.MoveActive {
			status.Progress.BytesDone = facts.Bytes
		}
		if facts.SetupState != "" {
			status.Setup = &contract.ComputerMoveSetup{State: facts.SetupState}
		}
		if row.Phase == store.MoveActive {
			status.Monitors = &contract.ComputerMoveMonitorResult{
				Recreated: append(
					[]string{},
					facts.MonitorsRecreated...),
				Canceled: append([]string{}, facts.MonitorsCanceled...),
			}
		}
	}
	if row.WorktreeDisposition != "" {
		status.SourceWorktree = &contract.ComputerMoveWorktreePayload{
			Disposition: row.WorktreeDisposition,
			Reason:      row.WorktreeReason,
		}
	}
	if row.ErrorCode != "" {
		status.Error = &contract.ComputerMoveRefusal{
			Code:    row.ErrorCode,
			Message: cmp.Or(row.ErrorMessage, moveMessage(row.ErrorCode, &session.MoveError{Code: row.ErrorCode})),
		}
	}
	// The peer journal carries the source's admitted record and signed decision.
	// Local file locations, device grants and rollback resource paths stay on their owner.
	public := *row
	public.BundlePath, public.GrantJSON, public.SnapshotJSON = "", "", ""
	public.OwnedResourcesJSON, public.SourceSigningJWK = "", ""
	return Journal{Row: public, Facts: status}
}

type journals struct {
	source, target Journal
}

func (j *journals) add(value *Journal) {
	switch value.Row.Role {
	case store.MoveRoleSource:
		j.source = *value
	case store.MoveRoleTarget:
		j.target = *value
	}
}

func (j *journals) status(
	row store.SessionMoveRoute,
	point *checkpoint,
	local string,
	now time.Time,
) contract.ComputerMoveStatusResponse {
	result := point.Facts
	source, target := j.source.Facts, j.target.Facts
	if source.MoveID != "" {
		result = source
	} else if result.MoveID == "" {
		result = target
	}
	if result.MoveID == "" {
		result.MoveID, result.Phase, result.Attempt = row.MoveID, row.Phase, row.Attempt
		result.Source = party(session.MoveComputer{ComputerID: row.SourceComputerID}, row.SourceSessionID)
		result.Target = party(session.MoveComputer{ComputerID: row.TargetComputerID}, "")
	}
	result.PhaseHistory = append([]contract.ComputerMovePhaseEntry{}, point.Facts.PhaseHistory...)
	if source.MoveID != "" {
		appendHistory(&result, source.PhaseHistory[0])
	}
	result.Attempt = max(result.Attempt, row.Attempt)
	if target.MoveID != "" && target.Attempt >= result.Attempt {
		appendHistory(&result, target.PhaseHistory[0])
		result.Target.SessionID = cmp.Or(result.Target.SessionID, target.Target.SessionID)
		result.Target.Profile = target.Target.Profile
		result.Progress = target.Progress
		result.Setup, result.Monitors = target.Setup, target.Monitors
		if target.Runtime != nil {
			result.Runtime = target.Runtime
		}
		if result.Phase == store.MoveExporting &&
			(target.Phase == store.MovePreparing || target.Phase == store.MovePrepared) {
			result.Phase = target.Phase
		}
	}
	mergeMoveProgress(&result, point.Facts.Progress)
	result.Target.Profile = cmp.Or(point.Facts.Target.Profile, result.Target.Profile)
	if row.MoveID != "" {
		result.Controller = "this"
		result.LastAttemptAt, result.NextAttemptAt = row.UpdatedAt, row.NextAttemptAt
	} else {
		latest := j.source.Row
		if j.target.Row.ControllerSeenAt.After(latest.ControllerSeenAt) {
			latest = j.target.Row
		}
		result.Controller = "none"
		if now.Sub(latest.ControllerSeenAt) < controllerTTL && latest.ControllerComputerID != "" {
			result.Controller = "other"
			if latest.ControllerComputerID == local {
				result.Controller = "this"
			}
		}
	}
	return result
}

func mergeMoveProgress(result *contract.ComputerMoveStatusResponse, progress contract.ComputerMoveProgress) {
	result.Attempt = max(result.Attempt, result.Progress.Attempt)
	if result.Progress.Attempt != result.Attempt {
		result.Progress = contract.ComputerMoveProgress{
			MoveID:  result.MoveID,
			Attempt: result.Attempt,
			Phase:   result.Phase,
		}
	}
	if progress.Attempt == result.Attempt {
		result.Progress.BytesDone = max(result.Progress.BytesDone, progress.BytesDone)
		result.Progress.BytesTotal = cmp.Or(progress.BytesTotal, result.Progress.BytesTotal)
	}
}

func appendHistory(status *contract.ComputerMoveStatusResponse, entry contract.ComputerMovePhaseEntry) {
	if !slices.Contains(status.PhaseHistory, entry) {
		status.PhaseHistory = append(status.PhaseHistory, entry)
		slices.SortStableFunc(
			status.PhaseHistory,
			func(a, b contract.ComputerMovePhaseEntry) int { return a.At.Compare(b.At) },
		)
	}
}

func (c *Coordinator) Status(
	ctx context.Context,
	id string,
	localOnly bool,
) (contract.ComputerMoveStatusResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	row, found, err := c.routes.SessionMoveRoute(ctx, id)
	if err != nil {
		return contract.ComputerMoveStatusResponse{}, err
	}
	combined := c.readJournals(ctx, id, row, localOnly)
	if !found && combined.source.Row.MoveID == "" && combined.target.Row.MoveID == "" {
		return contract.ComputerMoveStatusResponse{}, session.ErrMoveNotFound
	}
	point, err := readCheckpoint(row)
	if err != nil {
		return contract.ComputerMoveStatusResponse{}, err
	}
	return combined.status(row, &point, c.peer.Identity().ComputerID, c.now()), nil
}

func (c *Coordinator) readJournals(
	ctx context.Context,
	id string,
	row store.SessionMoveRoute,
	localOnly bool,
) journals {
	var combined journals
	identity := c.peer.Identity()
	if localRow, err := c.peer.Service.Journal(ctx, id); err == nil {
		combined.add(new(journalView(&localRow)))
	}
	if localOnly {
		return combined
	}
	var endpoints []session.MoveComputer
	if row.MoveID != "" {
		endpoints = []session.MoveComputer{{ComputerID: row.SourceComputerID}, {ComputerID: row.TargetComputerID}}
	} else {
		endpoints = c.computerIDs(ctx, identity.ComputerID)
	}
	read := make([]Journal, len(endpoints))
	var requests sync.WaitGroup
	for i, endpoint := range endpoints {
		if endpoint.ComputerID == "" || endpoint.ComputerID == identity.ComputerID {
			continue
		}
		requests.Go(func() {
			value, err := callPeer[Journal](ctx, c.client, endpoint.ComputerID, peerJournal, id, nil)
			if err == nil {
				read[i] = value
			}
		})
	}
	requests.Wait()
	for i := range read {
		combined.add(&read[i])
	}
	return combined
}

func (c *Coordinator) listJournals(ctx context.Context, localOnly bool) map[string]*journals {
	grouped := make(map[string]*journals)
	merge := func(journal *Journal) {
		id := journal.Row.MoveID
		entry := grouped[id]
		if entry == nil {
			entry = &journals{}
			grouped[id] = entry
		}
		entry.add(journal)
	}
	if rows, err := c.peer.Service.ListPeerMoves(ctx); err == nil {
		for i := range rows {
			journal := journalView(&rows[i])
			merge(&journal)
		}
	}
	if !localOnly {
		endpoints := c.computerIDs(ctx, c.peer.Identity().ComputerID)
		read := make([][]Journal, len(endpoints))
		var requests sync.WaitGroup
		for i, endpoint := range endpoints {
			requests.Go(func() {
				rows, err := callPeer[[]Journal](ctx, c.client, endpoint.ComputerID, peerListOpen, "", nil)
				if err == nil {
					read[i] = rows
				}
			})
		}
		requests.Wait()
		for _, rows := range read {
			for i := range rows {
				merge(&rows[i])
			}
		}
	}
	return grouped
}

func (c *Coordinator) List(ctx context.Context, open, localOnly bool) (contract.ComputerMoveListResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	routes, err := c.routes.ListSessionMoveRoutes(ctx)
	if err != nil {
		return contract.ComputerMoveListResponse{}, err
	}
	peers := c.listJournals(ctx, localOnly)
	results := make(map[string]contract.ComputerMoveStatusResponse)
	identity := c.peer.Identity()
	for _, route := range routes {
		if route.Phase == moveRefused || open && terminalPhase(route.Phase) {
			continue
		}
		point, err := readCheckpoint(route)
		if err != nil {
			return contract.ComputerMoveListResponse{}, err
		}
		id := route.MoveID
		combined := peers[id]
		if combined == nil {
			combined = &journals{}
		}
		result := combined.status(route, &point, identity.ComputerID, c.now())
		if !open || !terminalPhase(result.Phase) ||
			result.Phase == store.MoveAborted && route.Phase != store.MoveAborted {
			results[id] = result
		}
		delete(peers, id)
	}
	for id, combined := range peers {
		result := combined.status(store.SessionMoveRoute{}, &checkpoint{}, identity.ComputerID, c.now())
		if result.Phase == store.MoveAborted && predecisionTombstone(combined) {
			continue
		}
		results[id] = result
	}
	moves := make([]contract.ComputerMoveStatusResponse, 0, len(results))
	for _, id := range slices.Sorted(maps.Keys(results)) {
		moves = append(moves, results[id])
	}
	return contract.ComputerMoveListResponse{Moves: moves}, nil
}

func terminalPhase(phase string) bool {
	return phase == store.MoveMoved || phase == store.MoveAborted || phase == store.MoveActive
}

func predecisionTombstone(entry *journals) bool {
	return entry.source.Row.MoveID == "" || entry.target.Row.Phase == store.MoveAborted
}

func (c *Coordinator) Wait(ctx context.Context, id string) (contract.ComputerMoveStatusResponse, error) {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		result, err := c.Status(ctx, id, false)
		cleanupPending := result.SourceWorktree != nil && result.SourceWorktree.Disposition == "pending" &&
			result.Phase == store.MoveMoved
		if err != nil || terminalPhase(result.Phase) && !cleanupPending {
			return result, err
		}
		select {
		case <-ctx.Done():
			return result, ctx.Err()
		case <-tick.C:
		}
	}
}
