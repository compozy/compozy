import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_board";
import { useLocale } from "@compozy/i18n/react";
import { Alert, AlertActions, AlertDescription, Button, Spinner, cn } from "@compozy/ui";
import { LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";
import type { ProfileScopeParams } from "@/systems/profiles";
import type { DataScope } from "@/systems/workspace";

import type { SessionLifecycleActionHandlers } from "../../hooks/use-session-lifecycle-actions";
import type { SessionLabelSourcesModel } from "../../hooks/use-session-label-sources";
import { useSessionsBoardLabelColumns } from "../../hooks/use-sessions-board-label-columns";
import type { SessionBoardPayload } from "../../lib/session-board-contract";
import { getSessionDisplayTitle } from "../../lib/session-display-title";
import { boardOccurrenceSectionKey } from "../../lib/session-board-occurrence";
import { formatSharedGroupTitle, sourceCatalogKey } from "../../lib/session-labels-model";
import type { SessionLabelViewState } from "../../lib/session-labels-types";
import { sessionLabelFoldKey } from "../../lib/session-labels-view-state";
import type { SessionListSort } from "../../lib/session-list-preferences";
import type { SessionListFilters } from "../../types";
import { SessionLabelRemoteCreateDialog } from "../session-labels/session-label-remote-create-dialog";
import { BoardLabelColumnPane } from "./sessions-board-label-column-pane";

const EMPTY_FILTERS: SessionListFilters = {};

export interface SessionsBoardLabelColumnsProps {
  scope: DataScope | null;
  lens: ProfileScopeParams;
  computerId?: ComputerId;
  bandComputerId?: ComputerId;
  bandIndex?: number;
  together?: boolean;
  labelView: SessionLabelViewState;
  labelSources: SessionLabelSourcesModel;
  onLabelViewChange: (next: SessionLabelViewState) => void;
  onToggleFold: (foldKey: string, defaultCollapsed?: boolean) => void;
  baseFilters?: SessionListFilters;
  matchedWorkspaceIdsByComputer?: ReadonlyMap<ComputerId, readonly string[] | undefined>;
  boardSort?: SessionListSort;
  currentSessionId?: string | null;
  workspaceNameOf: (session: SessionBoardPayload) => string | null;
  onOpen: (session: SessionBoardPayload) => void;
  actions?: SessionLifecycleActionHandlers;
  offline?: boolean;
  canOperate?: boolean;
}

type BoardLabelColumnsModel = ReturnType<typeof useSessionsBoardLabelColumns>;

function deriveLabelColumnsSourceNames(model: BoardLabelColumnsModel) {
  const failedNames = [
    ...new Set([
      ...model.sourceStatus.errorSources.map(src => src.computerName),
      ...model.headFailedSources.map(src => src.computerName),
    ]),
  ];
  const deniedNames = [
    ...new Set([
      ...model.sourceStatus.forbiddenSources.map(src => src.computerName),
      ...model.headDeniedSources.map(src => src.computerName),
    ]),
  ];
  const unsupportedNames = [
    ...new Set(model.sourceStatus.unsupportedSources.map(src => src.computerName)),
  ];
  const headDeniedKeys = new Set(
    model.headDeniedSources.map(src => sourceCatalogKey(src.computerId, src.profileId))
  );
  const offlineNames = [
    ...new Set(
      model.sourceStatus.offlineSources.flatMap(src =>
        headDeniedKeys.has(sourceCatalogKey(src.computerId, src.profileId))
          ? []
          : [src.computerName]
      )
    ),
  ];
  return { failedNames, deniedNames, unsupportedNames, offlineNames };
}

function buildRemoteCreateDialogRequest(
  remoteCreate: BoardLabelColumnsModel["remoteCreate"],
  locale: Locale
) {
  if (!remoteCreate) return null;
  return {
    sessionId: remoteCreate.card.id,
    sessionTitle: getSessionDisplayTitle(remoteCreate.card, undefined, locale),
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
  };
}

function BoardLabelColumnsMissingFacet({
  failedNames,
  deniedNames,
  isLoading,
  onRetry,
}: {
  failedNames: readonly string[];
  deniedNames: readonly string[];
  isLoading: boolean;
  onRetry: () => void;
}) {
  const locale = useLocale();

  if ((failedNames.length > 0 || deniedNames.length > 0) && !isLoading) {
    return (
      <div className="flex flex-col gap-2 p-4">
        {failedNames.length > 0 ? (
          <Alert role="alert" variant="destructive" data-testid="board-label-source-error">
            <AlertDescription>
              {m.session_board_couldnt_load_session_labels_from({}, { locale })}{" "}
              {failedNames.join(", ")}.
            </AlertDescription>
            <AlertActions>
              <Button size="xs" variant="secondary" onClick={onRetry}>
                {m.session_board_retry({}, { locale })}
              </Button>
            </AlertActions>
          </Alert>
        ) : null}
        {deniedNames.length > 0 ? (
          <Alert role="status" data-testid="board-label-source-denied">
            <AlertDescription>
              {m.session_board_access_denied_for({}, { locale })} {deniedNames.join(", ")}.
            </AlertDescription>
          </Alert>
        ) : null}
      </div>
    );
  }
  return (
    <div className="flex items-center gap-2 p-6 text-small-body text-subtle" role="status">
      <Spinner className="size-4" />
      {m.session_board_loading_label_columns({}, { locale })}
    </div>
  );
}

function BoardLabelColumnsNoticeBanners({
  failedNames,
  deniedNames,
  unsupportedNames,
  offlineNames,
  boardNotice,
  onRetryFailedSources,
  onDismissBoardNotice,
}: {
  failedNames: readonly string[];
  deniedNames: readonly string[];
  unsupportedNames: readonly string[];
  offlineNames: readonly string[];
  boardNotice: BoardLabelColumnsModel["boardNotice"];
  onRetryFailedSources: () => void;
  onDismissBoardNotice: () => void;
}) {
  const locale = useLocale();

  return (
    <>
      {failedNames.length > 0 ? (
        <div
          role="alert"
          data-testid="board-label-source-error"
          className="mx-4 flex items-center justify-between gap-2 rounded-md border border-destructive/40 bg-destructive-tint px-3 py-1.5 text-eyebrow text-destructive"
        >
          <span>
            {m.session_board_not_counted_couldnt_load_labels_from({}, { locale })}{" "}
            {failedNames.join(", ")}.
          </span>
          <Button size="xs" variant="secondary" onClick={onRetryFailedSources}>
            {m.session_board_retry({}, { locale })}
          </Button>
        </div>
      ) : null}

      {deniedNames.length > 0 ? (
        <div
          role="status"
          data-testid="board-label-source-denied"
          className="mx-4 rounded-md border border-line bg-surface-2 px-3 py-1.5 text-eyebrow text-fg-2"
        >
          {m.session_board_access_denied_not_counted({}, { locale })} {deniedNames.join(", ")}.
        </div>
      ) : null}

      {unsupportedNames.length > 0 ? (
        <div
          role="status"
          data-testid="board-label-source-unsupported"
          className="mx-4 rounded-md border border-line bg-surface-2 px-3 py-1.5 text-eyebrow text-fg-2"
        >
          {m.session_board_not_counted({}, { locale })} {unsupportedNames.join(", ")}{" "}
          {m.session_board_doesnt_support_session_labels_yet({}, { locale })}
        </div>
      ) : null}

      {offlineNames.length > 0 ? (
        <div
          role="status"
          data-testid="board-label-source-offline"
          className="mx-4 rounded-md border border-line bg-surface-2 px-3 py-1.5 text-eyebrow text-subtle"
        >
          {m.session_board_offline_cached_view_not_counted({}, { locale })}{" "}
          {offlineNames.join(", ")}.
        </div>
      ) : null}
      {boardNotice ? (
        <div
          role={boardNotice.tone === "error" ? "alert" : "status"}
          data-testid="board-label-notice"
          className={cn(
            "mx-4 flex items-center justify-between gap-2 rounded-md border px-3 py-1.5 text-eyebrow",
            boardNotice.tone === "error"
              ? "border-destructive/40 bg-destructive-tint text-destructive"
              : "border-line bg-surface-2 text-fg-2"
          )}
        >
          <span>{boardNotice.text}</span>
          <Button size="xs" variant="quiet" onClick={onDismissBoardNotice}>
            {m.session_board_dismiss({}, { locale })}
          </Button>
        </div>
      ) : null}
    </>
  );
}

/**
 * Kanban label-column mode (`_uiux.md` §F, §H, UT-007): renders one horizontal row of dynamic columns
 * for the active label group, with exact counts, drag & keyboard transitions, linked child
 * disclosure trees, focus recovery, and explicit remote `Create and move` confirmation.
 * In a Multiple group a root shows in each column of its labels, and each copy is its own
 * occurrence for selection, keyboard steps and focus.
 */
export function SessionsBoardLabelColumns({
  scope,
  lens,
  computerId = LOCAL_COMPUTER_ID,
  bandComputerId,
  bandIndex = 0,
  together = false,
  labelView,
  labelSources,
  onLabelViewChange,
  onToggleFold,
  baseFilters = EMPTY_FILTERS,
  matchedWorkspaceIdsByComputer,
  boardSort = "last_activity",
  currentSessionId = null,
  workspaceNameOf,
  onOpen,
  actions,
  offline = false,
  canOperate = true,
}: SessionsBoardLabelColumnsProps) {
  const locale = useLocale();

  const model = useSessionsBoardLabelColumns({
    scope,
    lens,
    computerId,
    bandComputerId,
    together,
    labelView,
    labelSources,
    baseFilters,
    matchedWorkspaceIdsByComputer,
    offline,
    canOperate,
  });

  if (!model.groupRef) return null;

  const invalidation = labelSources.confirmedGroupInvalidation(model.groupRef);
  if (invalidation.invalid) {
    return (
      <div className="p-4">
        <Alert role="status" variant="warning" data-testid="board-label-columns-invalid">
          <AlertDescription>
            {invalidation.reason ??
              m.session_board_this_label_group_is_no_longer_available_for({}, { locale })}
          </AlertDescription>
          <AlertActions>
            <Button
              size="xs"
              variant="secondary"
              onClick={() => onLabelViewChange({ ...labelView, columnGroup: null })}
            >
              {m.session_board_return_to_status({}, { locale })}
            </Button>
          </AlertActions>
        </Alert>
      </div>
    );
  }

  const notices = deriveLabelColumnsSourceNames(model);

  if (!model.facet || !model.facet.group) {
    return (
      <BoardLabelColumnsMissingFacet
        deniedNames={notices.deniedNames}
        failedNames={notices.failedNames}
        isLoading={labelSources.isLoading}
        onRetry={model.retryFailedSources}
      />
    );
  }

  const groupRef = model.groupRef;
  const groupTitle = formatSharedGroupTitle(model.facet, labelSources.facets, locale);
  const multiple = model.facet?.mode === "multiple";
  const { remoteCreate } = model;

  return (
    <div
      className="flex min-h-0 flex-1 flex-col gap-2"
      data-testid={`sessions-board-label-columns-${model.facet.group.name_key}`}
      aria-label={m.session_board_sessions_by_group_title({ group_title: groupTitle }, { locale })}
    >
      <BoardLabelColumnsNoticeBanners
        boardNotice={model.boardNotice}
        deniedNames={notices.deniedNames}
        failedNames={notices.failedNames}
        offlineNames={notices.offlineNames}
        onDismissBoardNotice={() => model.setBoardNotice(null)}
        onRetryFailedSources={model.retryFailedSources}
        unsupportedNames={notices.unsupportedNames}
      />

      <div className="flex min-h-0 flex-1 gap-3 overflow-x-auto px-4 pb-3">
        {model.columns.map((column, index) => {
          const foldKey = sessionLabelFoldKey(
            "board-column",
            groupRef,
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
              matchedWorkspaceIdsByComputer={matchedWorkspaceIdsByComputer}
              headStatusBySource={model.headStatusBySource}
              boardSort={boardSort}
              together={together}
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
              onDragStartCard={card => model.setDraggingCard(card, column)}
              onDragEndCard={() => {
                model.setDraggingCard(null);
                model.setHoverColumnKey(null);
              }}
              planMoveForCard={(card, target) => model.planFor(card, target, column)}
              onMoveCard={(card, target) =>
                void model.executeTransition(
                  card,
                  model.planFor(card, target, column),
                  target,
                  column
                )
              }
              onDeniedSourcesChange={model.reportPaneDeniedSources}
              selectionRank={[bandIndex, index]}
              occurrenceKey={boardOccurrenceSectionKey(
                multiple,
                "column",
                bandComputerId,
                column.key
              )}
            />
          );
        })}
      </div>

      <SessionLabelRemoteCreateDialog
        request={buildRemoteCreateDialogRequest(remoteCreate, locale)}
        isPending={remoteCreate ? model.pendingCardId === remoteCreate.card.id : false}
        error={remoteCreate?.error}
        confirmLabel={
          remoteCreate?.createdLabelId
            ? m.session_board_retry_assignment({}, { locale })
            : m.session_board_create_and_move({}, { locale })
        }
        onConfirm={() => void model.handleConfirmRemoteCreate()}
        onCancel={() => model.setRemoteCreate(null)}
      />
    </div>
  );
}
