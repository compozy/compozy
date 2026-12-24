import * as m from "@compozy/i18n/messages/session_board";
import { useLocale } from "@compozy/i18n/react";
import { isRemoteComputerId } from "@/lib/computer-scope";
import { ScopedComputerBoardFailureStrip } from "@/systems/computers";
import type { ProfileScopeParams } from "@/systems/profiles";
import type { DataScope } from "@/systems/workspace";

import { SessionLabelGroupsContext } from "../../contexts/session-label-groups-context-value";
import { SessionMenuOpenContext } from "../../contexts/session-menu-open-context-value";
import type { SessionLabelSourcesModel } from "../../hooks/use-session-label-sources";
import type { SessionLifecycleActionHandlers } from "../../hooks/use-session-lifecycle-actions";
import { useSharedEntries, useStableHandlers } from "../../hooks/use-session-list-row-wiring";
import { useSessionBoardColumnFolds } from "../../hooks/use-session-window-view-state";
import type { SessionsBoardView as SessionsBoardModel } from "../../hooks/use-sessions-board";
import type { SessionBoardPayload } from "../../lib/session-board-contract";
import { sourceCatalogKey } from "../../lib/session-labels-model";
import type { SessionLabelViewState } from "../../lib/session-labels-types";
import {
  SessionListComputerContext,
  SessionWritableComputersContext,
} from "../../lib/session-list-computer";
import type { SessionListTarget } from "../../types";
import { AlwaysOnArchiveDialog } from "../always-on/always-on-archive-dialog";
import { SessionCatalogMetadataProvider } from "../session-catalog-metadata-provider";
import { SessionBoardCard } from "./session-board-card";
import { SessionBoardCardSlot } from "./session-board-card-slot";
import { SessionsBoardComputerBandView } from "./sessions-board-computer-band";
import { SessionsBoardLabelColumns } from "./sessions-board-label-columns";
import { SessionsBoardStatusLabelLanes } from "./sessions-board-status-label-lanes";
import { SessionsBoardSwimlane } from "./sessions-board-swimlane";
import { SessionsBoardView } from "./sessions-board-view";

export interface SessionsBoardLabelConfig {
  scope: DataScope | null;
  lens: ProfileScopeParams;
  labelView: SessionLabelViewState;
  labelSources: SessionLabelSourcesModel;
  onLabelViewChange: (next: SessionLabelViewState) => void;
  onToggleFold: (foldKey: string, defaultCollapsed?: boolean) => void;
}

export interface SessionsBoardProps {
  board: SessionsBoardModel;
  currentSessionId?: string | null;
  onOpen: (session: SessionBoardPayload) => void;
  /** The session list's lifecycle verbs; every card then offers them. */
  actions?: SessionLifecycleActionHandlers;
  /** Label columns & catalog lookup for Kanban (`_uiux.md` §F). */
  labelBoard?: SessionsBoardLabelConfig;
}

function resolveBoardLens(
  computerId: SessionsBoardModel["scopedComputerId"],
  lens: ProfileScopeParams
): ProfileScopeParams {
  return computerId && isRemoteComputerId(computerId) ? { all_profiles: true } : lens;
}

