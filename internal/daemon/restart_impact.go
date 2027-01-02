package daemon

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/automation"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/monitor"
	"github.com/compozy/compozy/internal/redact"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/terminal"
	"github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/workspace"
)

const (
	restartImpactEnds   = "ends"
	restartInputKind    = "input"
	restartTerminalKind = "terminal"
)

type impactRecord struct {
	contract.RestartImpactItem
	profile, reason     string
	claimed             bool
	turnSession, turnID string
}

func (r impactRecord) visible(scope tools.Scope) bool {
	if !scope.AllProfiles && scope.ProfileID != r.profile {
		return false
	}
	if scope.WorkspaceID != "" && scope.WorkspaceID != r.WorkspaceID {
		return false
	}
	if scope.Operator && !scope.AgentShell && scope.RemoteCaller == nil {
		return true
	}
	if scope.WorkspaceID == "" || scope.ProfileID == "" {
		return false
	}
	if r.Kind == restartTerminalKind || r.Kind == "monitor" || r.Kind == "permission" || r.Kind == "question" {
		return scope.SessionID != "" && r.SessionID == scope.SessionID
	}
	return true
}

func projectImpact(rows []impactRecord, scope tools.Scope) contract.RestartImpact {
	result := contract.RestartImpact{Items: []contract.RestartImpactItem{}, WaitsFor: []contract.RestartWait{}}
	slices.SortFunc(
		rows,
		func(a, b impactRecord) int { return cmp.Or(cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.ID, b.ID)) },
	)
	counts := map[contract.RestartImpactEffect]*int{
		"continues":       &result.Counts.Continues,
		"reopens":         &result.Counts.Reopens,
		restartImpactEnds: &result.Counts.Ends,
		"comes_back":      &result.Counts.ComesBack,
	}
	for _, r := range rows {
		if !r.visible(scope) {
			result.Hidden.Items++
			continue
		}
		r.Label = redact.String(r.Label)
		if r.reason != "" {
			result.WaitsFor = append(
				result.WaitsFor,
				contract.RestartWait{
					Reason:        contract.RestartWaitReason(r.reason),
					Label:         r.Label,
					SessionID:     r.SessionID,
					WorkspaceID:   r.WorkspaceID,
					SessionName:   r.SessionName,
					WorkspaceName: r.WorkspaceName,
				},
			)
		}
		if count := counts[r.Effect]; count != nil {
			*count++
			if *count > 20 {
				result.Truncated = true
				continue
			}
			result.Items = append(result.Items, r.RestartImpactItem)
		}
	}
	return result
}

func (d *Daemon) RestartImpact(ctx context.Context, scope tools.Scope) (contract.RestartImpact, error) {
	rows, err := d.restartImpactRows(ctx, nil, true)
	if err != nil {
		return contract.RestartImpact{}, err
	}
	result := projectImpact(rows, scope)
	if d.IsDraining() {
		result.WaitsFor = append(result.WaitsFor, contract.RestartWait{Reason: "drain_active", Label: "drain"})
	}
	return result, nil
}

func restartItem(profile, ws, sid, kind, id, label, effect, reason string) impactRecord {
	row := impactRecord{profile: profile, reason: reason}
	row.Kind, row.ID, row.SessionID, row.WorkspaceID = kind, id, sid, ws
	row.Label, row.Effect = label, contract.RestartImpactEffect(effect)
	return row
}

func (d *Daemon) restartImpactRows(
	ctx context.Context,
	schedule *store.ScheduledRestart,
	names bool,
) ([]impactRecord, error) {
	d.mu.Lock()
	sessions, registry, terms, automations, loops := d.sessions, d.registry, d.terminals, d.automation, d.loops
	workspaces := d.workspaceResolver
	var profiles session.ProfileNameResolver
	if d.profiles != nil {
		profiles = d.profiles
	}
	d.mu.Unlock()
	var rows []impactRecord
	byID := make(map[string]*session.Info)

	if sessions != nil {
		rows = liveSessionImpact(sessions.List(), byID, schedule == nil)
		work, err := pendingWorkImpact(ctx, registry, sessions, byID)
		if err != nil {
			return nil, err
		}
		rows = append(rows, work...)
	}
	other, err := runtimeImpact(ctx, registry, loops, automations, schedule == nil, names)
	if err != nil {
		return nil, err
	}
	rows = append(rows, other...)
	if terms != nil {
		rows = append(rows, d.liveTerminalImpact(terms.LiveTerminals(), schedule)...)
	}
	// Scheduling needs only the wait reasons. Never load project configuration under the admission lease.
	if schedule == nil {
		applyRestartPolicy(ctx, rows, byID, workspaces, profiles)
	}
	if names && len(rows) > 0 {
		if err := addImpactNames(ctx, registry, rows, byID); err != nil {
			return nil, err
		}
	}
	return rows, nil
}

