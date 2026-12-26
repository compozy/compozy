package session

import (
	"context"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/fileutil"
	"github.com/compozy/compozy/internal/sessionprocess"
	"github.com/compozy/compozy/internal/store"
)

type checkoutOwner struct {
	info      *Info
	cwd       string
	leaderPID int
}

// Restrict disclosure only after the daemon-wide scan has identified every conflict.
func (m *Manager) checkCheckoutIsolation(
	ctx context.Context, sid, root string, since time.Time, access CheckpointAccess,
) ([]CheckpointConflict, bool, error) {
	scope, err := fileutil.CanonicalExistingDirectoryExact(root)
	if err != nil {
		return nil, false, ErrRewindCheckoutUnavailable
	}
	owners, hidden, err := m.checkoutOwners(ctx, nil)
	if err != nil {
		return nil, false, err
	}
	target, ok := owners[sid]
	if !ok || m.checkpoints == nil || m.checkpoints.history == nil {
		return nil, true, nil
	}

	activity, missing, err := m.checkoutHistory(ctx, sid, scope, since, owners)
	if err != nil {
		return nil, false, err
	}
	processes, unknown := m.checkoutProcesses(ctx, scope, target)
	hidden = hidden || unknown || missing
	for id, overlaps := range processes {
		// Only the active leader and its attached tools can pass the preflight.
		// A retained process still belongs to the target after it changes directory.
		if _, known := owners[id]; id == sid || (overlaps && !known) {
			hidden = true
		}
	}

	var conflicts []CheckpointConflict
	for _, id := range slices.Sorted(maps.Keys(owners)) {
		if id == sid {
			continue
		}
		other := owners[id]
		if !other.conflictsWith(target, scope, since, activity[id], processes) {
			continue
		}
		if !other.visibleTo(target, access) {
			hidden = true
			continue
		}
		conflicts = append(conflicts, CheckpointConflict{
			SessionID: id, Title: other.info.Name, State: string(other.info.State),
		})
	}
	return conflicts, hidden, ctx.Err()
}

func (m *Manager) checkoutHistory(
	ctx context.Context, sid, scope string, since time.Time, owners map[string]checkoutOwner,
) (map[string][]store.CheckoutActivity, bool, error) {
	// The store computes write evidence relative to the supplied baseline.
	history, err := m.checkpoints.history.ListCheckoutActivity(ctx, since)
	if err != nil {
		return nil, false, err
	}
	activity := make(map[string][]store.CheckoutActivity)
	hidden := false
	for _, row := range history {
		if row.SessionID != sid && CheckoutPathsOverlap(scope, row.CheckoutRoot) {
			activity[row.SessionID] = append(activity[row.SessionID], row)
			if _, exists := owners[row.SessionID]; !exists && (row.WriterOpen || !row.ReadOnlyProven) {
				hidden = true
			}
		}
	}
	// An earlier record distinguishes a tracked, idle child from an unknown binding.
	for id, owner := range owners {
		if !owner.childOf(owners[sid]) || !CheckoutPathsOverlap(scope, owner.cwd) || owner.tracked(activity[id]) {
			continue
		}
		prior, err := m.checkpoints.history.ListCheckoutActivity(ctx, time.Time{})
		if err != nil {
			return nil, false, err
		}
		for _, row := range prior {
			if row.LastTurnAt.Before(since) && row.CheckoutRoot == owners[row.SessionID].cwd {
				activity[row.SessionID] = append(activity[row.SessionID], row)
			}
		}
		break
	}
	return activity, hidden, nil
}

func (o checkoutOwner) tracked(history []store.CheckoutActivity) bool {
	for _, row := range history {
		if row.CheckoutRoot == o.cwd {
			return true
		}
	}
	return false
}

func (o checkoutOwner) childOf(target checkoutOwner) bool {
	lineage := o.info.Lineage
	return (isSideLineage(lineage) || isSubagentLineage(lineage)) &&
		lineage.ParentSessionID == target.info.ID && o.sameScope(target)
}

