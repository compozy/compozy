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
)

type impactRecord struct {
	contract.RestartImpactItem
	profile, workspace, reason string
}

func (r impactRecord) visible(scope tools.Scope) bool {
	if !scope.AllProfiles && scope.ProfileID != r.profile {
		return false
	}
	if scope.WorkspaceID != "" && scope.WorkspaceID != r.workspace {
		return false
	}
	if scope.Operator && !scope.AgentShell && scope.RemoteCaller == nil {
		return true
	}
	if scope.WorkspaceID == "" || scope.ProfileID == "" {
		return false
	}
	if r.Kind == "terminal" || r.Kind == "monitor" || r.Kind == "permission" || r.Kind == "question" {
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
		"continues":  &result.Counts.Continues,
		"reopens":    &result.Counts.Reopens,
		"ends":       &result.Counts.Ends,
		"comes_back": &result.Counts.ComesBack,
	}
	for _, r := range rows {
		if !r.visible(scope) {
			result.Hidden.Items++
			continue
		}
		r.Label = redact.String(cmp.Or(r.Label, r.ID))
		if r.reason != "" {
			result.WaitsFor = append(
				result.WaitsFor,
				contract.RestartWait{
					Reason:    contract.RestartWaitReason(r.reason),
					Label:     r.Label,
					SessionID: r.SessionID,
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
	rows, err := d.restartImpactRows(ctx, nil)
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
	return impactRecord{
		profile:   profile,
		workspace: ws,
		reason:    reason,
		RestartImpactItem: contract.RestartImpactItem{
			Kind:      kind,
			ID:        id,
			SessionID: sid,
			Label:     label,
			Effect:    contract.RestartImpactEffect(effect),
		},
	}
}

func (d *Daemon) restartImpactRows(ctx context.Context, schedule *store.ScheduledRestart) ([]impactRecord, error) {
	d.mu.Lock()
	sessions, registry, terms, automations, loops := d.sessions, d.registry, d.terminals, d.automation, d.loops
	d.mu.Unlock()
	var rows []impactRecord
	if sessions != nil {
		infos := sessions.List()
		byID := make(map[string]*session.Info, len(infos))
		queues, _ := sessions.(interface {
			InputQueueSummary(context.Context, string) (session.InputQueueSummary, error)
		})
		for _, info := range infos {
			byID[info.ID] = info
			if info.Prompting {
				rows = append(
					rows,
					restartItem(
						info.ProfileID,
						info.WorkspaceID,
						info.ID,
						"turn",
						cmp.Or(info.ActiveTurnID, info.ID),
						info.Name,
						"continues",
						"running_turn",
					),
				)
			}
			for _, pending := range info.PendingInteractions {
				kind, effect := "question", "reopens"
				if pending.Kind == store.PendingInteractionKindPermission {
					kind, effect = "permission", "ends"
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
		if source, ok := registry.(interface {
			RestartWork(context.Context) ([]store.RestartWork, error)
		}); ok {
			work, err := source.RestartWork(ctx)
			if err != nil {
				return nil, err
			}
			for _, item := range work {
				if item.TurnID != "" {
					rows = append(
						rows,
						restartItem(
							item.ProfileID,
							item.WorkspaceID,
							item.SessionID,
							"turn",
							item.TurnID,
							item.Label,
							"continues",
							"continuation",
						),
					)
					continue
				}
				if queues != nil {
					queue, err := queues.InputQueueSummary(ctx, item.SessionID)
					if err != nil {
						return nil, err
					}
					if queue.RunnableInputs() == 0 {
						continue
					}
				}
				rows = append(
					rows,
					restartItem(
						item.ProfileID,
						item.WorkspaceID,
						item.SessionID,
						"input",
						item.SessionID,
						item.Label,
						"continues",
						"queued_input",
					),
				)
			}
		}
		if source, ok := registry.(interface {
			ListUnfinalizedNative(context.Context) ([]store.SessionSubagent, error)
		}); ok {
			agents, err := source.ListUnfinalizedNative(ctx)
			if err != nil {
				return nil, err
			}
			for _, agent := range agents {
				parent := byID[agent.ParentSessionID]
				if parent != nil && agent.Status == store.SubagentStatusRunning &&
					agent.WorkState == store.SubagentWorkStateWorking {
					rows = append(
						rows,
						restartItem(
							parent.ProfileID,
							parent.WorkspaceID,
							parent.ID,
							"subagent",
							agent.ID,
							agent.Title,
							"continues",
							"running_subagent",
						),
					)
				}
			}
		}
	}
	if source, ok := registry.(interface {
		LoadMonitors(context.Context) ([]monitor.Record, error)
	}); ok {
		records, err := source.LoadMonitors(ctx)
		if err != nil {
			return nil, err
		}
		for _, record := range records {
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
		for _, claim := range claims {
			rows = append(
				rows,
				restartItem(
					claim.ProfileID,
					claim.WorkspaceID,
					claim.SessionID,
					"loop",
					claim.ID,
					claim.LoopName,
					"continues",
					"loop_claim",
				),
			)
		}
	}
	if automations != nil {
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
		for _, run := range runs {
			ws := ""
			if run.WorkspaceID != nil {
				ws = *run.WorkspaceID
			}
			rows = append(
				rows,
				restartItem(
					run.ProfileID,
					ws,
					run.SessionID,
					"automation",
					run.ID,
					run.JobID,
					"continues",
					"automation_run",
				),
			)
		}
	}
	if terms != nil {
		items := terms.LiveTerminals()
		now := d.now()
		var last time.Time
		for _, item := range items {
			if item.LastOperatorInputAt.After(last) {
				last = item.LastOperatorInputAt
			}
		}
		wait := now.Before(last.Add(typingGrace))
		if schedule != nil {
			wait = d.typing.wait(schedule, now, last)
		}
		for _, item := range items {
			row := terminalImpact(item)
			if wait && now.Before(item.LastOperatorInputAt.Add(typingGrace)) {
				row.reason = "terminal_typing"
			}
			rows = append(rows, row)
		}
	}
	return rows, nil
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
	return restartItem(item.ProfileID, item.WS, sid, "terminal", string(item.ID), label, "ends", "")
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