func applyRestartPolicy(
	ctx context.Context, rows []impactRecord, byID map[string]*session.Info,
	resolver workspace.RuntimeResolver, profiles session.ProfileNameResolver,
) {
	type owner struct{ workspaceID, profileID string }
	allowed := make(map[owner]bool)
	for i := range rows {
		row := &rows[i]
		key := owner{row.WorkspaceID, cmp.Or(row.profile, store.DefaultProfileID)}
		if row.turnSession != "" {
			// A Loop, automation or subagent can own work that has not entered a turn yet.
			info := byID[row.turnSession]
			if info == nil || !info.Prompting || row.turnID != "" && row.turnID != info.ActiveTurnID {
				continue
			}
			key = owner{info.WorkspaceID, cmp.Or(info.ProfileID, store.DefaultProfileID)}
		} else if row.Kind != store.RestartItemTurn || row.claimed {
			// A committed claim already belongs to queue recovery.
			continue
		}
		if _, found := allowed[key]; !found {
			allowed[key] = restartAutoContinue(ctx, resolver, profiles, key.workspaceID, key.profileID)
		}
		if !allowed[key] {
			row.Effect = restartImpactEnds
		}
	}
}

func restartAutoContinue(
	ctx context.Context, resolver workspace.RuntimeResolver, profiles session.ProfileNameResolver,
	ref, profileID string,
) bool {
	if ref == "" || workspace.ParseRef(ref).Kind == workspace.RefUser {
		user, ok := resolver.(workspace.UserRuntimeResolver)
		if !ok {
			return false
		}
		resolved, err := user.ResolveUser(ctx, profileID)
		return err == nil && resolved.Config.Session.Restart.AutoContinue
	}
	if profileID == store.DefaultProfileID {
		profiles = nil
	}
	resolved, err := resolveRuntimeProfileWorkspace(ctx, resolver, profiles, ref, profileID)
	return err == nil && resolved.ArchivedAt == nil && resolved.Config.Session.Restart.AutoContinue
}

func addImpactNames(ctx context.Context, registry Registry, rows []impactRecord, byID map[string]*session.Info) error {
	names := map[string]string{}
	if registry != nil {
		workspaces, err := registry.ListWorkspaces(ctx)
		if err != nil {
			return err
		}
		for _, ws := range workspaces {
			names[ws.ID] = redact.String(ws.Name)
		}
	}
	for i := range rows {
		row := &rows[i]
		row.WorkspaceName = names[row.WorkspaceID]
		if parent := byID[row.SessionID]; parent != nil && parent.ProfileID == row.profile &&
			parent.WorkspaceID == row.WorkspaceID {
			row.SessionName = redact.String(parent.Name)
		} else if row.Kind == restartInputKind || row.Kind == store.RestartItemTurn {
			row.SessionName = redact.String(row.Label)
		}
	}
	return nil
}

func liveSessionImpact(infos []*session.Info, byID map[string]*session.Info, includePending bool) []impactRecord {
	var rows []impactRecord
	for _, info := range infos {
		byID[info.ID] = info
		if info.Prompting {
			rows = append(rows, restartItem(
				info.ProfileID, info.WorkspaceID, info.ID, store.RestartItemTurn, cmp.Or(info.ActiveTurnID, info.ID),
				info.Name, "continues", "running_turn",
			))
		}
		if !includePending {
			continue
		}
		for _, pending := range info.PendingInteractions {
			kind, effect := "question", "reopens"
			if pending.Kind == store.PendingInteractionKindPermission {
				kind, effect = "permission", restartImpactEnds
			}
			rows = append(
				rows,
				restartItem(
					info.ProfileID,
					info.WorkspaceID,
					info.ID,
					kind,
					pending.InteractionID,
					pending.Title,
					effect,
					"",
				),
			)
		}
	}

	return rows
}

func pendingWorkImpact(
	ctx context.Context,
	registry Registry,
	sessions SessionManager,
	byID map[string]*session.Info,
) ([]impactRecord, error) {
	var rows []impactRecord
	if source, ok := registry.(interface {
		RestartWork(context.Context) ([]store.RestartWork, error)
	}); ok {
		work, err := source.RestartWork(ctx)
		if err != nil {
			return nil, err
		}
		for _, item := range work {
			kind, id, reason := store.RestartItemTurn, item.TurnID, "continuation"
			if id == "" {
				queue, err := sessions.InputQueueSummary(ctx, item.SessionID)
				if err != nil {
					return nil, err
				}
				if queue.RunnableInputs() == 0 {
					continue
				}
				kind, id, reason = restartInputKind, item.SessionID, "queued_input"
			}
			row := restartItem(
				item.ProfileID, item.WorkspaceID, item.SessionID, kind, id, item.Label, "continues", reason,
			)
			row.claimed = item.Claimed
			rows = append(rows, row)
		}
	}
	if source, ok := registry.(interface {
		ListUnfinalizedNative(context.Context) ([]store.SessionSubagent, error)
	}); ok {
		agents, err := source.ListUnfinalizedNative(ctx)
		if err != nil {
			return nil, err
		}
		for i := range agents {
			agent := &agents[i]
			parent := byID[agent.ParentSessionID]
			if parent != nil && agent.Status == store.SubagentStatusRunning &&
				agent.WorkState == store.SubagentWorkStateWorking {
				row := restartItem(
					parent.ProfileID, parent.WorkspaceID, parent.ID, "subagent", agent.ID,
					agent.Title, "continues", "running_subagent",
				)
				if agent.ChildSessionID != nil && agent.PendingTask == nil {
					row.turnSession = *agent.ChildSessionID
				}
				rows = append(rows, row)
			}
		}
	}
	return rows, nil
}

