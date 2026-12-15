import { Alert, AlertDescription, Button, Spinner, cn } from "@compozy/ui";
import { LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";
import type { ProfileScopeParams } from "@/systems/profiles";
import type { DataScope } from "@/systems/workspace";

import type { SessionLifecycleActionHandlers } from "../../hooks/use-session-lifecycle-actions";
import type { SessionLabelSourcesModel } from "../../hooks/use-session-label-sources";
import { useSessionsBoardLabelColumns } from "../../hooks/use-sessions-board-label-columns";
import type { SessionBoardPayload } from "../../lib/session-board-contract";
import { getSessionDisplayTitle } from "../../lib/session-display-title";
import { formatSharedGroupTitle } from "../../lib/session-labels-model";
import type { SessionLabelViewState } from "../../lib/session-labels-types";
import { sessionLabelFoldKey } from "../../lib/session-labels-view-state";
import type { SessionListFilters } from "../../types";
import { SessionLabelRemoteCreateDialog } from "../session-labels/session-label-remote-create-dialog";
import { BoardLabelColumnPane } from "./sessions-board-label-column-pane";

const EMPTY_FILTERS: SessionListFilters = {};

export interface SessionsBoardLabelColumnsProps {
  scope: DataScope | null;
  lens: ProfileScopeParams;
  computerId?: ComputerId;
  bandComputerId?: ComputerId;
  together?: boolean;
  labelView: SessionLabelViewState;
  labelSources: SessionLabelSourcesModel;
  onLabelViewChange: (next: SessionLabelViewState) => void;
  onToggleFold: (foldKey: string, defaultCollapsed?: boolean) => void;
  baseFilters?: SessionListFilters;
  currentSessionId?: string | null;
  workspaceNameOf: (session: SessionBoardPayload) => string | null;
  onOpen: (session: SessionBoardPayload) => void;
  actions?: SessionLifecycleActionHandlers;
  offline?: boolean;
  canOperate?: boolean;
}

/**
 * Kanban label-column mode (`_uiux.md` §F, §H, UT-007): renders one horizontal row of dynamic columns
 * for the active Single label group, with exact counts, drag & keyboard transitions, linked child
 * disclosure trees, focus recovery, and explicit remote `Create and move` confirmation.
 */
export function SessionsBoardLabelColumns({
  scope,
  lens,
  computerId = LOCAL_COMPUTER_ID,
  bandComputerId,
  together = false,
  labelView,
  labelSources,
  onLabelViewChange,
  onToggleFold,
  baseFilters = EMPTY_FILTERS,
  currentSessionId = null,
  workspaceNameOf,
  onOpen,
  actions,
  offline = false,
  canOperate = true,
}: SessionsBoardLabelColumnsProps) {
  const model = useSessionsBoardLabelColumns({
    scope,
    lens,
    computerId,
    bandComputerId,
    together,
    labelView,
    labelSources,
    baseFilters,
    offline,
    canOperate,
  });

  if (!model.groupRef) return null;

  const invalidation = labelSources.confirmedGroupInvalidation(model.groupRef, true);
  if (invalidation.invalid) {
    return (
      <div className="p-4">
        <Alert role="status" variant="warning" data-testid="board-label-columns-invalid">
          <AlertDescription>
            {invalidation.reason ?? "This label group is no longer available for Kanban columns."}
          </AlertDescription>
          <Button
            size="xs"
            variant="secondary"
            onClick={() => onLabelViewChange({ ...labelView, columnGroup: null })}
          >
            Return to Status
          </Button>
        </Alert>
      </div>
    );
  }

  if (!model.facet || !model.facet.group) {
    return (
      <div className="flex items-center gap-2 p-6 text-small-body text-subtle" role="status">
        <Spinner className="size-4" />
        Loading label columns…
      </div>
    );
  }

  const groupTitle = formatSharedGroupTitle(model.facet, labelSources.facets);
  const { remoteCreate } = model;

  return (
    <div
      className="flex min-h-0 flex-1 flex-col gap-2"
      data-testid={`sessions-board-label-columns-${model.facet.group.name_key}`}
      aria-label={`Sessions by ${groupTitle}`}
    >
      {model.boardNotice ? (
        <div
          role={model.boardNotice.tone === "error" ? "alert" : "status"}
          data-testid="board-label-notice"
          className={cn(
            "mx-4 flex items-center justify-between gap-2 rounded-md border px-3 py-1.5 text-eyebrow",
            model.boardNotice.tone === "error"
              ? "border-destructive/40 bg-destructive-tint text-destructive"
              : "border-line bg-surface-2 text-fg-2"
          )}
        >
          <span>{model.boardNotice.text}</span>
          <Button size="xs" variant="quiet" onClick={() => model.setBoardNotice(null)}>
            Dismiss
          </Button>
        </div>
      ) : null}

      <div className="flex min-h-0 flex-1 gap-3 overflow-x-auto px-4 pb-3">
        {model.columns.map(column => {
          const foldKey = sessionLabelFoldKey(
            "board-column",
            model.groupRef!,
            column.bucketId,
            bandComputerId
          );
          const collapsed = labelView.folds[foldKey] === true;
          const activePlan = model.draggingCard ? model.planFor(model.draggingCard, column) : null;

          return (
            <BoardLabelColumnPane
              key={column.key}
              column={column}
              columns={model.columns}
              collapsed={collapsed}
              onToggleFold={() => onToggleFold(foldKey, false)}
              scope={scope}
              profileId={model.profileId}
              computerId={model.normalizedComputer}
              sourceCatalog={model.sourceCatalog}
              activeSources={model.activeSources}
              labelView={labelView}
              labelSources={labelSources}
              baseFilters={baseFilters}
              currentSessionId={currentSessionId}
              workspaceNameOf={workspaceNameOf}
              onOpen={onOpen}
              actions={actions}
              pendingCardId={model.pendingCardId}
              readOnly={offline || !canOperate}
              hoverPlan={model.hoverColumnKey === column.key ? activePlan : null}
              onDragOverColumn={() => model.setHoverColumnKey(column.key)}
              onDragLeaveColumn={() =>
                model.setHoverColumnKey(prev => (prev === column.key ? null : prev))
              }
              onDropOnColumn={() => {
                model.setHoverColumnKey(null);
                if (model.draggingCard && activePlan) {
                  void model.executeTransition(model.draggingCard, activePlan, column);
                }
                model.setDraggingCard(null);
              }}
              onDragStartCard={card => model.setDraggingCard(card)}
              onDragEndCard={() => {
                model.setDraggingCard(null);
                model.setHoverColumnKey(null);
              }}
              planMoveForCard={model.planFor}
              onMoveCard={(card, target) =>
                void model.executeTransition(card, model.planFor(card, target), target)
              }
            />
          );
        })}
      </div>

      <SessionLabelRemoteCreateDialog
        request={
          remoteCreate
            ? {
                sessionId: remoteCreate.card.id,
                sessionTitle: getSessionDisplayTitle(remoteCreate.card),
                workspaceId: remoteCreate.card.workspace_id ?? "",
                computerId: remoteCreate.plan.computerId,
                computerName: remoteCreate.plan.computerName,
                profileName: remoteCreate.plan.profileId,
                groupId: remoteCreate.plan.groupId,
                groupName: remoteCreate.plan.groupName,
                labelName: remoteCreate.plan.proposedName,
                labelColor: remoteCreate.plan.proposedColor,
                expectedRootRevision: remoteCreate.card.label_revision ?? "r0",
                expectedCatalogRevision: remoteCreate.plan.catalogRevision,
              }
            : null
        }
        isPending={remoteCreate ? model.pendingCardId === remoteCreate.card.id : false}
        error={remoteCreate?.error}
        confirmLabel={remoteCreate?.createdLabelId ? "Retry assignment" : "Create and move"}
        onConfirm={() => void model.handleConfirmRemoteCreate()}
        onCancel={() => model.setRemoteCreate(null)}
      />
    </div>
  );
}
