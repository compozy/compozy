import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_board";
import { useLocale } from "@compozy/i18n/react";
import { ChevronLeft, CircleSlash, TriangleAlert } from "@compozy/ui/icons";
import { use, useId, useRef } from "react";

import { Alert, AlertActions, AlertDescription, Button, Spinner } from "@compozy/ui";

import { isRemoteComputerId } from "@/lib/computer-scope";
import { SessionWritableComputersContext } from "../../lib/session-list-computer";
import { cn } from "@/lib/utils";

import type { SessionLifecycleActionHandlers } from "../../hooks/use-session-lifecycle-actions";
import type { SessionsBoardColumnView, SessionsBoardFailure } from "../../hooks/use-sessions-board";
import { SessionsBoardRowsStoreContext } from "../../contexts/sessions-board-selection-context-value";
import { usePublishSessionListGroupRows } from "../../hooks/use-session-list-group-rows";
import type { SessionBoardColumnId, SessionBoardPayload } from "../../lib/session-board-contract";
import { sessionComputerOf, sessionOwnerKeyFor, sessionRowKeyFor } from "../../lib/session-row-ref";
import { SessionBoardCardSlot, slottedCard } from "./session-board-card-slot";
import { SessionsBoardCards } from "./sessions-board-cards";
import { SessionsBoardColumnGlyph } from "./sessions-board-column-glyph";
import { SessionsBoardSelectAll } from "./sessions-board-select-all";
import {
  SESSIONS_BOARD_COLUMN_BODY,
  SESSIONS_BOARD_COLUMN_COUNT,
  SESSIONS_BOARD_COLUMN_FRAME,
  SESSIONS_BOARD_FILL_COLUMN,
  SESSIONS_BOARD_COLUMN_HEADER,
  SESSIONS_BOARD_COLUMN_RAIL,
  SESSIONS_BOARD_COLUMN_TITLE,
} from "./sessions-board-frame";
import {
  SessionsBoardColumnCardsSkeleton,
  SessionsBoardColumnCountSkeleton,
} from "./sessions-board-skeleton";

const EMPTY_COPY = (locale: Locale): Record<SessionBoardColumnId, string> => ({
  get needs_you() {
    return m.session_board_nothing_needs_you({}, { locale });
  },
  get working() {
    return m.session_board_nothing_running({}, { locale });
  },
  get waiting() {
    return m.session_board_nothing_waiting_on_a_wake({}, { locale });
  },
  get in_review() {
    return m.session_board_no_open_pull_requests({}, { locale });
  },
  get done() {
    return m.session_board_nothing_finished_yet({}, { locale });
  },
});

export interface SessionsBoardColumnProps {
  column: SessionsBoardColumnView;
  currentSessionId?: string | null;
  workspaceNameOf: (session: SessionBoardPayload) => string | null;
  onOpen: (session: SessionBoardPayload) => void;
  /** The column folds into a 44 px rail: its mark, vertical title and count expand it again. */
  collapsible?: { collapsed: boolean; onToggle: () => void };
  /** Session list verbs every card offers (context menu and `…`). */
  actions?: SessionLifecycleActionHandlers;
  /**
   * `fill`: the ungrouped board, columns stretch to the canvas. `lane`: a
   * swimlane row, columns size to their cards and scroll past a cap.
   */
  layout?: "fill" | "lane";
  /** Swimlanes repeat the columns: the lane names the region and prefixes test ids. */
  regionPrefix?: string;
  testIdPrefix?: string;
  /** Where the column joins the board selection: its key and on-screen rank. */
  selectionRows?: SessionsBoardSelectionRows;
}

/** One column's entry in the board selection's published rows. */
export interface SessionsBoardSelectionRows {
  key: string;
  rank: string;
}

function sessionCountLabel(count: number, locale: Locale): string {
  return `${count} ${count === 1 ? m.session_board_unit_one({}, { locale }) : m.session_board_unit_many({}, { locale })}`;
}

// The drawer returns focus to this fold after the cards unmount.
function foldedPosition(sessions: SessionsBoardColumnView["sessions"], current?: string | null) {
  if (!current) return;
  const card = sessions.find(session => sessionOwnerKeyFor(session) === current);
  if (!card) return;
  return {
    "data-folded-session": card.id,
    "data-computer-id": card.computerId,
    "data-session-row-key": sessionRowKeyFor(card),
  };
}