func (o checkoutOwner) sameScope(target checkoutOwner) bool {
	return o.info.WorkspaceID == target.info.WorkspaceID &&
		normalizeCreateProfileID(o.info.ProfileID) == normalizeCreateProfileID(target.info.ProfileID)
}

func (o checkoutOwner) visibleTo(target checkoutOwner, access CheckpointAccess) bool {
	return o.info.Type != SessionTypeTriage && o.sameScope(target) &&
		(access.CanReadSession == nil || access.CanReadSession(o.info.ID))
}

func (o checkoutOwner) conflictsWith(
	target checkoutOwner, scope string, since time.Time, history []store.CheckoutActivity, processes map[string]bool,
) bool {
	overlap := CheckoutPathsOverlap(scope, o.cwd)
	for _, row := range history {
		if row.WriterOpen || row.LastTurnAt.IsZero() {
			return true
		}
		if !row.LastTurnAt.Before(since) {
			if !row.ReadOnlyProven {
				return true
			}
			overlap = true
		}
	}
	// A verdict-only session, such as an automatic title child, has no provider tools
	// or hosted MCP. Its process cannot change the checkout, even while it runs.
	if o.info.VerdictOnly {
		return false
	}
	processOverlaps, live := processes[o.info.ID]
	if processOverlaps {
		return true
	}
	if !overlap {
		return false
	}
	// An archived owner is inert only after its runtime and writers have stopped.
	// Retained writes at or after the baseline still block above.
	if !live && o.info.ArchivedAt != nil && o.info.State == StateStopped && o.idle() {
		return false
	}
	return !o.childOf(target) || live || !o.tracked(history) || !o.idle()
}

func (o checkoutOwner) idle() bool {
	info := o.info
	return (info.State == StateStopped || info.State == StateActive) &&
		!info.Prompting && info.ActiveTurnID == "" && !info.PendingPermission && len(info.PendingInteractions) == 0 &&
		!info.StopVerificationFailed && info.RuntimeStatus != RuntimeStatusBinding &&
		info.RuntimeStatus != RuntimeStatusRecovering && info.RuntimeStatus != RuntimeStatusReconfiguring
}

// Keep owners with a live process even if its current directory is no longer the session directory.
func (m *Manager) checkoutProcesses(
	ctx context.Context, scope string, target checkoutOwner,
) (map[string]bool, bool) {
	if m.checkpoints.liveProcesses == nil {
		return nil, true
	}
	snapshot, err := m.scanCheckoutProcesses(ctx)
	if err != nil || !snapshot.Supported || snapshot.Incomplete {
		return nil, true
	}
	return checkoutProcessOwners(scope, target, snapshot.Processes)
}

func (m *Manager) scanCheckoutProcesses(ctx context.Context) (sessionprocess.Snapshot, error) {
	snapshot, err := m.checkpoints.liveProcesses(ctx)
	if err != nil {
		err = fmt.Errorf("session: scan checkout processes: %w", err)
	}
	if err != nil || !snapshot.Supported || snapshot.Incomplete {
		m.logger.WarnContext(ctx, "session.checkpoint.process_scan_failed",
			"supported", snapshot.Supported, "incomplete", snapshot.Incomplete, "error", err)
	}
	return snapshot, err
}

// A process in an ancestor directory has no checkout binding from its CWD alone.
func processInsideCheckout(scope, cwd string) bool {
	resolved, err := checkoutPath(cwd)
	if err != nil {
		return true
	}
	inside, err := fileutil.PathWithinRoot(scope, resolved)
	return err != nil || inside
}

// Stop must remove the target's ACP leader and its attached tools before the final scan.
// A retained process cannot qualify from an old snapshot after the live binding disappears.
func (o checkoutOwner) ownsRuntimeProcess(p *sessionprocess.Process) bool {
	return o.leaderPID > 0 && o.info.State == StateActive && p.Owner.Live &&
		p.Owner.SessionID == o.info.ID && p.Owner.LeaderPID == o.leaderPID &&
		(p.PID == o.leaderPID || p.IsTool())
}

