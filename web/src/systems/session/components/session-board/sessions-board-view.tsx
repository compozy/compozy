import * as m from "@compozy/i18n/messages/session_board";
import { useLocale } from "@compozy/i18n/react";
import { TriangleAlert } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import { Alert, AlertActions, AlertDescription, Button, cn } from "@compozy/ui";

import type { SessionLifecycleActionHandlers } from "../../hooks/use-session-lifecycle-actions";
import type {
  SessionsBoardComputerBand,
  SessionsBoardView as SessionsBoardModel,
} from "../../hooks/use-sessions-board";
import type { SessionBoardPayload } from "../../lib/session-board-contract";
import { SessionsBoardShelfBar } from "./sessions-board-shelf-bar";
import {
  SessionsBoardColumnsRow,
  SessionsBoardLanesFailure,
  type SessionsBoardColumnsRowProps,
} from "./sessions-board-columns-row";
import {
  SESSIONS_BOARD_FRAME,
  SESSIONS_BOARD_LANES,
  SESSIONS_BOARD_SCROLLER,
} from "./sessions-board-frame";
import { SessionsBoardLanesSkeleton } from "./sessions-board-skeleton";

/** What every columns row of the board shares: the column folds, the card verbs and the opener. */
export type SessionsBoardRow = Omit<SessionsBoardColumnsRowProps, "columns" | "layout">;

export interface SessionsBoardViewProps {
  board: SessionsBoardModel;
  currentSessionId?: string | null;
  onOpen: (session: SessionBoardPayload) => void;
  /** The session list's lifecycle verbs; every card then offers them. */
  actions?: SessionLifecycleActionHandlers;
  /** Folded columns by id: one fold covers the column in every swimlane. */
  collapsedColumns: SessionsBoardRow["collapsedColumns"];
  onColumnCollapsedChange: SessionsBoardRow["onColumnCollapsedChange"];
  /** Above the columns or lanes: the board's always-on row. */
  header?: ReactNode;
  /** One swimlane per Group-by group; each lane reads its own columns. */
  renderLane?: (
    lane: NonNullable<SessionsBoardModel["lanes"]>[number],
    row: SessionsBoardRow
  ) => ReactNode;
  /** One computer band per enabled computer under Separate (`F13`). */
  renderBand?: (band: SessionsBoardComputerBand, row: SessionsBoardRow, rank: number) => ReactNode;
  /** Dynamic label-column board replacing runtime status columns when `Columns` selects a label group. */
  labelColumns?: ReactNode;
}

/**
 * The Sessions board's presentation (`_uiux.md` S4): the derived columns in a horizontally
 * scrolling row on the canvas, plus the Later and Archive bars, or one swimlane per group through
 * `renderLane`, or computer bands through `renderBand`.
 */
export function SessionsBoardView({
  board,
  currentSessionId = null,
  onOpen,
  actions,
  collapsedColumns,
  onColumnCollapsedChange,
  header,
  renderLane,
  renderBand,
  labelColumns,
}: SessionsBoardViewProps) {
  const row: SessionsBoardRow = {
    actions,
    currentSessionId,
    collapsedColumns,
    onColumnCollapsedChange,
    onOpen,
    workspaceNameOf: board.workspaceNameOf,
  };
  const bands = board.computerBands ?? null;
  return (
    <div className={SESSIONS_BOARD_FRAME} data-testid="sessions-board">
      <div className={SESSIONS_BOARD_SCROLLER}>
        {header}
        {labelColumns !== undefined ? (
          labelColumns
        ) : bands !== null ? (
          <div className={cn(SESSIONS_BOARD_LANES, "gap-4")} data-testid="sessions-board-bands">
            {bands.map((band, index) => renderBand?.(band, row, index))}
          </div>
        ) : board.lanes === null ? (
          <SessionsBoardColumnsRow
            {...row}
            columns={board.columns}
            layout="fill"
            selectionRow={{ key: "board", rank: 0 }}
          />
        ) : (
          <>
            <SessionsBoardLayoutWarning error={board.layoutError} />
            <SessionsBoardLanes board={board} renderLane={renderLane} row={row} />
          </>
        )}
      </div>
      <SessionsBoardShelfBar
        actions={actions}
        onOpen={onOpen}
        page={board.later}
        shelf="later"
        workspaceNameOf={board.workspaceNameOf}
      />
      <SessionsBoardShelfBar
        actions={actions}
        onOpen={onOpen}
        page={board.archive}
        shelf="archive"
        workspaceNameOf={board.workspaceNameOf}
      />
    </div>
  );
}

/** The saved project order failed to load: the retry shows in every state of the lanes. */
function SessionsBoardLayoutWarning({ error }: { error: SessionsBoardModel["layoutError"] }) {
  const locale = useLocale();

  if (!error) return null;
  return (
    <Alert className="mb-2 w-auto px-2.5 py-2" role="status" variant="warning">
      <TriangleAlert aria-hidden="true" />
      <AlertDescription>{m.session_board_couldnt_load_folders({}, { locale })}</AlertDescription>
      <AlertActions>
        <Button onClick={error.retry} size="xs" type="button" variant="secondary">
          {m.session_board_retry({}, { locale })}
        </Button>
      </AlertActions>
    </Alert>
  );
}

function SessionsBoardLanes({
  board,
  row,
  renderLane,
}: {
  board: SessionsBoardModel;
  row: SessionsBoardRow;
  renderLane: SessionsBoardViewProps["renderLane"];
}) {
  const locale = useLocale();

  if (board.lanesError) return <SessionsBoardLanesFailure onRetry={board.lanesError.retry} />;
  if (board.lanesLoading) return <SessionsBoardLanesSkeleton />;
  if (board.lanesDenied) {
    if (board.failedComputers?.some(item => item.denied)) return null;
    return (
      <p
        className="px-3 py-8 text-center text-small-body text-muted-foreground"
        data-testid="sessions-board-lanes-denied"
        role="status"
      >
        {m.session_board_access_to_sessions_on({}, { locale })} {board.lanesDenied.computerName}{" "}
        {m.session_board_was_denied({}, { locale })}
      </p>
    );
  }
  if (board.lanes === null || board.lanes.length === 0) {
    return (
      <p
        className="px-3 py-8 text-center text-small-body text-muted-foreground"
        data-testid="sessions-board-lanes-empty"
      >
        {m.session_board_no_sessions_yet({}, { locale })}
      </p>
    );
  }
  return (
    <div className={SESSIONS_BOARD_LANES} data-testid="sessions-board-lanes">
      {board.lanes.map((lane, index) =>
        renderLane?.(lane, {
          ...row,
          selectionRow: { key: `lane:${lane.group.key}`, rank: index },
        })
      )}
    </div>
  );
}
