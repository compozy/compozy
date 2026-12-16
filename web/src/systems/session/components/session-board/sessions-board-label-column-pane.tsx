import { useLayoutEffect, useRef } from "react";
import { ChevronDown, ChevronRight } from "@compozy/ui/icons";

import { Button, Pill, Spinner, cn } from "@compozy/ui";
import type { ComputerId } from "@/lib/computer-scope";
import type { DataScope } from "@/systems/workspace";

import type { SessionLifecycleActionHandlers } from "../../hooks/use-session-lifecycle-actions";
import type { SessionLabelSourcesModel } from "../../hooks/use-session-label-sources";
import { useBoardLabelColumnPaneData } from "../../hooks/use-sessions-board-label-column-pane";
import type { SessionBoardPayload } from "../../lib/session-board-contract";
import type {
  BoardLabelDropPlan,
  SessionBoardLabelColumnIdentity,
} from "../../lib/session-board-label-columns";
import type { HeadBucketStatus } from "../../lib/session-board-label-query";
import { sourceCatalogKey } from "../../lib/session-labels-model";
import type {
  SessionLabelSourceCatalog,
  SessionLabelViewState,
} from "../../lib/session-labels-types";
import type { SessionListSort } from "../../lib/session-list-preferences";
import { sessionComputerOf, sessionRowKey } from "../../lib/session-row-ref";
import type { SessionListFilters, SessionPayload } from "../../types";
import { SessionBoardLabelCard } from "./session-board-label-card";
import {
  SESSIONS_BOARD_COLUMN_BODY,
  SESSIONS_BOARD_COLUMN_COUNT,
  SESSIONS_BOARD_COLUMN_FRAME,
  SESSIONS_BOARD_COLUMN_HEADER,
  SESSIONS_BOARD_COLUMN_TITLE,
} from "./sessions-board-frame";

export interface BoardLabelColumnPaneProps {
  column: SessionBoardLabelColumnIdentity;
  columns: readonly SessionBoardLabelColumnIdentity[];
  collapsed: boolean;
  onToggleFold: () => void;
  scope: DataScope | null;
  profileId: string;
  computerId: ComputerId;
  sourceCatalog: SessionLabelSourcesModel["sources"][number] | undefined;
  activeSources?: readonly SessionLabelSourceCatalog[];
  labelView: SessionLabelViewState;
  labelSources: SessionLabelSourcesModel;
  baseFilters: SessionListFilters;
  matchedWorkspaceIdsByComputer?: ReadonlyMap<ComputerId, readonly string[] | undefined>;
  headStatusBySource?: ReadonlyMap<string, HeadBucketStatus>;
  boardSort?: SessionListSort;
  together?: boolean;
  currentSessionId: string | null;
  workspaceNameOf: (session: SessionBoardPayload) => string | null;
  onOpen: (session: SessionBoardPayload) => void;
  actions?: SessionLifecycleActionHandlers;
  pendingCardId: string | null;
  readOnly: boolean;
  hoverPlan: BoardLabelDropPlan | null;
  onDragOverColumn: () => void;
  onDragLeaveColumn: () => void;
  onDropOnColumn: () => void;
  onDragStartCard: (card: SessionPayload) => void;
  onDragEndCard: () => void;
  planMoveForCard: (
    card: SessionPayload,
    target: SessionBoardLabelColumnIdentity
  ) => BoardLabelDropPlan;
  onMoveCard: (card: SessionPayload, target: SessionBoardLabelColumnIdentity) => void;
  onDeniedSourcesChange?: (columnKey: string, deniedSks: readonly string[]) => void;
}