function SessionsBoardLabelColumnsHost({
  board,
  labelBoard,
  labelTogether,
  currentSessionId,
  onOpen,
  actions,
}: {
  board: SessionsBoardModel;
  labelBoard: SessionsBoardLabelConfig;
  labelTogether: boolean;
  currentSessionId?: string | null;
  onOpen: (session: SessionBoardPayload) => void;
  actions?: SessionLifecycleActionHandlers;
}) {
  const locale = useLocale();

  if (board.computerBands && board.computerBands.length > 0) {
    return (
      <div
        className="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto pb-4"
        data-testid="sessions-board-label-computer-bands"
      >
        {board.computerBands.map((band, bandIndex) => (
          <section
            key={band.source.key}
            className="flex flex-col gap-2"
            data-testid={`sessions-board-label-band-${band.source.key}`}
          >
            <header className="flex items-center gap-2 px-4 pt-2 text-small-body font-medium text-fg">
              <span>{band.source.name}</span>
              {band.source.read === "offline" ? (
                <span className="text-micro text-subtle">
                  {m.session_board_offline({}, { locale })}
                </span>
              ) : null}
            </header>
            <SessionsBoardLabelColumns
              actions={actions}
              bandComputerId={band.source.key}
              bandIndex={bandIndex}
              baseFilters={board.labelReadContext?.baseFilters}
              boardSort={board.labelReadContext?.sort}
              canOperate={band.source.canOperate}
              computerId={band.source.key}
              currentSessionId={currentSessionId}
              labelSources={labelBoard.labelSources}
              labelView={labelBoard.labelView}
              lens={resolveBoardLens(band.source.key, labelBoard.lens)}
              matchedWorkspaceIdsByComputer={board.labelReadContext?.matchedWorkspaceIdsByComputer}
              offline={band.source.read === "offline"}
              onLabelViewChange={labelBoard.onLabelViewChange}
              onOpen={onOpen}
              onToggleFold={labelBoard.onToggleFold}
              scope={labelBoard.scope}
              workspaceNameOf={band.workspaceNameOf}
            />
          </section>
        ))}
      </div>
    );
  }
  return (
    <SessionsBoardLabelColumns
      actions={actions}
      bandComputerId={board.scopedComputerId}
      baseFilters={board.labelReadContext?.baseFilters}
      boardSort={board.labelReadContext?.sort}
      computerId={board.scopedComputerId}
      currentSessionId={currentSessionId}
      labelSources={labelBoard.labelSources}
      labelView={labelBoard.labelView}
      lens={resolveBoardLens(board.scopedComputerId, labelBoard.lens)}
      matchedWorkspaceIdsByComputer={board.labelReadContext?.matchedWorkspaceIdsByComputer}
      onLabelViewChange={labelBoard.onLabelViewChange}
      onOpen={onOpen}
      onToggleFold={labelBoard.onToggleFold}
      scope={labelBoard.scope}
      together={labelTogether}
      workspaceNameOf={board.workspaceNameOf}
    />
  );
}

function SessionsBoardLabelSwimlanesHost({
  board,
  labelBoard,
  labelTogether,
  folds,
  currentSessionId,
  onOpen,
  actions,
}: {
  board: SessionsBoardModel;
  labelBoard: SessionsBoardLabelConfig;
  labelTogether: boolean;
  folds: ReturnType<typeof useSessionBoardColumnFolds>;
  currentSessionId?: string | null;
  onOpen: (session: SessionBoardPayload) => void;
  actions?: SessionLifecycleActionHandlers;
}) {
  const locale = useLocale();

  if (board.computerBands && board.computerBands.length > 0) {
    return (
      <div
        className="flex min-h-0 flex-1 flex-col gap-4 pb-4"
        data-testid="sessions-board-label-lanes-computer-bands"
      >
        {board.computerBands.map((band, bandIndex) => (
          <section
            key={band.source.key}
            className="flex flex-col gap-2"
            data-testid={`sessions-board-label-lanes-band-${band.source.key}`}
          >
            <header className="flex items-center gap-2 px-1 pt-2 text-small-body font-medium text-fg">
              <span>{band.source.name}</span>
              {band.source.read === "offline" ? (
                <span className="text-micro text-subtle">
                  {m.session_board_offline({}, { locale })}
                </span>
              ) : null}
            </header>
            <SessionsBoardStatusLabelLanes
              actions={actions}
              bandComputerId={band.source.key}
              bandSource={band.source}
              baseFilters={board.labelReadContext?.baseFilters}
              boardSort={board.labelReadContext?.sort}
              collapsedColumns={folds.collapsed}
              computerId={band.source.key}
              currentSessionId={currentSessionId}
              labelSources={labelBoard.labelSources}
              labelView={labelBoard.labelView}
              lens={resolveBoardLens(band.source.key, labelBoard.lens)}
              matchedWorkspaceIdsByComputer={board.labelReadContext?.matchedWorkspaceIdsByComputer}
              offline={band.source.read === "offline"}
              onColumnCollapsedChange={folds.setCollapsed}
              onLabelViewChange={labelBoard.onLabelViewChange}
              onOpen={onOpen}
              onToggleFold={labelBoard.onToggleFold}
              rankOffset={bandIndex * 100}
              scope={labelBoard.scope}
              workspaceNameOf={band.workspaceNameOf}
            />
          </section>
        ))}
      </div>
    );
  }
  return (
    <SessionsBoardStatusLabelLanes
      actions={actions}
      bandComputerId={board.scopedComputerId}
      baseFilters={board.labelReadContext?.baseFilters}
      boardSort={board.labelReadContext?.sort}
      collapsedColumns={folds.collapsed}
      computerId={board.scopedComputerId}
      currentSessionId={currentSessionId}
      labelSources={labelBoard.labelSources}
      labelView={labelBoard.labelView}
      lens={resolveBoardLens(board.scopedComputerId, labelBoard.lens)}
      matchedWorkspaceIdsByComputer={board.labelReadContext?.matchedWorkspaceIdsByComputer}
      onColumnCollapsedChange={folds.setCollapsed}
      onLabelViewChange={labelBoard.onLabelViewChange}
      onOpen={onOpen}
      onToggleFold={labelBoard.onToggleFold}
      scope={labelBoard.scope}
      together={labelTogether}
      workspaceNameOf={board.workspaceNameOf}
    />
  );
}

