import { useContext, useState } from "react";
import { QueryClientContext, useQueries } from "@tanstack/react-query";
import { ChevronDown, ChevronRight } from "@compozy/ui/icons";

import { Button, Pill, Spinner, cn } from "@compozy/ui";
import { LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";
import type { DataScope } from "@/systems/workspace";

import type { SessionLifecycleActionHandlers } from "../../hooks/use-session-lifecycle-actions";
import type { SessionLabelSourcesModel } from "../../hooks/use-session-label-sources";
import type { SessionBoardPayload } from "../../lib/session-board-contract";
import type {
  BoardLabelDropPlan,
  SessionBoardLabelColumnIdentity,
} from "../../lib/session-board-label-columns";
import {
  SESSION_BOARD_PAGE_SIZE,
  sessionCatalogPageQueryOptions,
} from "../../lib/session-catalog-options";
import { sessionCatalogScopedFilters } from "../../lib/session-catalog-scope";
import { sourceCatalogKey } from "../../lib/session-labels-model";
import { compileLabelReadForSource } from "../../lib/session-labels-query-model";
import { readCachedOfflineThreadsForComputer } from "../../lib/session-offline-catalog";
import type {
  SessionLabelSourceCatalog,
  SessionLabelViewState,
} from "../../lib/session-labels-types";
import { sessionComputerOf, sessionRowKey, withSessionsComputer } from "../../lib/session-row-ref";
import type { SessionListFilters, SessionPayload } from "../../types";
import { SessionBoardLabelCard } from "./session-board-label-card";
import {
  SESSIONS_BOARD_COLUMN_BODY,
  SESSIONS_BOARD_COLUMN_COUNT,
  SESSIONS_BOARD_COLUMN_FRAME,
  SESSIONS_BOARD_COLUMN_HEADER,
  SESSIONS_BOARD_COLUMN_TITLE,
} from "./sessions-board-frame";

function groupThreadRows(sessions: readonly SessionPayload[]) {
  const roots: SessionPayload[] = [];
  const seenRoots = new Set<string>();
  const childrenByRoot = new Map<string, SessionPayload[]>();
  for (const session of sessions) {
    const cid = sessionComputerOf(session);
    const rootId = session.label_root_id || session.id;
    const rootKey = sessionRowKey({ computerId: cid, sessionId: rootId });
    if (session.id === rootId) {
      if (!seenRoots.has(rootKey)) {
        seenRoots.add(rootKey);
        roots.push(session);
      }
    } else {
      const list = childrenByRoot.get(rootKey) ?? [];
      if (!list.some(item => item.id === session.id)) {
        list.push(session);
        childrenByRoot.set(rootKey, list);
      }
    }
  }
  return { roots, childrenByRoot };
}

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
}: BoardLabelColumnPaneProps) {
  const queryClient = useContext(QueryClientContext);
  const [extraCursors, setExtraCursors] = useState<Record<string, string[]>>({});
  const sources =
    activeSources && activeSources.length > 0
      ? activeSources
      : sourceCatalog
        ? [sourceCatalog]
        : [];

  const slots: Array<{
    sk: string;
    src: SessionLabelSourceCatalog;
    filters: SessionListFilters;
    cursor: string | undefined;
    enabled: boolean;
  }> = [];
  for (const src of sources) {
    const sk = sourceCatalogKey(src.computerId, src.profileId);
    const localBucketId = column.bucketId === null ? null : (column.sourceLabelId.get(sk) ?? null);
    const compiled = compileLabelReadForSource({
      view: labelView,
      facets: labelSources.facets,
      source: src,
      mode: "board",
      useCommonSortOrder: false,
      bucketId: localBucketId,
    });
    const srcScope: DataScope | null =
      src.computerId === LOCAL_COMPUTER_ID
        ? scope
        : scope?.kind === "user"
          ? scope
          : { kind: "all" };
    const pageFilters = sessionCatalogScopedFilters(
      srcScope,
      {
        ...baseFilters,
        ...compiled.params,
        limit: SESSION_BOARD_PAGE_SIZE,
        label_view: "threads",
      },
      { profile: src.profileId }
    );
    const enabled =
      !collapsed &&
      scope !== null &&
      src.status === "ok" &&
      !compiled.impossible &&
      !compiled.blockedByCatalog &&
      (column.bucketId === null || localBucketId !== null);
    slots.push({ sk, src, filters: pageFilters, cursor: undefined, enabled });
    for (const cursor of extraCursors[sk] ?? []) {
      slots.push({ sk, src, filters: pageFilters, cursor, enabled });
    }
  }

  const queries = useQueries({
    queries: slots.map(slot => ({
      ...sessionCatalogPageQueryOptions(slot.filters, slot.cursor, slot.src.computerId),
      enabled: slot.enabled,
    })),
  });

  const allSessions: SessionPayload[] = [];
  let summedTotal = 0;
  let hasTotal = false;
  let isLoading = false;
  let isError = false;
  let isFetchingNextPage = false;
  let nextCursorTarget: { sk: string; cursor: string } | null = null;

  slots.forEach((slot, index) => {
    if (
      slot.src.status === "offline" &&
      !slot.cursor &&
      !collapsed &&
      scope !== null &&
      (column.bucketId === null || (column.sourceLabelId.get(slot.sk) ?? null) !== null)
    ) {
      const cached = readCachedOfflineThreadsForComputer(
        queryClient,
        slot.src.computerId,
        slot.filters
      );
      allSessions.push(
        ...withSessionsComputer([...cached.sessions, ...cached.ancestors], slot.src.computerId)
      );
      return;
    }
    const q = queries[index];
    if (!q || !slot.enabled) return;
    if (q.isLoading && !slot.cursor) isLoading = true;
    if (q.isFetching && slot.cursor) isFetchingNextPage = true;
    if (q.isError && !slot.cursor) isError = true;
    const page = q.data;
    if (!page) return;
    if (!slot.cursor && page.page.total != null) {
      hasTotal = true;
      summedTotal += page.page.total;
    }
    if (page.page.has_more && page.page.next_cursor) {
      const seen = extraCursors[slot.sk] ?? [];
      if (!seen.includes(page.page.next_cursor) && !nextCursorTarget) {
        nextCursorTarget = { sk: slot.sk, cursor: page.page.next_cursor };
      }
    }
    allSessions.push(
      ...withSessionsComputer([...page.sessions, ...(page.ancestors ?? [])], slot.src.computerId)
    );
  });

  const { roots, childrenByRoot } = groupThreadRows(allSessions);
  const totalCount = hasTotal ? summedTotal : (column.count ?? roots.length);
  const refetchAll = () => {
    for (const q of queries) void q.refetch();
  };
  const fetchNextPage = () => {
    if (!nextCursorTarget) return;
    const target = nextCursorTarget;
    setExtraCursors(prev => ({
      ...prev,
      [target.sk]: [...(prev[target.sk] ?? []), target.cursor],
    }));
  };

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
          hoverPlan.kind !== "refuse" &&
          hoverPlan.kind !== "noop" &&
          "shadow-inset-strong",
        hoverPlan?.kind === "refuse" && "ring-1 ring-destructive/50"
      )}
    >
      <header className={cn(SESSIONS_BOARD_COLUMN_HEADER, collapsed && "px-1 pt-1 pb-1")}>
        <Button
          type="button"
          size="icon-xs"
          variant="quiet"
          aria-expanded={!collapsed}
          aria-label={`${collapsed ? "Expand" : "Collapse"} ${column.label} column`}
          onClick={onToggleFold}
        >
          {collapsed ? <ChevronRight className="size-3.5" /> : <ChevronDown className="size-3.5" />}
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
            <span
              className={cn(SESSIONS_BOARD_COLUMN_COUNT, "ml-auto shrink-0")}
              data-testid={`board-label-column-count-${column.bucketId ?? "none"}`}
            >
              {totalCount}
            </span>
          </>
        ) : (
          <span className="text-micro tabular-nums text-subtle">{totalCount}</span>
        )}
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
            <div className="flex flex-col items-start gap-1.5 rounded-md border border-line bg-canvas p-2.5 text-eyebrow text-subtle">
              <span>Couldn’t load {column.label}.</span>
              <Button size="xs" variant="secondary" onClick={refetchAll}>
                Retry
              </Button>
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

          {nextCursorTarget !== null ? (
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
