package session

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"sync"

	"github.com/compozy/compozy/internal/store"
)

// restartResumeConcurrency bounds how many interrupted sessions resume at once after a restart.
// Each resume starts a provider process, so the pool trades restart time against host load.
const restartResumeConcurrency = 4

// restartWithheldLogLimit bounds the session IDs of the line that reports withheld restarts.
const restartWithheldLogLimit = 5

// restartResumeItem is one interrupted session and the earlier items that must settle first.
type restartResumeItem struct {
	id    string
	after []int
}

// admitRestartResumes drops the sessions that this boot must not resume. A stopped session without a
// reason looks like lost work, so one line names the withheld sessions.
func (m *Manager) admitRestartResumes(ctx context.Context, infos []*Info, blocked *CheckpointResumeFilter) []*Info {
	var withheld []string
	resumable := slices.DeleteFunc(slices.Clone(infos), func(info *Info) bool {
		if info == nil || !blocked.blocks(ctx, info.ID) {
			return false
		}
		if info.StopReason == store.StopShutdown {
			blocked.markUnrecovered(info.ID)
			if !blocked.moved[info.ID] && !blocked.restartSettled(info.ID) {
				withheld = append(withheld, info.ID)
			}
		}
		return true
	})
	if len(withheld) > 0 {
		m.logger.WarnContext(ctx, "session: restart recovery withheld", "sessions", len(withheld),
			"session_ids", withheld[:min(len(withheld), restartWithheldLogLimit)],
			"reason", "checkpoint_recovery_incomplete")
	}
	return resumable
}

// planRestartResumes orders interrupted public sessions for the bounded resume pool. Parents come
// before their children and always-on instance mains before other sessions of the same depth.
// A child waits for its parent, and sessions sharing a worktree keep their serial order, because
// both pairs contend on the same owner state. Every dependency points to an earlier item.
func planRestartResumes(infos []*Info) []restartResumeItem {
	candidates := make([]*Info, 0, len(infos))
	for _, info := range infos {
		if info == nil || info.ReplacedBySessionID != "" ||
			!restartResumeOwns(info.Type, info.Lineage) || info.StopReason != store.StopShutdown {
			continue
		}
		candidates = append(candidates, info)
	}
	return orderRestartResumes(candidates)
}

func orderRestartResumes(candidates []*Info) []restartResumeItem {
	byID := make(map[string]*Info, len(candidates))
	for _, info := range candidates {
		byID[info.ID] = info
	}
	depths := make(map[string]int, len(candidates))
	for _, info := range candidates {
		depths[info.ID] = restartResumeDepth(info, byID)
	}
	slices.SortStableFunc(candidates, func(a, b *Info) int {
		if order := cmp.Compare(depths[a.ID], depths[b.ID]); order != 0 {
			return order
		}
		return cmp.Compare(restartResumeRank(a), restartResumeRank(b))
	})
	indexes := make(map[string]int, len(candidates))
	lastInWorktree := make(map[string]int)
	items := make([]restartResumeItem, 0, len(candidates))
	for index, info := range candidates {
		item := restartResumeItem{id: info.ID}
		if parent, ok := indexes[restartResumeParent(info)]; ok {
			item.after = append(item.after, parent)
		}
		if worktree := strings.TrimSpace(info.WorktreeID); worktree != "" {
			if previous, ok := lastInWorktree[worktree]; ok && !slices.Contains(item.after, previous) {
				item.after = append(item.after, previous)
			}
			lastInWorktree[worktree] = index
		}
		indexes[info.ID] = index
		items = append(items, item)
	}
	return items
}

func restartResumeOwns(sessionType Type, lineage *store.SessionLineage) bool {
	return sessionType == SessionTypeUser || (sessionType == SessionTypeSpawned && lineage != nil &&
		lineage.SpawnRole != store.SubagentSpawnRole && !IsInternalSpawnRole(lineage.SpawnRole))
}