/** The facet count after the title; a bar of its size until the counts load, nothing if they never do. */
function SessionsBoardColumnCount({
  column,
  testId,
}: {
  column: SessionsBoardColumnView;
  testId: string;
}) {
  if (column.loading) return <SessionsBoardColumnCountSkeleton />;
  if (column.count === undefined) return null;
  return (
    <span className={SESSIONS_BOARD_COLUMN_COUNT} data-testid={testId}>
      {column.count}
    </span>
  );
}

/**
 * One board column (`_uiux.md` S4): a flat `sunken` panel whose labelled
 * region names its count. The count comes from `facets.board`, so it covers
 * cards that are not loaded yet.
 */
export function SessionsBoardColumn({
  column,
  currentSessionId = null,
  workspaceNameOf,
  onOpen,
  collapsible,
  actions,
  layout = "fill",
  regionPrefix,
  testIdPrefix = "sessions-board",
  selectionRows,
}: SessionsBoardColumnProps) {
  const locale = useLocale();

  const bodyId = useId();
  const collapsed = collapsible?.collapsed === true;
  const count = column.count;
  const label = regionPrefix ? `${regionPrefix}, ${column.label}` : column.label;
  // A folded column keeps its selected cards, counted as hidden: they leave only the order.
  const writable = use(SessionWritableComputersContext);
  const eligible = column.sessions.filter(session => {
    const computerId = sessionComputerOf(session);
    return !isRemoteComputerId(computerId) || writable === undefined || writable.has(computerId);
  });
  const shownIds = collapsed ? [] : eligible.map(session => sessionRowKeyFor(session));
  const rows = use(SessionsBoardRowsStoreContext);
  usePublishSessionListGroupRows(
    selectionRows && rows ? rows : undefined,
    selectionRows?.key ?? column.id,
    {
      rank: selectionRows?.rank ?? "",
      sessions: eligible,
      visibleOrder: shownIds,
      // Folder moves resolve each selected session's own pair (`useSessionsBoardSelection`).
      pair: null,
      fetching: column.fetching,
      failed: column.failure !== null,
    }
  );
  const regionLabel = count === undefined ? label : `${label}, ${sessionCountLabel(count, locale)}`;
  return (
    <section
      aria-label={regionLabel}
      className={cn(
        SESSIONS_BOARD_COLUMN_FRAME,
        collapsed ? "w-11 flex-none" : layout === "fill" && SESSIONS_BOARD_FILL_COLUMN
      )}
      data-collapsed={collapsed ? "true" : undefined}
      data-testid={`${testIdPrefix}-column-${column.id}`}
    >
      <SessionsBoardColumnHeader
        bodyId={bodyId}
        collapsible={collapsible}
        column={column}
        label={label}
        shownIds={shownIds}
        testIdPrefix={testIdPrefix}
      />
      <div
        className={cn(
          SESSIONS_BOARD_COLUMN_BODY,
          layout === "lane" && "max-h-96",
          collapsed && "hidden"
        )}
        {...foldedPosition(column.sessions, collapsed ? currentSessionId : undefined)}
        data-testid={`${testIdPrefix}-column-body-${column.id}`}
        id={bodyId}
      >
        {!collapsed && (
          <SessionsBoardColumnBody
            actions={actions}
            column={column}
            currentSessionId={currentSessionId}
            onOpen={onOpen}
            regionPrefix={regionPrefix}
            testIdPrefix={testIdPrefix}
            workspaceNameOf={workspaceNameOf}
          />
        )}
      </div>
    </section>
  );
}

/**
 * The column's mark (or its select-all while cards can be selected), title, facet count, and
 * fold. A folded column's header is the whole rail: one button that expands it again.
 */