/**
 * The Sessions board (`_uiux.md` S4): the derived columns in a horizontally
 * scrolling row on the canvas, plus the Archive bar. Column folds persist with the window. Grouped by project or
 * profile, each group becomes a swimlane holding its own row of the same
 * columns. Placement is the daemon's (`board_column`); there is no drag and drop.
 * This container binds the live cards and lanes to `SessionsBoardView`.
 */
export function SessionsBoard({ actions, onOpen, ...rest }: SessionsBoardProps) {
  // Every card holds these, and their owners rebuild them on each catalog read. One identity while
  // nothing changed lets the memoized cards sleep through the read.
  const handlers = useStableHandlers({ onOpen });
  const props = { ...rest, actions: useStableHandlers(actions), onOpen: handlers.onOpen };
  const writableComputers = useSharedEntries(props.board.writableComputers);
  const computerBySessionId = useSharedEntries(props.board.computerBySessionId);
  const folds = useSessionBoardColumnFolds();
  // A card's menu opens a rolled-up item's child session in the drawer, like a card click.
  const openTarget = (session: SessionListTarget) => props.onOpen(session as SessionBoardPayload);
  const banded = (props.board.computerBands ?? null) !== null;
  const boardSessions = [
    ...props.board.columns.flatMap(column => column.sessions),
    ...props.board.later.sessions,
    ...props.board.archive.sessions,
  ];
  const labelBoard = props.labelBoard;
  const labelTogether =
    props.board.together ??
    (props.board.hasRemoteComputers === true && !props.board.scopedComputerId);
  const labelGroupsLookup = (
    computerId: Parameters<typeof sourceCatalogKey>[0],
    profileId: string
  ) =>
    labelBoard?.labelSources.bySourceKey.get(sourceCatalogKey(computerId, profileId))?.groups ?? [];

  let labelColumns: React.ReactNode;
  if (labelBoard && labelBoard.labelView.columnGroup !== null) {
    labelColumns = (
      <SessionsBoardLabelColumnsHost
        actions={props.actions}
        board={props.board}
        currentSessionId={props.currentSessionId}
        labelBoard={labelBoard}
        labelTogether={labelTogether}
        onOpen={props.onOpen}
      />
    );
  } else if (labelBoard && labelBoard.labelView.groupBy !== null) {
    labelColumns = (
      <SessionsBoardLabelSwimlanesHost
        actions={props.actions}
        board={props.board}
        currentSessionId={props.currentSessionId}
        folds={folds}
        labelBoard={labelBoard}
        labelTogether={labelTogether}
        onOpen={props.onOpen}
      />
    );
  }

  return (
    <SessionLabelGroupsContext value={labelGroupsLookup}>
      <SessionWritableComputersContext value={writableComputers}>
        <SessionListComputerContext value={computerBySessionId}>
          <SessionMenuOpenContext value={openTarget}>
            <SessionBoardCardSlot value={SessionBoardCard}>
              <SessionCatalogMetadataProvider sessions={boardSessions}>
                <SessionsBoardView
                  {...props}
                  labelColumns={labelColumns}
                  collapsedColumns={folds.collapsed}
                  onColumnCollapsedChange={folds.setCollapsed}
                  header={
                    banded ? null : (
                      <ScopedComputerBoardFailureStrip
                        failures={props.board.failedComputers ?? []}
                      />
                    )
                  }
                  renderBand={(band, row, rank) => (
                    <SessionsBoardComputerBandView
                      band={band}
                      key={band.source.key}
                      rank={rank}
                      row={row}
                    />
                  )}
                  renderLane={(lane, row) => (
                    <SessionsBoardSwimlane {...row} key={lane.group.key} lane={lane} />
                  )}
                />
                <AlwaysOnArchiveDialog />
              </SessionCatalogMetadataProvider>
            </SessionBoardCardSlot>
          </SessionMenuOpenContext>
        </SessionListComputerContext>
      </SessionWritableComputersContext>
    </SessionLabelGroupsContext>
  );
}
