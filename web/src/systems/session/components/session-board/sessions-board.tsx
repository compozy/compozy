import { isRemoteComputerId } from "@/lib/computer-scope";
import { ScopedComputerBoardFailureStrip } from "@/systems/computers";
import type { ProfileScopeParams } from "@/systems/profiles";
import type { DataScope } from "@/systems/workspace";

import { SessionLabelGroupsContext } from "../../contexts/session-label-groups-context-value";
import { SessionMenuOpenContext } from "../../contexts/session-menu-open-context-value";
import type { SessionLabelSourcesModel } from "../../hooks/use-session-label-sources";
import type { SessionLifecycleActionHandlers } from "../../hooks/use-session-lifecycle-actions";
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
import { AlwaysOnListTop } from "../always-on/always-on-list-top";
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

/**
 * The Sessions board (`_uiux.md` S4): the derived columns in a horizontally
 * scrolling row on the canvas, plus the Archive bar. Column folds persist with the window. Grouped by project or
 * profile, each group becomes a swimlane holding its own row of the same
 * columns. Placement is the daemon's (`board_column`); there is no drag and drop.
 * This container binds the live cards and lanes to `SessionsBoardView`.
 */
export function SessionsBoard(props: SessionsBoardProps) {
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
  const labelColumnsNode =
    labelBoard && labelBoard.labelView.columnGroup !== null ? (
      props.board.computerBands && props.board.computerBands.length > 0 ? (
        <div
          className="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto pb-4"
          data-testid="sessions-board-label-computer-bands"
        >
          {props.board.computerBands.map(band => (
            <section
              key={band.source.key}
              className="flex flex-col gap-2"
              data-testid={`sessions-board-label-band-${band.source.key}`}
            >
              <header className="flex items-center gap-2 px-4 pt-2 text-small-body font-medium text-fg">
                <span>{band.source.name}</span>
                {band.source.read === "offline" ? (
                  <span className="text-micro text-subtle">Offline</span>
                ) : null}
              </header>
              <SessionsBoardLabelColumns
                actions={props.actions}
                bandComputerId={band.source.key}
                baseFilters={props.board.labelReadContext?.baseFilters}
                boardSort={props.board.labelReadContext?.sort}
                canOperate={band.source.canOperate}
                computerId={band.source.key}
                currentSessionId={props.currentSessionId}
                labelSources={labelBoard.labelSources}
                labelView={labelBoard.labelView}
                lens={
                  isRemoteComputerId(band.source.key) ? { all_profiles: true } : labelBoard.lens
                }
                matchedWorkspaceIdsByComputer={
                  props.board.labelReadContext?.matchedWorkspaceIdsByComputer
                }
                offline={band.source.read === "offline"}
                onLabelViewChange={labelBoard.onLabelViewChange}
                onOpen={props.onOpen}
                onToggleFold={labelBoard.onToggleFold}
                scope={labelBoard.scope}
                workspaceNameOf={band.workspaceNameOf}
              />
            </section>
          ))}
        </div>
      ) : (
        <SessionsBoardLabelColumns
          actions={props.actions}
          bandComputerId={props.board.scopedComputerId}
          baseFilters={props.board.labelReadContext?.baseFilters}
          boardSort={props.board.labelReadContext?.sort}
          computerId={props.board.scopedComputerId}
          currentSessionId={props.currentSessionId}
          labelSources={labelBoard.labelSources}
          labelView={labelBoard.labelView}
          lens={
            props.board.scopedComputerId && isRemoteComputerId(props.board.scopedComputerId)
              ? { all_profiles: true }
              : labelBoard.lens
          }
          matchedWorkspaceIdsByComputer={
            props.board.labelReadContext?.matchedWorkspaceIdsByComputer
          }
          onLabelViewChange={labelBoard.onLabelViewChange}
          onOpen={props.onOpen}
          onToggleFold={labelBoard.onToggleFold}
          scope={labelBoard.scope}
          together={labelTogether}
          workspaceNameOf={props.board.workspaceNameOf}
        />
      )
    ) : undefined;
  const labelSwimlanesNode =
    labelBoard &&
    labelBoard.labelView.columnGroup === null &&
    labelBoard.labelView.groupBy !== null ? (
      props.board.computerBands && props.board.computerBands.length > 0 ? (
        <div
          className="flex min-h-0 flex-1 flex-col gap-4 pb-4"
          data-testid="sessions-board-label-lanes-computer-bands"
        >
          {props.board.computerBands.map((band, bandIndex) => (
            <section
              key={band.source.key}
              className="flex flex-col gap-2"
              data-testid={`sessions-board-label-lanes-band-${band.source.key}`}
            >
              <header className="flex items-center gap-2 px-1 pt-2 text-small-body font-medium text-fg">
                <span>{band.source.name}</span>
                {band.source.read === "offline" ? (
                  <span className="text-micro text-subtle">Offline</span>
                ) : null}
              </header>
              <SessionsBoardStatusLabelLanes
                actions={props.actions}
                bandComputerId={band.source.key}
                bandSource={band.source}
                baseFilters={props.board.labelReadContext?.baseFilters}
                boardSort={props.board.labelReadContext?.sort}
                collapsedColumns={folds.collapsed}
                computerId={band.source.key}
                currentSessionId={props.currentSessionId}
                labelSources={labelBoard.labelSources}
                labelView={labelBoard.labelView}
                lens={
                  isRemoteComputerId(band.source.key) ? { all_profiles: true } : labelBoard.lens
                }
                matchedWorkspaceIdsByComputer={
                  props.board.labelReadContext?.matchedWorkspaceIdsByComputer
                }
                offline={band.source.read === "offline"}
                onColumnCollapsedChange={folds.setCollapsed}
                onLabelViewChange={labelBoard.onLabelViewChange}
                onOpen={props.onOpen}
                onToggleFold={labelBoard.onToggleFold}
                rankOffset={bandIndex * 100}
                scope={labelBoard.scope}
                workspaceNameOf={band.workspaceNameOf}
              />
            </section>
          ))}
        </div>
      ) : (
        <SessionsBoardStatusLabelLanes
          actions={props.actions}
          bandComputerId={props.board.scopedComputerId}
          baseFilters={props.board.labelReadContext?.baseFilters}
          boardSort={props.board.labelReadContext?.sort}
          collapsedColumns={folds.collapsed}
          computerId={props.board.scopedComputerId}
          currentSessionId={props.currentSessionId}
          labelSources={labelBoard.labelSources}
          labelView={labelBoard.labelView}
          lens={
            props.board.scopedComputerId && isRemoteComputerId(props.board.scopedComputerId)
              ? { all_profiles: true }
              : labelBoard.lens
          }
          matchedWorkspaceIdsByComputer={
            props.board.labelReadContext?.matchedWorkspaceIdsByComputer
          }
          onColumnCollapsedChange={folds.setCollapsed}
          onLabelViewChange={labelBoard.onLabelViewChange}
          onOpen={props.onOpen}
          onToggleFold={labelBoard.onToggleFold}
          scope={labelBoard.scope}
          together={labelTogether}
          workspaceNameOf={props.board.workspaceNameOf}
        />
      )
    ) : undefined;
  return (
    <SessionLabelGroupsContext value={labelGroupsLookup}>
      <SessionWritableComputersContext value={props.board.writableComputers}>
        <SessionListComputerContext value={props.board.computerBySessionId}>
          <SessionMenuOpenContext value={openTarget}>
            <SessionBoardCardSlot value={SessionBoardCard}>
              <SessionCatalogMetadataProvider sessions={boardSessions}>
                <SessionsBoardView
                  {...props}
                  labelColumns={labelColumnsNode ?? labelSwimlanesNode}
                  collapsedColumns={folds.collapsed}
                  onColumnCollapsedChange={folds.setCollapsed}
                  header={
                    banded ? null : (
                      <>
                        {props.board.hideAlwaysOnTop ? null : (
                          <AlwaysOnListTop
                            computerId={props.board.scopedComputerId}
                            currentSessionId={props.currentSessionId}
                            groupBy={props.board.groupBy}
                            onOpenSession={openTarget}
                            surface="ring-canvas"
                            workspaceId={props.board.focusedWorkspaceId}
                          />
                        )}
                        <ScopedComputerBoardFailureStrip
                          failures={props.board.failedComputers ?? []}
                        />
                      </>
                    )
                  }
                  renderBand={(band, row, rank) => (
                    <SessionsBoardComputerBandView
                      band={band}
                      focusedWorkspaceId={props.board.focusedWorkspaceId}
                      key={band.source.key}
                      rank={rank}
                      row={row}
                    />
                  )}
                  renderLane={(lane, row) => (
                    <SessionsBoardSwimlane {...row} key={lane.group.key} lane={lane} />
                  )}
                />
              </SessionCatalogMetadataProvider>
            </SessionBoardCardSlot>
          </SessionMenuOpenContext>
        </SessionListComputerContext>
      </SessionWritableComputersContext>
    </SessionLabelGroupsContext>
  );
}