func runtimeImpact(
	ctx context.Context,
	registry Registry,
	loops *loopRuntime,
	automations automationRuntime,
	full, names bool,
) ([]impactRecord, error) {
	var rows []impactRecord

	if source, ok := registry.(interface {
		LoadMonitors(context.Context) ([]monitor.Record, error)
	}); ok && full {
		records, err := source.LoadMonitors(ctx)
		if err != nil {
			return nil, err
		}
		for i := range records {
			record := &records[i]
			m := record.Monitor
			if m.Status == monitor.StatusActive || m.Status == monitor.StatusDelivering {
				rows = append(
					rows,
					restartItem(
						record.ProfileID,
						record.WorkspaceID,
						m.SessionID,
						"monitor",
						m.ID,
						m.Description,
						"reopens",
						"",
					),
				)
			}
		}
	}
	if loops != nil && loops.store != nil {
		claims, err := loops.store.ListExecutionsByStatus(
			ctx,
			[]execution.Status{execution.StatusClaimed, execution.StatusStarting, execution.StatusRunning},
		)
		if err != nil {
			return nil, err
		}
		for i := range claims {
			claim := &claims[i]
			row := restartItem(
				claim.ProfileID, claim.WorkspaceID, claim.SessionID, "loop", claim.ID,
				claim.LoopName, "continues", "loop_claim",
			)
			if claim.LoopRunID != "" {
				row.turnSession = claim.SessionID
			}
			rows = append(rows, row)
		}
	}
	if automations == nil {
		return rows, nil
	}
	running, err := automationImpact(ctx, automations, names)
	if err != nil {
		return nil, err
	}
	return append(rows, running...), nil
}

func automationImpact(ctx context.Context, automations automationRuntime, names bool) ([]impactRecord, error) {
	var rows []impactRecord

	runs, err := automations.ListRuns(
		ctx,
		automation.RunQuery{
			Status:        automation.RunRunning,
			AllWorkspaces: true,
			ReadScope:     store.ReadScope{AllProfiles: true},
		},
	)
	if err != nil {
		return nil, err
	}
	jobNames := map[string]string{}
	if names && len(runs) > 0 {
		jobs, err := automations.Jobs(ctx)
		if err != nil {
			return nil, err
		}
		for i := range jobs {
			jobNames[jobs[i].ID] = jobs[i].Name
		}
	}
	for i := range runs {
		run := &runs[i]
		ws := ""
		if run.WorkspaceID != nil {
			ws = *run.WorkspaceID
		}
		row := restartItem(
			run.ProfileID, ws, run.SessionID, "automation", run.ID, jobNames[run.JobID], "continues", "automation_run",
		)
		if run.QueueSessionID == "" || run.TurnID != "" {
			row.turnSession, row.turnID = run.SessionID, run.TurnID
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func (d *Daemon) liveTerminalImpact(items []terminal.Info, schedule *store.ScheduledRestart) []impactRecord {
	d.mu.Lock()
	relaunch := d.config.Terminal.Relaunch
	d.mu.Unlock()
	var rows []impactRecord
	now := d.now()
	var last time.Time
	for _, item := range items {
		if item.LastOperatorInputAt.After(last) {
			last = item.LastOperatorInputAt
		}
	}
	wait := now.Before(last.Add(typingGrace))
	if schedule != nil && schedule.Revision > 0 {
		wait = d.typing.wait(schedule, now, last)
	}
	for _, item := range items {
		if schedule != nil && !wait {
			break
		}
		item.Restartable = item.Restartable && relaunch
		row := terminalImpact(item)
		if wait && now.Before(item.LastOperatorInputAt.Add(typingGrace)) {
			row.reason = "terminal_typing"
		}
		rows = append(rows, row)
	}
	return rows
}

func terminalImpact(item terminal.Info) impactRecord {
	sid := ""
	if item.Owner != nil {
		sid = item.Owner.SessionID
	}
	label := item.Title
	if item.Foreground != nil {
		label = cmp.Or(item.Foreground.Command, label)
	}
	if item.Restartable {
		return restartItem(item.ProfileID, item.WS, sid, restartTerminalKind, string(item.ID), label, "comes_back", "")
	}
	return restartItem(item.ProfileID, item.WS, sid, restartTerminalKind, string(item.ID), label, restartImpactEnds, "")
}

func (n *daemonNativeTools) restartImpact(
	ctx context.Context,
	scope tools.Scope,
	_ tools.CallRequest,
) (tools.ToolResult, error) {
	result, err := n.deps.RestartImpact(ctx, scope)
	if err != nil {
		return tools.ToolResult{}, err
	}
	return structuredResult(result, "Restart impact")
}