function SessionsBoardColumnHeader({
  column,
  label,
  collapsible,
  bodyId,
  shownIds,
  testIdPrefix,
}: {
  column: SessionsBoardColumnView;
  label: string;
  collapsible: SessionsBoardColumnProps["collapsible"];
  bodyId: string;
  shownIds: readonly string[];
  testIdPrefix: string;
}) {
  const locale = useLocale();

  // The pressed toggle unmounts with the fold it flips: its replacement takes focus.
  const moveFocus = useRef(false);
  const onToggle = () => {
    moveFocus.current = true;
    collapsible?.onToggle();
  };
  const focusIfMoved = (element: HTMLButtonElement | null) => {
    if (!element || !moveFocus.current) return;
    moveFocus.current = false;
    element.focus();
  };
  const count = (
    <SessionsBoardColumnCount
      column={column}
      testId={`${testIdPrefix}-column-count-${column.id}`}
    />
  );
  const toggle = collapsible
    ? {
        "aria-controls": bodyId,
        "aria-expanded": !collapsible.collapsed,
        "aria-label": `${collapsible.collapsed ? m.session_board_expand({}, { locale }) : m.session_board_collapse({}, { locale })} ${column.label}`,
        "data-testid": `${testIdPrefix}-column-toggle-${column.id}`,
        type: "button" as const,
      }
    : null;
  if (collapsible?.collapsed && toggle) {
    return (
      <button
        {...toggle}
        onClick={onToggle}
        ref={focusIfMoved}
        className={cn(
          SESSIONS_BOARD_COLUMN_RAIL,
          "transition-colors duration-fast ease-out motion-reduce:transition-none"
        )}
        title={m.session_board_expand_label({ label: column.label }, { locale })}
      >
        <SessionsBoardColumnGlyph id={column.id} />
        <span className={cn(SESSIONS_BOARD_COLUMN_TITLE, "[writing-mode:vertical-rl]")}>
          {column.label}
        </span>
        {count}
      </button>
    );
  }
  return (
    <header className={cn(SESSIONS_BOARD_COLUMN_HEADER, "group/board-select")}>
      <SessionsBoardSelectAll
        ids={shownIds}
        label={label}
        testId={`${testIdPrefix}-column-select-${column.id}`}
      >
        <SessionsBoardColumnGlyph id={column.id} />
      </SessionsBoardSelectAll>
      <h2 className={SESSIONS_BOARD_COLUMN_TITLE}>{column.label}</h2>
      {count}
      {toggle ? (
        <Button
          {...toggle}
          className="ml-auto text-subtle"
          onClick={onToggle}
          ref={focusIfMoved}
          size="icon-xs"
          variant="quiet"
        >
          <ChevronLeft />
        </Button>
      ) : null}
    </header>
  );
}

function SessionsBoardColumnBody({
  column,
  currentSessionId,
  workspaceNameOf,
  onOpen,
  actions,
  regionPrefix,
  testIdPrefix,
}: Omit<SessionsBoardColumnProps, "collapsible" | "layout"> & {
  testIdPrefix: string;
}) {
  const locale = useLocale();

  const BoardCard = slottedCard(use(SessionBoardCardSlot));
  if (column.loading) return <SessionsBoardColumnCardsSkeleton id={column.id} />;
  if (column.denied) {
    return (
      <div
        className="flex flex-1 flex-col items-center justify-center gap-2.5 px-3 py-8 text-center text-small-body text-muted-foreground"
        data-testid={`${testIdPrefix}-column-denied-${column.id}`}
        role="status"
      >
        <CircleSlash aria-hidden="true" className="size-4 text-subtle" />
        <span>
          {regionPrefix
            ? m.session_board_access_to_sessions_on_region_prefix_was_denied(
                { region_prefix: regionPrefix },
                { locale }
              )
            : m.session_board_access_to_value_sessions_was_denied(
                { value: column.label.toLowerCase() },
                { locale }
              )}
        </span>
      </div>
    );
  }
  if (column.failure === "initial") {
    return (
      <div
        className="flex flex-1 flex-col items-center justify-center gap-2.5 px-3 py-8 text-center text-small-body text-muted-foreground"
        data-testid={`${testIdPrefix}-column-error-${column.id}`}
        role="alert"
      >
        <TriangleAlert aria-hidden="true" className="size-4 text-warning" />
        <span>
          {m.session_board_couldnt_load_value_sessions({ value: column.label }, { locale })}
        </span>
        {column.canRetry !== false ? (
          <Button onClick={column.retry} size="sm" type="button" variant="secondary">
            {m.session_board_retry({}, { locale })}
          </Button>
        ) : null}
      </div>
    );
  }
  const readError = (failure: RetainedFailure) =>
    column.failure === failure ? (
      <SessionsBoardReadError
        failure={failure}
        onRetry={column.retry}
        retrying={column.retrying}
        testId={`${testIdPrefix}-read-error-${column.id}`}
      />
    ) : null;
  return (
    <>
      {readError("refresh")}
      {column.sessions.length === 0 ? (
        <div
          className="flex flex-1 items-center justify-center px-3 py-8 text-center text-small-body text-subtle"
          data-testid={`${testIdPrefix}-column-empty-${column.id}`}
        >
          {EMPTY_COPY(locale)[column.id]}
        </div>
      ) : (
        <SessionsBoardCards sessions={column.sessions} currentSessionId={currentSessionId}>
          {session => {
            const computerId = sessionComputerOf(session);
            return (
              <BoardCard
                actions={actions}
                computerId={computerId}
                current={sessionOwnerKeyFor(session) === currentSessionId}
                onOpen={onOpen}
                session={session}
                workspaceName={workspaceNameOf(session)}
              />
            );
          }}
        </SessionsBoardCards>
      )}
      {readError("more")}
      {column.hasMore && column.failure !== "more" ? (
        <SessionsBoardLoadMore
          count={column.count}
          loaded={column.sessions.length}
          loadingMore={column.loadingMore}
          onLoadMore={column.loadMore}
          testId={`${testIdPrefix}-load-more-${column.id}`}
        />
      ) : null}
    </>
  );
}

