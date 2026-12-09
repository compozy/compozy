package core

import (
	"maps"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/observe"
)

// ObserveOverviewPayloadFromView converts the observe read model into the shared payload.
func ObserveOverviewPayloadFromView(view *observe.OverviewView) contract.ObserveOverviewPayload {
	if view == nil {
		return contract.ObserveOverviewPayload{SchemaVersion: contract.ObserveOverviewSchemaVersion}
	}

	return contract.ObserveOverviewPayload{
		SchemaVersion: contract.ObserveOverviewSchemaVersion,
		GeneratedAt:   view.GeneratedAt,
		Attention:     overviewAttentionPayload(view.Attention),
		Today: contract.OverviewTodayPayload{
			RunsCompleted:    view.Today.RunsCompleted,
			RunsFailed:       view.Today.RunsFailed,
			SessionsFinished: view.Today.SessionsFinished,
		},
		Outcomes: overviewOutcomesPayload(view.Outcomes),
		Usage:    overviewUsagePayload(view.Usage),
		Pulse:    overviewPulsePayload(view.Pulse),
		System: contract.OverviewSystemPayload{
			HookRunsToday:     view.System.HookRunsToday,
			HookFailuresToday: view.System.HookFailuresToday,
			RetentionDays:     view.System.RetentionDays,
		},
		Freshness:      overviewFreshnessPayload(view.Freshness),
		SchedulerPause: SchedulerPauseHealthPayloadFromObserve(view.SchedulerPause),
	}
}

func overviewFreshnessPayload(freshness observe.OverviewFreshness) contract.OverviewFreshnessPayload {
	return contract.OverviewFreshnessPayload{
		ObservedAt:       freshness.ObservedAt,
		LatestActivityAt: freshness.LatestActivityAt,
		AgeMilli:         freshness.AgeMilli,
		StaleAfterMilli:  freshness.StaleAfterMilli,
		HasLiveWork:      freshness.HasLiveWork,
		Status:           freshness.Status,
		Stale:            freshness.Stale,
	}
}

func overviewAttentionPayload(attention observe.OverviewAttention) contract.OverviewAttentionPayload {
	payload := contract.OverviewAttentionPayload{
		Snapshot: attention.Snapshot,
		Total:    attention.Total,
		ByKind:   maps.Clone(attention.ByKind),
		Items:    make([]contract.OverviewAttentionItemPayload, 0, len(attention.Items)),
	}
	if payload.ByKind == nil {
		payload.ByKind = map[string]int{}
	}
	for _, item := range attention.Items {
		payload.Items = append(payload.Items, contract.OverviewAttentionItemPayload{
			NotificationID: item.NotificationID,
			Kind:           item.Kind,
			Title:          item.Title,
			Detail:         item.Detail,
			LoopRunID:      item.LoopRunID,
			ExecutionID:    item.ExecutionID,
			SessionID:      item.SessionID,
			WorkspaceID:    item.WorkspaceID,
			OccurredAt:     item.OccurredAt,
			Actions:        append([]string(nil), item.Actions...),
		})
	}
	return payload
}

func overviewOutcomesPayload(outcomes observe.OverviewOutcomes) contract.OverviewOutcomesPayload {
	payload := contract.OverviewOutcomesPayload{
		WindowDays: outcomes.WindowDays,
		Days:       make([]contract.OverviewOutcomeDayPayload, 0, len(outcomes.Days)),
		Completed:  outcomes.Completed,
		Failed:     outcomes.Failed,
		Canceled:   outcomes.Canceled,
		SuccessPct: outcomes.SuccessPct,
	}
	for _, day := range outcomes.Days {
		payload.Days = append(payload.Days, contract.OverviewOutcomeDayPayload{
			Date:      day.Day,
			Completed: day.Completed,
			Failed:    day.Failed,
			Canceled:  day.Canceled,
		})
	}
	return payload
}

func overviewUsagePayload(usage observe.OverviewUsage) contract.OverviewUsagePayload {
	payload := contract.OverviewUsagePayload{
		WindowDays:    usage.WindowDays,
		RetentionDays: usage.RetentionDays,
		Truncated:     usage.Truncated,
		TotalTokens:   usage.TotalTokens,
		EstimatedCost: cloneFloat64Ptr(usage.EstimatedCost),
		CostCurrency:  usage.CostCurrency,
		CostStatus:    usage.CostStatus,
		Days:          make([]contract.OverviewUsageDayPayload, 0, len(usage.Days)),
		AgentShare:    make([]contract.OverviewAgentSharePayload, 0, len(usage.AgentShare)),
		Profiles:      make([]contract.OverviewProfileUsagePayload, 0, len(usage.Profiles)),
	}
	for _, day := range usage.Days {
		payload.Days = append(payload.Days, contract.OverviewUsageDayPayload{
			Date:   day.Day,
			Tokens: day.TotalTokens,
		})
	}
	for _, share := range usage.AgentShare {
		payload.AgentShare = append(payload.AgentShare, contract.OverviewAgentSharePayload{
			AgentName: share.AgentName,
			Tokens:    share.Tokens,
			Fraction:  share.Fraction,
		})
	}
	for _, profileUsage := range usage.Profiles {
		payload.Profiles = append(payload.Profiles, contract.OverviewProfileUsagePayload{
			ProfileID: profileUsage.ProfileID, ProfileName: profileUsage.ProfileName,
			Color: profileUsage.Color, Icon: profileUsage.Icon, Emoji: profileUsage.Emoji,
			Archived: profileUsage.Archived, Tokens: profileUsage.Tokens,
		})
	}
	return payload
}

func overviewPulsePayload(pulse observe.OverviewPulse) contract.OverviewPulsePayload {
	payload := contract.OverviewPulsePayload{
		WindowDays: pulse.WindowDays,
		Buckets:    make([]contract.OverviewPulseBucketPayload, 0, len(pulse.Buckets)),
	}
	for _, bucket := range pulse.Buckets {
		payload.Buckets = append(payload.Buckets, contract.OverviewPulseBucketPayload{
			Weekday: bucket.Weekday,
			Hour:    bucket.Hour,
			Events:  bucket.Events,
		})
	}
	if pulse.Busiest != nil {
		payload.Busiest = &contract.OverviewPulseBucketPayload{
			Weekday: pulse.Busiest.Weekday,
			Hour:    pulse.Busiest.Hour,
			Events:  pulse.Busiest.Events,
		}
	}
	if pulse.LongestSession != nil {
		payload.LongestSession = &contract.OverviewLongestSessionPayload{
			SessionID:       pulse.LongestSession.SessionID,
			AgentName:       pulse.LongestSession.AgentName,
			DurationSeconds: pulse.LongestSession.DurationSeconds,
			Date:            pulse.LongestSession.Date,
		}
	}
	return payload
}
