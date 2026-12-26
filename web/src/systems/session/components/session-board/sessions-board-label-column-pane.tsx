import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_board";
import { useLocale } from "@compozy/i18n/react";
import { useEffectEvent, useLayoutEffect } from "react";
import { ChevronDown, ChevronRight } from "@compozy/ui/icons";

import { Button, Pill, Spinner, cn } from "@compozy/ui";
import type { ComputerId } from "@/lib/computer-scope";
import type { DataScope } from "@/systems/workspace";

import type { SessionLifecycleActionHandlers } from "../../hooks/use-session-lifecycle-actions";
import type { SessionLabelSourcesModel } from "../../hooks/use-session-label-sources";
import { useBoardLabelColumnPaneData } from "../../hooks/use-sessions-board-label-column-pane";
import { useSessionsBoardLabelColumnSelection } from "../../hooks/use-sessions-board-view-selection";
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
import { withBoardSectionOccurrence } from "../../lib/session-board-occurrence";
import { sessionListGroupRank } from "../../lib/session-list-group-rows";
import {
  sessionComputerOf,
  sessionRowKey,
  sessionRowKeyFor,
  withSessionComputer,
} from "../../lib/session-row-ref";
import type { SessionListFilters, SessionPayload } from "../../types";
import { SessionBoardLabelCard } from "./session-board-label-card";
import {
  SESSIONS_BOARD_COLUMN_BODY,
  SESSIONS_BOARD_COLUMN_COUNT,
  SESSIONS_BOARD_COLUMN_FRAME,
  SESSIONS_BOARD_FILL_COLUMN,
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
  selectionRank: readonly number[];
  /** A Multiple group stamps this key on every card, so copies of a root stay apart; else `null`. */
  occurrenceKey: string | null;
}

function boardLabelColumnFrameClassName(collapsed: boolean, hoverPlan: BoardLabelDropPlan | null) {
  return cn(
    SESSIONS_BOARD_COLUMN_FRAME,
    "transition-colors",
    collapsed ? "w-11 flex-none items-center py-2" : SESSIONS_BOARD_FILL_COLUMN,
    hoverPlan &&
      hoverPlan.kind !== "noop" &&
      (hoverPlan.kind === "refuse"
        ? "ring-2 ring-destructive/60"
        : "ring-2 ring-brand/60 bg-brand-tint/20")
  );
}

function formatPartialLoadMessage(
  failedFirstSources: readonly { name: string }[],
  failedMoreSources: readonly { name: string }[],
  locale: Locale
) {
  if (failedMoreSources.length > 0 && failedFirstSources.length === 0) {
    return m.session_board_couldnt_load_more_from_value(
      {
        value: [...new Set(failedMoreSources.map(s => s.name))].join(", "),
      },
      { locale }
    );
  }
  const names = [
    ...new Set([...failedFirstSources.map(s => s.name), ...failedMoreSources.map(s => s.name)]),
  ];
  return m.session_board_couldnt_load_value({ value: names.join(", ") }, { locale });
}

function BoardLabelColumnHeader({
  column,
  collapsed,
  totalCount,
  onToggleFold,
}: {
  column: SessionBoardLabelColumnIdentity;
  collapsed: boolean;
  totalCount: number | undefined;
  onToggleFold: () => void;
}) {
  const locale = useLocale();

  const bucketSuffix = column.bucketId ?? "none";
  return (
    <header className={cn(SESSIONS_BOARD_COLUMN_HEADER, collapsed && "flex-col px-1")}>
      <Button
        type="button"
        size="icon-xs"
        variant="quiet"
        aria-expanded={!collapsed}
        aria-label={
          collapsed
            ? m.session_board_expand_label({ label: column.label }, { locale })
            : m.session_board_collapse_label({ label: column.label }, { locale })
        }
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
            data-testid={`board-label-column-heading-${bucketSuffix}`}
            className={cn(
              SESSIONS_BOARD_COLUMN_TITLE,
              "min-w-0 truncate rounded-xs outline-none focus-visible:shadow-focus-ring"
            )}
          >
            {column.label}
          </h3>
          {column.archived ? (
            <span className="text-micro text-subtle">
              {m.session_board_archived({}, { locale })}
            </span>
          ) : null}
          {totalCount !== undefined ? (
            <span
              className={cn(SESSIONS_BOARD_COLUMN_COUNT, "ml-auto shrink-0")}
              data-testid={`board-label-column-count-${bucketSuffix}`}
            >
              {totalCount}
            </span>
          ) : null}
        </>
      ) : totalCount !== undefined ? (
        <span
          className="text-micro tabular-nums text-subtle"
          data-testid={`board-label-column-count-${bucketSuffix}`}
        >
          {totalCount}
        </span>
      ) : null}
    </header>
  );
}

