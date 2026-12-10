package observe

import (
	"context"
	"strconv"
	"strings"

	"github.com/compozy/compozy/internal/observe/attention"
)

func (o *Observer) overviewAttention(ctx context.Context, query OverviewQuery) (OverviewAttention, error) {
	result := OverviewAttention{
		ByKind: map[string]int{},
		Items:  []OverviewAttentionItem{},
	}
	if query.AcknowledgementProfileID != "" {
		snapshot, _, captureErr := o.CaptureAttentionSnapshot(ctx, OverviewAttentionScope(query), nil)
		if captureErr != nil {
			return OverviewAttention{}, captureErr
		}
		result.Snapshot = snapshot
	}
	return result, nil
}

// OverviewAttentionScope binds Home's snapshot to its selected read population.
func OverviewAttentionScope(query OverviewQuery) attention.Scope {
	scopeKind := "global"
	switch {
	case query.AllWorkspaces:
		scopeKind = "all"
	case strings.TrimSpace(query.WorkspaceID) != "":
		scopeKind = "workspace"
	}
	return attention.Scope{
		ProfileID: query.AcknowledgementProfileID,
		ActorKind: string(query.Actor.Kind),
		ActorID:   query.Actor.Ref,
		Population: attention.Identity(
			"home",
			scopeKind,
			query.WorkspaceID,
			query.ReadScope.ProfileID,
			strconv.FormatBool(query.ReadScope.AllProfiles),
		),
	}
}