// Waiting sessions reopen their captured binding without continuing a completed turn.
// Delegates have their own recovery path and can settle before their parent resumes.
func (m *Manager) restartWaitingSessions(ctx context.Context, infos []*Info) map[string]bool {
	waiting := make(map[string]bool)
	var parents []string
	for _, info := range infos {
		if info == nil || info.StopReason != store.StopShutdown || m.restartBoot.stopped(info.UpdatedAt) {
			continue
		}
		if info.Type == SessionTypeUser && info.InstanceID != "" {
			waiting[info.ID] = true
		}
		if info.ArchivedAt != nil || info.ReplacedBySessionID != "" || !restartResumeOwns(info.Type, info.Lineage) {
			continue
		}
		if m.inputQueue != nil && !waiting[info.ID] {
			if entry, ready, err := m.inputQueue.PeekNext(ctx, info.ID); err != nil {
				m.logger.WarnContext(
					ctx,
					"session: cannot read queued input during restart",
					"session_id",
					info.ID,
					"error",
					err,
				)
			} else if ready && entry.QuotaWait == nil {
				// The quota gate alone can release a replay when the provider pool opens.
				waiting[info.ID] = true
			}
		}
		if !waiting[info.ID] {
			parents = append(parents, info.ID)
		}
		parent := restartResumeParent(info)
		if parent == "" {
			continue
		}
		child, creator, err := m.restartWaitingChild(ctx, info)
		if err != nil {
			m.logger.WarnContext(ctx, "session: child restart eligibility unavailable", "session_id", info.ID,
				"parent_session_id", parent, "error", err)
			continue
		}
		if child {
			waiting[info.ID] = true
		}
		if creator {
			waiting[parent] = true
		}
	}
	m.markWaitingSubagentParents(ctx, parents, waiting)
	return waiting
}

func (m *Manager) markWaitingSubagentParents(ctx context.Context, parents []string, waiting map[string]bool) {
	service, ok := m.subagentService().(*subagentService)
	if !ok || len(parents) == 0 {
		return
	}
	ids, err := service.store.ListWaitingSubagentParents(ctx, parents)
	if err != nil {
		m.logger.WarnContext(ctx, "session: cannot identify parents waiting for subagents", "error", err)
		return
	}
	for _, id := range ids {
		waiting[id] = true
	}
}

func (m *Manager) restartWaitingChild(ctx context.Context, info *Info) (child, creator bool, err error) {
	meta, err := m.readMetaWithContext(ctx, info.ID)
	if err != nil {
		return false, false, err
	}
	// A completed turn can still owe its creator a queue decision. Supervision
	// retries it after recovery, when monitor coverage is available again.
	if retry := meta.EarlyStopRetry; retry.Boundary != nil && earlyStopRetryMatches(info, retry) {
		reason, err := m.restartSkipReason(ctx, &meta, *retry.Boundary)
		if err != nil || (reason != "" && reason != restartParentStoppedReason) {
			return false, false, err
		}
		// Only a governed worker can require its parent to resume. Provenance
		// identifies an alarm recipient without granting control of its runtime.
		return true, reason == restartParentStoppedReason, nil
	}
	if info.Type != SessionTypeSpawned || !info.Lineage.AutoStopOnParent ||
		info.Lineage.TTLExpiresAt == nil || !info.Lineage.TTLExpiresAt.After(m.now()) {
		return false, false, nil
	}
	checkpoint, pending, err := m.pendingRestartCheckpoint(ctx, &meta)
	if err != nil || !pending {
		return false, false, err
	}
	reason, err := m.restartSkipReason(ctx, &meta, checkpoint)
	return false, reason == restartParentStoppedReason, err
}

func restartResumeParent(info *Info) string {
	if info == nil || info.Lineage == nil {
		return ""
	}
	return strings.TrimSpace(info.Lineage.ParentSessionID)
}

// restartResumeDepth counts interrupted ancestors; the bound keeps a corrupt lineage cycle finite.
func restartResumeDepth(info *Info, byID map[string]*Info) int {
	depth := 0
	for current := byID[restartResumeParent(info)]; current != nil && depth < len(byID); depth++ {
		current = byID[restartResumeParent(current)]
	}
	return depth
}

func restartResumeRank(info *Info) int {
	if strings.TrimSpace(info.InstanceID) != "" {
		return 0
	}
	return 1
}

// runRestartResumes runs resume for every item with at most limit in flight, starting an item only
// after the items it depends on have settled. A failed resume still settles its item: the session
// stays stopped for the operator and its dependents proceed, as in the former serial loop.
// Cancellation stops new starts and waits for the resumes already running.
func runRestartResumes(
	ctx context.Context,
	items []restartResumeItem,
	limit int,
	resume func(context.Context, string),
) error {
	limit = max(limit, 1)
	started := make([]bool, len(items))
	settled := make([]bool, len(items))
	completions := make(chan int, len(items))
	var workers sync.WaitGroup
	running, remaining := 0, len(items)
	for remaining > 0 {
		for index := 0; index < len(items) && running < limit && ctx.Err() == nil; index++ {
			if started[index] || !restartResumeReady(items[index], settled) {
				continue
			}
			started[index] = true
			running++
			workers.Go(func() {
				resume(ctx, items[index].id)
				completions <- index
			})
		}
		if running == 0 {
			break
		}
		index := <-completions
		settled[index] = true
		running--
		remaining--
	}
	workers.Wait()
	return ctx.Err()
}

func restartResumeReady(item restartResumeItem, settled []bool) bool {
	for _, dependency := range item.after {
		if !settled[dependency] {
			return false
		}
	}
	return true
}