function BoardLabelColumnDropHint({
  column,
  hoverPlan,
}: {
  column: SessionBoardLabelColumnIdentity;
  hoverPlan: BoardLabelDropPlan | null;
}) {
  if (!hoverPlan || hoverPlan.kind === "noop") return null;
  return (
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
  );
}

type BoardLabelPaneData = ReturnType<typeof useBoardLabelColumnPaneData>;

/** The column's cards as shown: owned by their computer, stamped with the column's occurrence. */
function paneShownRoots(
  roots: readonly SessionPayload[],
  computerId: ComputerId,
  occurrenceKey: string | null
): SessionPayload[] {
  return withBoardSectionOccurrence(
    roots.map(root => withSessionComputer(root, sessionComputerOf(root, computerId))),
    occurrenceKey
  );
}

function EmptyLabelColumn({
  column,
  pane,
}: {
  column: SessionBoardLabelColumnIdentity;
  pane: BoardLabelPaneData;
}) {
  const locale = useLocale();

  const bucketSuffix = column.bucketId ?? "none";
  if (pane.isLoading) {
    return (
      <div className="flex items-center gap-2 px-2 py-4 text-eyebrow text-subtle">
        <Spinner className="size-3.5" />
        {m.session_board_loading({}, { locale })}
      </div>
    );
  }
  if (pane.isError) {
    return (
      <div
        role="alert"
        data-testid={`board-label-column-error-${bucketSuffix}`}
        className="flex flex-col items-start gap-1.5 rounded-md border border-line bg-canvas p-2.5 text-eyebrow text-subtle"
      >
        {pane.deniedSources.length > 0 ? (
          <span data-testid={`board-label-column-denied-${bucketSuffix}`}>
            {m.session_board_access_denied_for({}, { locale })}{" "}
            {[...new Set(pane.deniedSources.map(s => s.name))].join(", ")}.
          </span>
        ) : null}
        {pane.failedFirstSources.length > 0 || pane.failedMoreSources.length > 0 ? (
          <span>
            {m.session_board_couldnt_load_2({}, { locale })} {column.label}.
          </span>
        ) : null}
        {pane.canRetry ? (
          <Button size="xs" variant="secondary" onClick={pane.retryFailed}>
            {m.session_board_retry({}, { locale })}
          </Button>
        ) : null}
      </div>
    );
  }
  return (
    <p className="px-2 py-6 text-center text-eyebrow text-subtle">
      {column.archived
        ? m.session_board_no_sessions({}, { locale })
        : m.session_board_drop_a_session_here_for_label({ label: column.label }, { locale })}
    </p>
  );
}

function BoardLabelColumnCardsSection({
  props,
  pane,
  shownRoots,
}: {
  props: BoardLabelColumnPaneProps;
  pane: BoardLabelPaneData;
  shownRoots: readonly SessionPayload[];
}) {
  const { column, columns, computerId, profileId, labelSources } = props;
  if (pane.roots.length === 0) return <EmptyLabelColumn column={column} pane={pane} />;
  return (
    <>
      {pane.roots.map((root, index) => {
        const cardComputer = sessionComputerOf(root, computerId);
        const rootKey = sessionRowKey({ computerId: cardComputer, sessionId: root.id });
        // The card shows this column's copy of the root; moves still act on the root itself.
        const shown = shownRoots[index]!;
        const cardCatalog = labelSources.bySourceKey.get(
          sourceCatalogKey(cardComputer, root.profile_name || profileId)
        );
        const cardReadOnly =
          props.readOnly || cardCatalog?.status === "offline" || cardCatalog?.canManage === false;
        return (
          <SessionBoardLabelCard
            key={sessionRowKeyFor(shown)}
            root={shown as SessionBoardPayload}
            descendants={pane.childrenByRoot.get(rootKey) ?? []}
            computerId={cardComputer}
            workspaceName={props.workspaceNameOf(root as SessionBoardPayload)}
            currentSessionId={props.currentSessionId}
            pending={props.pendingCardId === root.id}
            readOnly={cardReadOnly}
            columns={columns}
            planMoveToColumn={target => props.planMoveForCard(root, target)}
            onMoveToColumn={target => props.onMoveCard(root, target)}
            onDragStartCard={() => props.onDragStartCard(root)}
            onDragEndCard={props.onDragEndCard}
            onOpen={props.onOpen}
            actions={props.actions}
          />
        );
      })}
    </>
  );
}