export function BoardLabelColumnPane({
  column,
  columns,
  collapsed,
  onToggleFold,
  scope,
  profileId: _profileId,
  computerId,
  sourceCatalog,
  activeSources,
  labelView,
  labelSources,
  baseFilters,
  matchedWorkspaceIdsByComputer,
  headStatusBySource,
  boardSort = "last_activity",
  together = false,
  currentSessionId,
  workspaceNameOf,
  onOpen,
  actions,
  pendingCardId,
  readOnly,
  hoverPlan,
  onDragOverColumn,
  onDragLeaveColumn,
  onDropOnColumn,
  onDragStartCard,
  onDragEndCard,
  planMoveForCard,
  onMoveCard,
  onDeniedSourcesChange,
}: BoardLabelColumnPaneProps) {
  const {
    roots,
    childrenByRoot,
    totalCount,
    isLoading,
    isError,
    canRetry,
    deniedSources,
    failedFirstSources,
    failedMoreSources,
    isFetchingNextPage,
    nextTarget,
    retryFailed,
    fetchNextPage,
  } = useBoardLabelColumnPaneData({
    column,
    collapsed,
    scope,
    sourceCatalog,
    activeSources,
    labelView,
    labelSources,
    baseFilters,
    matchedWorkspaceIdsByComputer,
    headStatusBySource,
    boardSort,
    together,
  });

  const onDeniedSourcesChangeRef = useRef(onDeniedSourcesChange);
  useLayoutEffect(() => {
    onDeniedSourcesChangeRef.current = onDeniedSourcesChange;
  });
  const deniedSksKey = JSON.stringify([...new Set(deniedSources.map(src => src.sk))].sort());
  useLayoutEffect(() => {
    onDeniedSourcesChangeRef.current?.(column.key, JSON.parse(deniedSksKey) as string[]);
  }, [column.key, deniedSksKey]);
  useLayoutEffect(
    () => () => {
      onDeniedSourcesChangeRef.current?.(column.key, []);
    },
    [column.key]
  );

  return (
    <section
      data-testid={`board-label-column-${column.bucketId ?? "none"}`}
      data-archived={column.archived ? "true" : undefined}
      onDragOver={event => {
        if (!hoverPlan || hoverPlan.kind !== "refuse") event.preventDefault();
        onDragOverColumn();
      }}
      onDragLeave={onDragLeaveColumn}
      onDrop={event => {
        event.preventDefault();
        onDropOnColumn();
      }}
      className={cn(
        SESSIONS_BOARD_COLUMN_FRAME,
        "transition-colors",
        collapsed ? "w-11 items-center py-2" : "w-76 min-w-72",
        hoverPlan &&
          hoverPlan.kind !== "noop" &&
          (hoverPlan.kind === "refuse"
            ? "ring-2 ring-destructive/60"
            : "ring-2 ring-brand/60 bg-brand-tint/20")
      )}
    >
      <header className={cn(SESSIONS_BOARD_COLUMN_HEADER, collapsed && "flex-col px-1")}>
        <Button
          type="button"
          size="icon-xs"
          variant="quiet"
          aria-expanded={!collapsed}
          aria-label={collapsed ? `Expand ${column.label}` : `Collapse ${column.label}`}
          onClick={onToggleFold}
        >
          {collapsed ? (
            <ChevronRight aria-hidden="true" className="size-3.5" />
          ) : (
            <ChevronDown aria-hidden="true" className="size-3.5" />
          )}
        </Button>
        {!collapsed ? (
          <>
            {column.color ? <Pill.Dot color={column.color} /> : null}
            <h3
              tabIndex={-1}
              data-testid={`board-label-column-heading-${column.bucketId ?? "none"}`}
              className={cn(
                SESSIONS_BOARD_COLUMN_TITLE,
                "min-w-0 truncate rounded-xs outline-none focus-visible:shadow-focus-ring"
              )}
            >
              {column.label}
            </h3>
            {column.archived ? <span className="text-micro text-subtle">Archived</span> : null}
            {totalCount !== undefined ? (
              <span
                className={cn(SESSIONS_BOARD_COLUMN_COUNT, "ml-auto shrink-0")}
                data-testid={`board-label-column-count-${column.bucketId ?? "none"}`}
              >
                {totalCount}
              </span>
            ) : null}
          </>
        ) : totalCount !== undefined ? (
          <span
            className="text-micro tabular-nums text-subtle"
            data-testid={`board-label-column-count-${column.bucketId ?? "none"}`}
          >
            {totalCount}
          </span>
        ) : null}
      </header>

      {!collapsed && hoverPlan && hoverPlan.kind !== "noop" ? (
        <div
          role="status"
          data-testid={`board-label-drop-hint-${column.bucketId ?? "none"}`}
          className={cn(
            "mx-2 mb-1.5 rounded-sm px-2 py-1 text-micro",
            hoverPlan.kind === "refuse"
              ? "bg-destructive-tint text-destructive"
              : "bg-brand-tint/30 text-brand-strong"
          )}
        >
          {hoverPlan.kind === "refuse" ? hoverPlan.reason : hoverPlan.preview}
        </div>
      ) : null}

      {!collapsed ? (
        <div className={SESSIONS_BOARD_COLUMN_BODY}>
          {isLoading && roots.length === 0 ? (
            <div className="flex items-center gap-2 px-2 py-4 text-eyebrow text-subtle">
              <Spinner className="size-3.5" />
              Loading…
            </div>
          ) : isError && roots.length === 0 ? (
            <div
              role="alert"
              data-testid={`board-label-column-error-${column.bucketId ?? "none"}`}
              className="flex flex-col items-start gap-1.5 rounded-md border border-line bg-canvas p-2.5 text-eyebrow text-subtle"
            >
              {deniedSources.length > 0 ? (
                <span data-testid={`board-label-column-denied-${column.bucketId ?? "none"}`}>
                  Access denied for {[...new Set(deniedSources.map(s => s.name))].join(", ")}.
                </span>
              ) : null}
              {failedFirstSources.length > 0 || failedMoreSources.length > 0 ? (
                <span>Couldn’t load {column.label}.</span>
              ) : null}
              {canRetry ? (
                <Button size="xs" variant="secondary" onClick={retryFailed}>
                  Retry
                </Button>
              ) : null}
            </div>
          ) : roots.length === 0 ? (
            <p className="px-2 py-6 text-center text-eyebrow text-subtle">
              {column.archived ? "No sessions." : `Drop a session here for ${column.label}.`}
            </p>
          ) : (
            roots.map(root => {
              const cardComputer = sessionComputerOf(root, computerId);
              const rootKey = sessionRowKey({ computerId: cardComputer, sessionId: root.id });
              const cardCatalog = labelSources.bySourceKey.get(
                sourceCatalogKey(cardComputer, root.profile_name || _profileId)
              );
              const cardReadOnly =
                readOnly || cardCatalog?.status === "offline" || cardCatalog?.canManage === false;
              return (
                <SessionBoardLabelCard
                  key={rootKey}
                  root={root as SessionBoardPayload}
                  descendants={childrenByRoot.get(rootKey) ?? []}
                  computerId={cardComputer}
                  workspaceName={workspaceNameOf(root as SessionBoardPayload)}
                  currentSessionId={currentSessionId}
                  pending={pendingCardId === root.id}
                  readOnly={cardReadOnly}
                  columns={columns}
                  planMoveToColumn={target => planMoveForCard(root, target)}
                  onMoveToColumn={target => onMoveCard(root, target)}
                  onDragStartCard={() => onDragStartCard(root)}
                  onDragEndCard={onDragEndCard}
                  onOpen={onOpen}
                  actions={actions}
                />
              );
            })
          )}

          {roots.length > 0 && deniedSources.length > 0 ? (
            <div
              role="status"
              data-testid={`board-label-column-denied-${column.bucketId ?? "none"}`}
              className="rounded-md border border-line bg-canvas px-2.5 py-2 text-eyebrow text-subtle"
            >
              Access denied for {[...new Set(deniedSources.map(s => s.name))].join(", ")}.
            </div>
          ) : null}

          {roots.length > 0 && (failedFirstSources.length > 0 || failedMoreSources.length > 0) ? (
            <div
              role="alert"
              data-testid={`board-label-column-partial-error-${column.bucketId ?? "none"}`}
              className="flex flex-col items-start gap-1.5 rounded-md border border-line bg-canvas p-2.5 text-eyebrow text-subtle"
            >
              <span>
                {failedMoreSources.length > 0 && failedFirstSources.length === 0
                  ? `Couldn’t load more from ${[...new Set(failedMoreSources.map(s => s.name))].join(", ")}.`
                  : `Couldn’t load ${[
                      ...new Set([
                        ...failedFirstSources.map(s => s.name),
                        ...failedMoreSources.map(s => s.name),
                      ]),
                    ].join(", ")}.`}
              </span>
              {canRetry ? (
                <Button size="xs" variant="secondary" onClick={retryFailed}>
                  Retry
                </Button>
              ) : null}
            </div>
          ) : null}

          {nextTarget !== null ? (
            <Button
              type="button"
              size="xs"
              variant="ghost"
              disabled={isFetchingNextPage}
              onClick={fetchNextPage}
            >
              {isFetchingNextPage ? "Loading…" : "Load more"}
            </Button>
          ) : null}
        </div>
      ) : null}
    </section>
  );
}
