package core

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/observe/attention"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/windowmanager"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

const retiredHookNotificationKind = "retired-hook"

func retiredPreClaimNotificationID(notice store.MigrationNotice) string {
	return attention.Identity(
		retiredHookNotificationKind,
		notice.Key,
		notice.CreatedAt.UTC().Format(time.RFC3339Nano),
	)
}

func (h *BaseHandlers) safetyHookMigrationNotificationItems(
	ctx context.Context,
) ([]contract.AttentionNotificationPayload, error) {
	if h.MigrationNotices == nil {
		return nil, nil
	}
	notices, err := h.MigrationNotices.ListMigrationNotices(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]contract.AttentionNotificationPayload, 0, 1)
	for _, notice := range notices {
		if notice.Key != store.RetiredPreClaimHookNoticeKey {
			continue
		}
		var count int
		if notice.RetiredPreClaim != nil {
			count = notice.RetiredPreClaim.Count
		}
		items = append(items, contract.AttentionNotificationPayload{
			ID:               retiredPreClaimNotificationID(notice),
			RetiredHookCount: count,
			Kind:             retiredHookNotificationKind,
			SourceID:         notice.Key,
			WorkspaceID:      "",
			WorkspaceLabel:   userScopeLabel,
			Title:            "Safety hook retired: task.run.pre_claim",
			Detail:           retiredPreClaimNotificationDetail(notice.RetiredPreClaim),
			OccurredAt:       notice.CreatedAt,
			Finished:         false,
		})
	}
	return items, nil
}

func retiredPreClaimNotificationDetail(notice *store.RetiredPreClaimHookNotice) string {
	if notice == nil || notice.Count <= 0 {
		return "A retired task.run.pre_claim safety hook no longer runs. Migrate to loop.execution.pre_claim."
	}
	if notice.Count == 1 {
		return "1 retired task.run.pre_claim safety hook no longer runs. Migrate to loop.execution.pre_claim."
	}
	return fmt.Sprintf(
		"%d retired task.run.pre_claim safety hooks no longer run. Migrate to loop.execution.pre_claim.",
		notice.Count,
	)
}

func (h *BaseHandlers) acknowledgeSafetyHookNotification(
	ctx context.Context,
	observer attentionNotificationObserver,
	scope attention.Scope,
	snapshot string,
	occurrenceID string,
) (bool, error) {
	items, err := h.safetyHookMigrationNotificationItems(ctx)
	if err != nil {
		return true, err
	}
	matched := false
	for _, item := range items {
		if item.ID == occurrenceID {
			matched = true
			break
		}
	}
	if !matched {
		return false, nil
	}
	if _, err := observer.AttentionSnapshotOccurrences(ctx, scope, snapshot, ""); err != nil {
		return true, err
	}
	return true, h.MigrationNotices.DismissMigrationNotice(ctx, store.RetiredPreClaimHookNoticeKey, h.nowUTC())
}

type WindowManagerMigrationNotifications interface {
	MigrationNotifications(context.Context, []windowmanager.WorkspaceID) ([]windowmanager.MigrationNotice, error)
	AcknowledgeMigrationNotification(context.Context, windowmanager.MigrationNotice) error
}

func migrationNotificationID(notice windowmanager.MigrationNotice) string {
	return attention.Identity("layout-upgrade", string(notice.WorkspaceID), notice.ProfileID,
		notice.Status.At.UTC().Format(time.RFC3339Nano))
}

func (h *BaseHandlers) migrationNotificationItems(
	ctx context.Context, labels map[string]string,
) ([]contract.AttentionNotificationPayload, error) {
	notices, err := h.migrationNotifications(ctx, labels)
	if err != nil {
		return nil, err
	}
	items := make([]contract.AttentionNotificationPayload, 0, len(notices))
	for _, notice := range notices {
		label := labels[string(notice.WorkspaceID)]
		switch notice.WorkspaceID {
		case windowmanager.UserDesktopWorkspaceID:
			label = userScopeLabel
		case windowmanager.GlobalDesktopWorkspaceID:
			label = "All projects"
		}
		item := contract.AttentionNotificationPayload{
			ID: migrationNotificationID(notice), Kind: "layout-upgrade", SourceID: string(notice.WorkspaceID),
			WorkspaceID: string(notice.WorkspaceID), WorkspaceLabel: label, Title: "Your windows are now tabs",
			Detail: migrationNotificationDetail(notice.Status.Summary), OccurredAt: notice.Status.At, Finished: true,
		}
		if summary := notice.Status.Summary; summary != nil {
			item.FloatingToTabs = summary.FloatingToTabs
			item.MinimizedToTabs = summary.MinimizedToTabs
			item.PinsDropped = summary.PinsDropped
		}
		items = append(items, item)
	}
	return items, nil
}

