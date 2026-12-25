package daemon

import (
	"fmt"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/store"
)

type compactSessionListRecord struct {
	LabelRootID         string                     `json:"label_root_id,omitempty"`
	LabelRevision       string                     `json:"label_revision,omitempty"`
	LabelIDs            []string                   `json:"label_ids,omitzero"`
	LabelSortKey        *store.SessionLabelSortKey `json:"label_sort_key,omitzero"`
	LabelLastActivityAt *time.Time                 `json:"label_last_activity_at,omitzero"`
	compactSessionRecord
	FolderID string                         `json:"folder_id,omitempty"`
	Health   *contract.SessionHealthPayload `json:"health,omitzero"`
}

var sessionListViews = resultViews[contract.SessionCatalogResponse]{
	Compact: func(p contract.SessionCatalogResponse) any {
		return struct {
			LabelBuckets         []store.SessionLabelBucket         `json:"label_buckets,omitempty"`
			LabelCatalogRevision string                             `json:"label_catalog_revision,omitempty"`
			Sessions             []compactSessionListRecord         `json:"sessions"`
			Ancestors            []compactSessionListRecord         `json:"ancestors,omitempty"`
			Page                 contract.SessionCatalogPagePayload `json:"page"`
		}{
			LabelBuckets: p.LabelBuckets, LabelCatalogRevision: p.LabelCatalogRevision,
			Sessions: compactSessionListRows(p.Sessions), Ancestors: compactSessionListRows(p.Ancestors), Page: p.Page,
		}
	},
	Preview: func(p contract.SessionCatalogResponse) string {
		return fmt.Sprintf("%d of %d sessions", len(p.Sessions), *p.Page.Total)
	},
}

func compactSessionListRows(items []contract.SessionPayload) []compactSessionListRecord {
	rows := make([]compactSessionListRecord, 0, len(items))
	for index := range items {
		item := &items[index]
		var ids []string
		if item.SessionLabels != nil {
			ids = make([]string, len(item.SessionLabels))
			for i, v := range item.SessionLabels {
				ids[i] = v.ID
			}
		}
		rows = append(rows, compactSessionListRecord{
			LabelIDs:             ids,
			LabelRevision:        item.LabelRevision,
			LabelRootID:          item.LabelRootID,
			LabelSortKey:         item.LabelSortKey,
			LabelLastActivityAt:  item.LabelLastActivityAt,
			compactSessionRecord: compactSession(item),
			FolderID:             item.FolderID,
			Health:               item.Health,
		})
	}
	return rows
}

type sessionDescribeResult struct {
	ToolGrants  []store.SessionToolGrant `json:"tool_grants"`
	Session     contract.SessionPayload  `json:"session"`
	Events      []any                    `json:"events"`
	EventsPage  nativeSessionPage        `json:"events_page"`
	History     []any                    `json:"history"`
	HistoryPage nativeSessionPage        `json:"history_page"`
}

var sessionDescribeViews = resultViews[sessionDescribeResult]{
	Compact: func(p sessionDescribeResult) any {
		return map[string]any{
			"tool_grants":         describedToolGrants(p.ToolGrants),
			nativeToolsSessionKey: compactSession(&p.Session),
			nativeToolsEventsKey:  p.Events, nativeToolsEventsPageKey: p.EventsPage,
			nativeToolsHistoryKey: p.History, nativeToolsHistoryPageKey: p.HistoryPage,
		}
	},
	Full: func(p sessionDescribeResult) any {
		return map[string]any{
			"tool_grants":         describedToolGrants(p.ToolGrants),
			nativeToolsSessionKey: p.Session,
			nativeToolsEventsKey:  p.Events, nativeToolsEventsPageKey: p.EventsPage,
			nativeToolsHistoryKey: p.History, nativeToolsHistoryPageKey: p.HistoryPage,
		}
	},
	Preview: func(p sessionDescribeResult) string { return p.Session.ID },
}

// describedToolGrants keeps the declared array contract when a session has no active grants.
func describedToolGrants(grants []store.SessionToolGrant) []store.SessionToolGrant {
	if grants == nil {
		return []store.SessionToolGrant{}
	}
	return grants
}

var sessionDeriveViews = resultViews[contract.SessionDeriveResponse]{
	Compact: func(p contract.SessionDeriveResponse) any {
		result := map[string]any{"derived": p.Derived}
		if p.Session != nil {
			result[nativeToolsSessionKey] = compactSession(p.Session)
		}
		return result
	},
	Preview: func(p contract.SessionDeriveResponse) string { return p.Derived.ChildSessionID },
}

var sessionRewindViews = resultViews[contract.SessionConversationRewindResponse]{
	Compact: func(p contract.SessionConversationRewindResponse) any {
		return map[string]any{nativeToolsSessionKey: compactSession(&p.Session), "rewind": p.Rewind}
	},
	Preview: func(p contract.SessionConversationRewindResponse) string { return p.Rewind.TargetMessageID },
}

type sessionMoveToProfileResult struct {
	Session    contract.SessionPayload `json:"session"`
	Original   contract.SessionPayload `json:"original"`
	WorktreeID string                  `json:"worktree_id,omitempty"`
	Branch     string                  `json:"branch,omitempty"`
}

var sessionMoveToProfileViews = resultViews[sessionMoveToProfileResult]{
	Compact: func(p sessionMoveToProfileResult) any {
		result := map[string]any{
			nativeToolsSessionKey: compactSession(&p.Session), "original": compactSession(&p.Original),
		}
		if p.WorktreeID != "" {
			result["worktree_id"], result["branch"] = p.WorktreeID, p.Branch
		}
		return result
	},
	Full: func(p sessionMoveToProfileResult) any {
		result := map[string]any{nativeToolsSessionKey: p.Session, "original": p.Original}
		if p.WorktreeID != "" {
			result["worktree_id"], result["branch"] = p.WorktreeID, p.Branch
		}
		return result
	},
	Preview: func(p sessionMoveToProfileResult) string { return p.Session.ID },
}