func checkoutProcessOwners(
	scope string, target checkoutOwner, processes []sessionprocess.Process,
) (map[string]bool, bool) {
	owners := make(map[string]bool)
	hidden := false
	for i := range processes {
		process := &processes[i]
		if process.Zombie || target.ownsRuntimeProcess(process) {
			continue
		}
		overlap := processInsideCheckout(scope, process.CWD)
		sid := process.Owner.SessionID
		if sid == "" {
			hidden = hidden || overlap
			continue
		}
		owners[sid] = owners[sid] || overlap
	}
	return owners, hidden
}

func (m *Manager) checkoutOwners(
	ctx context.Context, only map[string]bool,
) (map[string]checkoutOwner, bool, error) {
	rows, err := m.checkoutInventory(ctx)
	if err != nil {
		return nil, false, err
	}
	owners := make(map[string]checkoutOwner, len(rows))
	for _, live := range m.activeSessions() {
		if only != nil && !only[live.ID] {
			continue
		}
		live.mu.RLock()
		owner := checkoutOwner{info: live.infoLocked(), cwd: live.CWD}
		if live.process != nil {
			owner.leaderPID = live.process.PID
		}
		live.mu.RUnlock()
		m.projectPendingSessionStart(owner.info)
		owners[owner.info.ID] = owner
	}
	hidden := false
	for id, row := range rows {
		if err := ctx.Err(); err != nil {
			return nil, false, err
		}
		if _, ok := owners[id]; ok || (only != nil && !only[id]) {
			continue
		}
		owner, err := m.storedCheckoutOwner(ctx, id, row)
		if err != nil {
			// Unreadable metadata cannot prove checkout or disclosure eligibility.
			hidden = true
			continue
		}
		owners[id] = owner
	}
	for id, owner := range owners {
		cwd, err := checkoutPath(owner.cwd)
		if err != nil {
			hidden = true
			delete(owners, id)
			continue
		}
		owner.cwd = cwd
		owners[id] = owner
	}
	return owners, hidden, nil
}

func (m *Manager) storedCheckoutOwner(ctx context.Context, id string, row *store.SessionInfo) (checkoutOwner, error) {
	// Reuse the inventory's file-identity cache. Always prove ownership with the current catalog row.
	meta, err := m.readInventoryMetadata(id)
	if err != nil {
		return checkoutOwner{}, err
	}
	if meta.ID != id {
		return checkoutOwner{}, ErrSessionNotFound
	}
	if row != nil {
		if err := row.BindCatalogMetadata(ctx, m.creationStore, &meta); err != nil {
			return checkoutOwner{}, err
		}
	}
	info := sessionInfoFromMeta(&meta)
	if row != nil {
		info.ArchivedAt = cloneTimePointer(row.ArchivedAt)
	}
	return checkoutOwner{info: info, cwd: deriveSourceCWD(&meta)}, nil
}

func (m *Manager) checkoutInventory(ctx context.Context) (sessionInventory, error) {
	result := make(sessionInventory)
	if m.sessionCatalog != nil {
		rows, err := m.sessionCatalog.ListSessions(ctx, store.SessionListQuery{
			ReadScope: store.ReadScope{AllProfiles: true}, Archive: store.SessionArchiveInclude,
			IncludeMoveTargets: true, Subagents: childrenInclude,
		})
		if err != nil {
			return nil, err
		}
		for i := range rows {
			result[rows[i].ID] = &rows[i]
		}
		return result, nil
	}
	entries, err := os.ReadDir(m.homePaths.SessionsDir)
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		if entry.IsDir() && !strings.HasPrefix(entry.Name(), sessionDeleteTombstonePrefix) {
			result[entry.Name()] = nil
		}
	}
	return result, nil
}