func (h *BaseHandlers) migrationNotifications(
	ctx context.Context, labels map[string]string,
) ([]windowmanager.MigrationNotice, error) {
	source, ok := h.WindowManager.(WindowManagerMigrationNotifications)
	if !ok {
		return nil, nil
	}
	// Reserved desktops have no project registration, but share the same bounded read.
	workspaces := make([]windowmanager.WorkspaceID, 0, len(labels)+2)
	workspaces = append(workspaces, windowmanager.UserDesktopWorkspaceID, windowmanager.GlobalDesktopWorkspaceID)
	for id := range labels {
		if !windowmanager.IsReservedDesktopPartition(windowmanager.WorkspaceID(id)) {
			workspaces = append(workspaces, windowmanager.WorkspaceID(id))
		}
	}
	notices, err := source.MigrationNotifications(ctx, workspaces)
	if err != nil {
		return nil, err
	}
	eligible := make([]windowmanager.MigrationNotice, 0, len(notices))
	for _, notice := range notices {
		_, registered := labels[string(notice.WorkspaceID)]
		if (registered || windowmanager.IsReservedDesktopPartition(notice.WorkspaceID)) &&
			notice.Status.State == "migrated" && !notice.Status.Acknowledged && !notice.Status.At.IsZero() {
			eligible = append(eligible, notice)
		}
	}
	return eligible, nil
}

func (h *BaseHandlers) acknowledgeMigrationNotifications(ctx context.Context, ids []string) error {
	source, ok := h.WindowManager.(WindowManagerMigrationNotifications)
	if !ok {
		return nil
	}
	labels, err := h.bellWorkspaceLabels(ctx)
	if err != nil {
		return err
	}
	notices, err := h.migrationNotifications(ctx, labels)
	if err != nil {
		return err
	}
	members := make(map[string]bool, len(ids))
	for _, id := range ids {
		members[id] = true
	}
	// Every member is attempted: one failing source must not leave the others unacknowledged.
	var errs []error
	for _, notice := range notices {
		if members[migrationNotificationID(notice)] {
			if err := source.AcknowledgeMigrationNotification(ctx, notice); err != nil {
				errs = append(errs, fmt.Errorf("api: acknowledge layout upgrade %s: %w", notice.WorkspaceID, err))
			}
		}
	}
	return errors.Join(errs...)
}

// repairLayoutUpgradeSources finishes the source acknowledgement of conversions this reader has
// already acknowledged by receipt: still pending at their source means an earlier acknowledgement
// committed its receipts and then failed on the window-manager store. The read stays successful;
// a source that fails again is retried on the next read.
func (h *BaseHandlers) repairLayoutUpgradeSources(ctx context.Context, ids []string) {
	if len(ids) == 0 {
		return
	}
	if err := h.acknowledgeMigrationNotifications(ctx, ids); err != nil {
		h.Logger.Warn("api: layout upgrade acknowledgement repair failed", "error", err)
	}
}

func migrationNotificationDetail(summary *windowmanager.MigrationSummary) string {
	var floating, minimized, pins int
	if summary != nil {
		floating, minimized, pins = summary.FloatingToTabs, summary.MinimizedToTabs, summary.PinsDropped
	}
	moved := make([]string, 0, 2)
	for _, count := range []struct {
		number int
		kind   string
	}{{floating, "floating"}, {minimized, "minimized"}} {
		if count.number > 0 {
			noun := "window"
			if count.number != 1 {
				noun = "windows"
			}
			moved = append(moved, fmt.Sprintf("%d %s %s", count.number, count.kind, noun))
		}
	}
	detail := "Floating and minimized windows are tabs now."
	if len(moved) > 0 {
		verb := "are tabs"
		if floating+minimized == 1 {
			verb = "is a tab"
		}
		detail = strings.Join(moved, " and ") + " " + verb + " now."
	}
	if pins == 1 {
		detail += " 1 pin inside a split was removed."
	} else if pins > 1 {
		detail += fmt.Sprintf(" %d pins inside splits were removed.", pins)
	}
	return detail
}

func (h *BaseHandlers) bellWorkspaceLabels(ctx context.Context) (map[string]string, error) {
	var workspaces []workspacepkg.Workspace
	var err error
	if regCatalog, ok := h.Workspaces.(interface {
		ListRegistrations(context.Context) ([]workspacepkg.Workspace, error)
	}); ok {
		workspaces, err = regCatalog.ListRegistrations(ctx)
	} else {
		workspaces, err = h.Workspaces.List(ctx)
	}
	if err != nil {
		return nil, err
	}
	labels := make(map[string]string, len(workspaces))
	for _, workspace := range workspaces {
		labels[workspace.ID] = workspace.Name
	}
	return labels, nil
}
