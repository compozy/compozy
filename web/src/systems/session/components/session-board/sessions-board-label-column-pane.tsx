import { useInfiniteQuery } from "@tanstack/react-query";
import { ChevronDown, ChevronRight } from "@compozy/ui/icons";

import { Button, Pill, Spinner, cn } from "@compozy/ui";
import type { ComputerId } from "@/lib/computer-scope";
import type { DataScope } from "@/systems/workspace";

import type { SessionLifecycleActionHandlers } from "../../hooks/use-session-lifecycle-actions";
import type { SessionLabelSourcesModel } from "../../hooks/use-session-label-sources";
import type { SessionBoardPayload } from "../../lib/session-board-contract";
import type {
  BoardLabelDropPlan,
  SessionBoardLabelColumnIdentity,
} from "../../lib/session-board-label-columns";
import { sessionBoardPageOptions } from "../../lib/session-catalog-options";
import { sessionCatalogScopedFilters } from "../../lib/session-catalog-scope";
import { sourceCatalogKey } from "../../lib/session-labels-model";
import { compileLabelReadForSource } from "../../lib/session-labels-query-model";
import type { SessionLabelViewState } from "../../lib/session-labels-types";
import { withSessionsComputer } from "../../lib/session-row-ref";
import type { SessionListFilters, SessionPayload } from "../../types";
import { SessionBoardLabelCard } from "./session-board-label-card";

function groupThreadRows(sessions: readonly SessionPayload[]) {
  const roots: SessionPayload[] = [];
  const childrenByRoot = new Map<string, SessionPayload[]>();
  for (const session of sessions) {
    const rootId = session.label_root_id || session.id;
    if (session.id === rootId) {
      roots.push(session);
    } else {
      const list = childrenByRoot.get(rootId) ?? [];
      list.push(session);
      childrenByRoot.set(rootId, list);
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
  profileId,
  computerId,
  sourceCatalog,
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
  const sk = sourceCatalogKey(computerId, profileId);
  const localBucketId = column.bucketId === null ? null : (column.sourceLabelId.get(sk) ?? null);
  const compiled = sourceCatalog
    ? compileLabelReadForSource({
        view: labelView,
        facets: labelSources.facets,
        source: sourceCatalog,
        mode: "board",
        useCommonSortOrder: false,
        bucketId: localBucketId,
      })
    : null;
  const pageFilters = sessionCatalogScopedFilters(
    scope,
    { ...baseFilters, ...compiled?.params, label_view: "threads" },
    { profile: profileId }
  );
  const query = useInfiniteQuery({
    ...sessionBoardPageOptions(pageFilters, computerId),
    enabled:
      !collapsed &&
      scope !== null &&
      Boolean(compiled && !compiled.impossible && !compiled.blockedByCatalog) &&
      (column.bucketId === null || localBucketId !== null),
  });

  const allSessions = withSessionsComputer(
    (query.data?.pages ?? []).flatMap(page => [...page.sessions, ...(page.ancestors ?? [])]),
    computerId
  );
  const { roots, childrenByRoot } = groupThreadRows(allSessions);
  const totalCount = query.data?.pages[0]?.page.total ?? column.count ?? roots.length;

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
        "flex shrink-0 flex-col rounded-lg border border-line-soft bg-sunken/60 transition-colors",
        collapsed ? "w-12 items-center py-2" : "w-76 min-w-72",
        hoverPlan &&
          hoverPlan.kind !== "refuse" &&
          hoverPlan.kind !== "noop" &&
          "border-brand-strong bg-brand-tint/15",
        hoverPlan?.kind === "refuse" && "border-destructive/50"
      )}
    >
      <header className="flex items-center gap-1.5 px-2.5 py-2 text-small-body font-medium text-fg">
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
            <h3 className="min-w-0 truncate">{column.label}</h3>
            {column.archived ? <span className="text-micro text-subtle">Archived</span> : null}
            <span
              className="ml-auto shrink-0 text-eyebrow tabular-nums text-subtle"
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
        <div className="flex min-h-0 flex-1 flex-col gap-2 overflow-y-auto px-2 pb-2">
          {query.isLoading ? (
            <div className="flex items-center gap-2 px-2 py-4 text-eyebrow text-subtle">
              <Spinner className="size-3.5" />
              Loading…
            </div>
          ) : query.isError ? (
            <div className="flex flex-col items-start gap-1.5 rounded-md border border-line bg-canvas p-2.5 text-eyebrow text-subtle">
              <span>Couldn’t load {column.label}.</span>
              <Button size="xs" variant="secondary" onClick={() => void query.refetch()}>
                Retry
              </Button>
            </div>
          ) : roots.length === 0 ? (
            <p className="px-2 py-6 text-center text-eyebrow text-subtle">
              {column.archived ? "No sessions." : `Drop a session here for ${column.label}.`}
            </p>
          ) : (
            roots.map(root => (
              <SessionBoardLabelCard
                key={root.id}
                root={root as SessionBoardPayload}
                descendants={childrenByRoot.get(root.id) ?? []}
                computerId={computerId}
                workspaceName={workspaceNameOf(root as SessionBoardPayload)}
                currentSessionId={currentSessionId}
                pending={pendingCardId === root.id}
                readOnly={readOnly}
                columns={columns}
                planMoveToColumn={target => planMoveForCard(root, target)}
                onMoveToColumn={target => onMoveCard(root, target)}
                onDragStartCard={() => onDragStartCard(root)}
                onDragEndCard={onDragEndCard}
                onOpen={onOpen}
                actions={actions}
              />
            ))
          )}

          {query.hasNextPage ? (
            <Button
              type="button"
              size="xs"
              variant="ghost"
              disabled={query.isFetchingNextPage}
              onClick={() => void query.fetchNextPage({ cancelRefetch: false })}
            >
              {query.isFetchingNextPage ? "Loading…" : "Load more"}
            </Button>
          ) : null}
        </div>
      ) : null}
    </section>
  );
}