function BoardLabelColumnFooterNotices({
  bucketSuffix,
  pane,
}: {
  bucketSuffix: string;
  pane: BoardLabelPaneData;
}) {
  const locale = useLocale();

  const hasRoots = pane.roots.length > 0;
  const hasPartialFailure = pane.failedFirstSources.length > 0 || pane.failedMoreSources.length > 0;
  return (
    <>
      {hasRoots && pane.deniedSources.length > 0 ? (
        <div
          role="status"
          data-testid={`board-label-column-denied-${bucketSuffix}`}
          className="rounded-md border border-line bg-canvas px-2.5 py-2 text-eyebrow text-subtle"
        >
          {m.session_board_access_denied_for({}, { locale })}{" "}
          {[...new Set(pane.deniedSources.map(s => s.name))].join(", ")}.
        </div>
      ) : null}

      {hasRoots && hasPartialFailure ? (
        <div
          role="alert"
          data-testid={`board-label-column-partial-error-${bucketSuffix}`}
          className="flex flex-col items-start gap-1.5 rounded-md border border-line bg-canvas p-2.5 text-eyebrow text-subtle"
        >
          <span>
            {formatPartialLoadMessage(pane.failedFirstSources, pane.failedMoreSources, locale)}
          </span>
          {pane.canRetry ? (
            <Button size="xs" variant="secondary" onClick={pane.retryFailed}>
              {m.session_board_retry({}, { locale })}
            </Button>
          ) : null}
        </div>
      ) : null}

      {pane.nextTarget !== null ? (
        <Button
          type="button"
          size="xs"
          variant="ghost"
          disabled={pane.isFetchingNextPage}
          onClick={pane.fetchNextPage}
        >
          {pane.isFetchingNextPage
            ? m.session_board_loading({}, { locale })
            : m.session_board_load_more({}, { locale })}
        </Button>
      ) : null}
    </>
  );
}

export function BoardLabelColumnPane(props: BoardLabelColumnPaneProps) {
  const {
    column,
    collapsed,
    onToggleFold,
    scope,
    sourceCatalog,
    activeSources,
    labelView,
    labelSources,
    baseFilters,
    matchedWorkspaceIdsByComputer,
    headStatusBySource,
    boardSort = "last_activity",
    together = false,
    hoverPlan,
    onDragOverColumn,
    onDragLeaveColumn,
    onDropOnColumn,
    onDeniedSourcesChange,
  } = props;
  const pane = useBoardLabelColumnPaneData({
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

  const reportDenied = useEffectEvent((key: string, sources: readonly string[]) => {
    onDeniedSourcesChange?.(key, sources);
  });
  const deniedSksKey = JSON.stringify([...new Set(pane.deniedSources.map(src => src.sk))].sort());
  useLayoutEffect(() => {
    reportDenied(column.key, JSON.parse(deniedSksKey) as string[]);
  }, [column.key, deniedSksKey]);
  useLayoutEffect(() => () => reportDenied(column.key, []), [column.key]);

  const shownRoots = paneShownRoots(pane.roots, props.computerId, props.occurrenceKey);
  useSessionsBoardLabelColumnSelection({
    key: props.occurrenceKey,
    rank: sessionListGroupRank(props.selectionRank),
    collapsed,
    sessions: props.readOnly ? [] : shownRoots,
    fetching: pane.isLoading || pane.isFetchingNextPage,
    failed: pane.isError,
  });

  const bucketSuffix = column.bucketId ?? "none";

  return (
    <section
      data-testid={`board-label-column-${bucketSuffix}`}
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
      className={boardLabelColumnFrameClassName(collapsed, hoverPlan)}
    >
      <BoardLabelColumnHeader
        collapsed={collapsed}
        column={column}
        onToggleFold={onToggleFold}
        totalCount={pane.totalCount}
      />

      {!collapsed ? <BoardLabelColumnDropHint column={column} hoverPlan={hoverPlan} /> : null}

      {!collapsed ? (
        <div className={SESSIONS_BOARD_COLUMN_BODY}>
          <BoardLabelColumnCardsSection pane={pane} props={props} shownRoots={shownRoots} />
          <BoardLabelColumnFooterNotices bucketSuffix={bucketSuffix} pane={pane} />
        </div>
      ) : null}
    </section>
  );
}