type RetainedFailure = Exclude<SessionsBoardFailure, "initial">;

const READ_ERROR_COPY = (locale: Locale): Record<RetainedFailure, string> => ({
  get more() {
    return m.session_board_couldnt_load_more_sessions({}, { locale });
  },
  get refresh() {
    return m.session_board_couldnt_refresh_showing_the_last_loaded_sessions({}, { locale });
  },
});

/**
 * A failed later read over cards that stay usable: the next page, or a
 * background re-read. The retry is local to this column or bar.
 */
export function SessionsBoardReadError({
  failure,
  retrying,
  onRetry,
  testId,
  className,
}: {
  failure: RetainedFailure;
  retrying: boolean;
  onRetry: () => void;
  testId: string;
  className?: string;
}) {
  const locale = useLocale();

  return (
    <Alert
      className={cn("shrink-0", className)}
      data-testid={testId}
      role={failure === "more" ? "alert" : "status"}
      variant="neutral"
    >
      <TriangleAlert aria-hidden="true" className="text-warning" />
      <AlertDescription className="text-small-body">
        {READ_ERROR_COPY(locale)[failure]}
      </AlertDescription>
      <AlertActions>
        <Button
          aria-busy={retrying || undefined}
          disabled={retrying}
          onClick={onRetry}
          size="sm"
          type="button"
          variant="secondary"
        >
          {retrying ? <Spinner aria-hidden="true" data-icon="inline-start" /> : null}
          {m.session_board_retry({}, { locale })}
        </Button>
      </AlertActions>
    </Alert>
  );
}

export function SessionsBoardLoadMore({
  loaded,
  count,
  loadingMore,
  onLoadMore,
  testId,
}: {
  loaded: number;
  count: number | undefined;
  loadingMore: boolean;
  onLoadMore: () => void;
  testId: string;
}) {
  const locale = useLocale();

  return (
    <Button
      aria-busy={loadingMore || undefined}
      className="mt-1 shrink-0 self-center"
      data-testid={testId}
      disabled={loadingMore}
      onClick={onLoadMore}
      size="sm"
      type="button"
      variant="quiet"
    >
      {loadingMore ? <Spinner aria-hidden="true" data-icon="inline-start" /> : null}
      {m.session_board_load_more({}, { locale })}
      {count !== undefined ? (
        <span className="font-mono text-mono-id text-faint tabular-nums">
          {loaded} {m.session_board_of({}, { locale })} {count}
        </span>
      ) : null}
    </Button>
  );
}
