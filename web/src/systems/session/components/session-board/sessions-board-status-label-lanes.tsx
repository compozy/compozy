import { Ban, ChevronRight, TriangleAlert } from "@compozy/ui/icons";
import { use } from "react";

import { Alert, AlertActions, AlertDescription, Button, Icon, Pill, cn } from "@compozy/ui";

import { isRemoteComputerId, LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";
import type { ProfileScopeParams } from "@/systems/profiles";
import type { DataScope } from "@/systems/workspace";

import type { ComputerSessionsSource } from "../../hooks/use-computer-sessions-sources";
import type { SessionLabelSourcesModel } from "../../hooks/use-session-label-sources";
import type { SessionLifecycleActionHandlers } from "../../hooks/use-session-lifecycle-actions";
import {
  statusLaneDropClassName,
  statusLaneDropTarget,
  useBoardStatusLaneLabelMoves,
  useStatusLaneMoveFocus,
  type BoardStatusLaneLabelMoves,
} from "../../hooks/use-board-status-lane-label-moves";
import { useSessionSidebarState } from "../../hooks/use-session-sidebar-state";
import { useSessionsBoardStatusLabelLanes } from "../../hooks/use-sessions-board-status-label-lanes";
import { useSessionsBoardStatusLane } from "../../hooks/use-together-board-columns";
import type { SessionBoardPayload } from "../../lib/session-board-contract";
import {
  boardStatusLaneEffectiveCount,
  formatBoardStatusLaneAriaLabel,
  formatStatusLaneSourceName,
  type BoardStatusLabelLane,
} from "../../lib/session-board-status-label-lanes";
import {
  boardOccurrenceSectionKey,
  withBoardSectionOccurrence,
} from "../../lib/session-board-occurrence";
import { sourceCatalogKey } from "../../lib/session-labels-model";
import type { SessionLabelRef, SessionLabelViewState } from "../../lib/session-labels-types";
import { sessionLabelFoldKey } from "../../lib/session-labels-view-state";
import {
  SessionListComputerContext,
  SessionWritableComputersContext,
  type SessionRowComputerInfo,
} from "../../lib/session-list-computer";
import type { SessionListSort } from "../../lib/session-list-preferences";
import { sessionComputerOf, sessionOwnerKeyFor, sessionRowKeyFor } from "../../lib/session-row-ref";
import type { SessionListFilters } from "../../types";
import { SessionCatalogMetadataProvider } from "../session-catalog-metadata-provider";
import {
  SessionsBoardColumnsRow,
  type SessionsBoardColumnsRowProps,
} from "./sessions-board-columns-row";
import {
  SESSIONS_BOARD_LANE,
  SESSIONS_BOARD_LANE_COUNT,
  SESSIONS_BOARD_LANE_HEADER,
  SESSIONS_BOARD_LANE_SELECT_SLOT,
  SESSIONS_BOARD_LANES,
} from "./sessions-board-frame";
import { SessionsBoardSelectAll } from "./sessions-board-select-all";
import { SessionsBoardLanesSkeleton } from "./sessions-board-skeleton";
import { SessionsBoardStatusLabelLaneNotices } from "./sessions-board-status-label-lane-notices";
import {
  StatusLaneDropHint,
  StatusLaneMoveProvider,
} from "./sessions-board-status-label-lane-moves";

const EMPTY_FILTERS: SessionListFilters = {};

export interface SessionsBoardStatusLabelLanesProps {
  scope: DataScope | null;
  lens: ProfileScopeParams;
  computerId?: ComputerId;
  bandComputerId?: ComputerId;
  bandSource?: ComputerSessionsSource;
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
  collapsedColumns: SessionsBoardColumnsRowProps["collapsedColumns"];
  onColumnCollapsedChange: SessionsBoardColumnsRowProps["onColumnCollapsedChange"];
  onOpen: (session: SessionBoardPayload) => void;
  actions?: SessionLifecycleActionHandlers;
  offline?: boolean;
  rankOffset?: number;
}

function sourceDisplayNameMap(labelSources: SessionLabelSourcesModel) {
  const multiComputer = new Set(labelSources.sources.map(src => src.computerId)).size > 1;
  const map = new Map<string, string>();
  for (const src of labelSources.sources) {
    const sk = sourceCatalogKey(src.computerId, src.profileId);
    map.set(sk, formatStatusLaneSourceName(src, multiComputer));
  }
  return map;
}

function mergeLaneComputerMap(
  parentComputerMap: ReadonlyMap<string, SessionRowComputerInfo> | undefined,
  computerBySessionId: ReadonlyMap<string, SessionRowComputerInfo>
) {
  const merged = new Map<string, SessionRowComputerInfo>(parentComputerMap ?? []);
  for (const [key, info] of computerBySessionId) {
    merged.set(key, info);
  }
  return merged;
}

function computeStatusLaneShownIds({
  collapsed,
  activeColumns,
  collapsedColumns,
  mergedComputerMap,
  writable,
}: {
  collapsed: boolean;
  activeColumns: SessionsBoardColumnsRowProps["columns"];
  collapsedColumns: SessionsBoardColumnsRowProps["collapsedColumns"];
  mergedComputerMap: ReadonlyMap<string, SessionRowComputerInfo>;
  writable: ReadonlySet<ComputerId> | undefined;
}) {
  if (collapsed) return [];
  return activeColumns.flatMap(col =>
    collapsedColumns[col.id] === true
      ? []
      : col.sessions.flatMap(session => {
          const cid = sessionComputerOf(session);
          if (
            mergedComputerMap.get(sessionOwnerKeyFor(session))?.offline ||
            (cid && isRemoteComputerId(cid) && writable?.has(cid) === false)
          ) {
            return [];
          }
          return [sessionRowKeyFor(session)];
        })
  );
}

function StatusLabelLaneAlerts({
  testId,
  deniedNames,
  uncountedNames,
  displayCount,
}: {
  testId: string;
  deniedNames: readonly string[];
  uncountedNames: readonly string[];
  displayCount: number | undefined;
}) {
  return (
    <>
      {deniedNames.length > 0 ? (
        <Alert
          className="w-auto px-2.5 py-1.5"
          data-testid={`${testId}-denied`}
          role="status"
          variant="warning"
        >
          <Ban aria-hidden="true" />
          <AlertDescription>
            Access denied for {deniedNames.join(", ")}. Its sessions are hidden from this lane.
          </AlertDescription>
        </Alert>
      ) : null}
      {uncountedNames.length > 0 && displayCount !== undefined && displayCount > 0 ? (
        <Alert className="w-auto px-2.5 py-1.5" data-testid={`${testId}-uncounted`} role="status">
          <TriangleAlert aria-hidden="true" />
          <AlertDescription>
            Partial counts · Not counted: {uncountedNames.join(", ")}
          </AlertDescription>
        </Alert>
      ) : null}
    </>
  );
}

function SessionsBoardStatusLabelLaneRow({
  lane,
  laneIndex,
  groupRef,
  bandComputerId,
  laneSources,
  scope,
  lens,
  baseFilters,
  boardSort,
  labelView,
  labelSources,
  onToggleFold,
  collapsedColumns,
  onColumnCollapsedChange,
  currentSessionId,
  workspaceNameOf,
  onOpen,
  actions,
  sourceNames,
  boardPartial,
  moves,
}: {
  lane: BoardStatusLabelLane;
  laneIndex: number;
  groupRef: SessionLabelRef;
  bandComputerId?: ComputerId;
  laneSources: readonly ComputerSessionsSource[];
  scope: DataScope | null;
  lens: ProfileScopeParams;
  baseFilters: SessionListFilters;
  boardSort: SessionListSort;
  labelView: SessionLabelViewState;
  labelSources: SessionLabelSourcesModel;
  onToggleFold: (foldKey: string, defaultCollapsed?: boolean) => void;
  collapsedColumns: SessionsBoardColumnsRowProps["collapsedColumns"];
  onColumnCollapsedChange: SessionsBoardColumnsRowProps["onColumnCollapsedChange"];
  currentSessionId: string | null;
  workspaceNameOf: (session: SessionBoardPayload) => string | null;
  onOpen: (session: SessionBoardPayload) => void;
  actions?: SessionLifecycleActionHandlers;
  sourceNames: ReadonlyMap<string, string>;
  boardPartial: boolean;
  moves: BoardStatusLaneLabelMoves;
}) {
  const sidebar = useSessionSidebarState();
  const writable = use(SessionWritableComputersContext);
  const parentComputerMap = use(SessionListComputerContext);
  const foldKey = sessionLabelFoldKey("board-lane", groupRef, lane.foldBucketId, bandComputerId);
  const defaultCollapsed = sidebar.foldAll === "collapsed";
  const collapsed = labelView.folds[foldKey] ?? defaultCollapsed;

  const { columns, computerBySessionId, failedSpecs, deniedSpecs } = useSessionsBoardStatusLane({
    sources: laneSources,
    scope,
    baseFilters,
    localLens: lens,
    sort: boardSort,
    labelView,
    labelSources,
    bucket: lane.bucket,
    enabled: !collapsed,
  });

  const unavailableSpecs = new Set<string>([...failedSpecs, ...deniedSpecs]);
  const occurrenceKey = boardOccurrenceSectionKey(moves.multiple, "lane", bandComputerId, lane.key);
  const activeColumns = (columns ?? []).map(col =>
    occurrenceKey === null
      ? col
      : { ...col, sessions: withBoardSectionOccurrence(col.sessions, occurrenceKey) }
  );
  const displayCount = boardStatusLaneEffectiveCount({
    lane,
    unavailableSpecKeys: unavailableSpecs,
  });
  const partial = (unavailableSpecs.size > 0 || boardPartial) && displayCount !== undefined;
  const ariaLabel = formatBoardStatusLaneAriaLabel(lane, displayCount, partial);
  const testId = `sessions-board-label-lane-${lane.testIdSuffix}`;
  const mergedComputerMap = mergeLaneComputerMap(parentComputerMap, computerBySessionId);
  const allLaneSessions = activeColumns.flatMap(col => col.sessions);
  const shownIds = computeStatusLaneShownIds({
    collapsed,
    activeColumns,
    collapsedColumns,
    mergedComputerMap,
    writable,
  });
  const deniedNames = [...deniedSpecs].map(sk => sourceNames.get(sk) ?? sk);
  const uncountedNames = [...unavailableSpecs].map(sk => sourceNames.get(sk) ?? sk);
  const drop = statusLaneDropTarget(moves, lane.key);
  const loading = activeColumns.some(column => column.loading || column.fetching);
  const laneRef = useStatusLaneMoveFocus(moves, lane.key, loading);

  return (
    <section
      {...drop.props}
      aria-label={lane.name}
      className={cn(SESSIONS_BOARD_LANE, statusLaneDropClassName(drop.hoverPlan))}
      data-collapsed={collapsed ? "true" : undefined}
      ref={laneRef}
      data-testid={testId}
    >
      <div className="group/board-select flex items-center gap-1">
        <SessionsBoardSelectAll ids={shownIds} label={lane.name} testId={`${testId}-select`}>
          <span className={SESSIONS_BOARD_LANE_SELECT_SLOT} />
        </SessionsBoardSelectAll>
        <header className="min-w-0">
          <button
            aria-expanded={!collapsed}
            aria-label={ariaLabel}
            className={cn(
              SESSIONS_BOARD_LANE_HEADER,
              "group/disclosure rounded-sm transition-colors outline-none hover:bg-surface-2 focus-visible:shadow-focus-ring"
            )}
            data-testid={`${testId}-header`}
            onClick={() => onToggleFold(foldKey, defaultCollapsed)}
            type="button"
          >
            <Icon
              as={ChevronRight}
              className={cn("shrink-0 text-faint transition-transform", !collapsed && "rotate-90")}
              size="sm"
            />
            {lane.color ? <Pill.Dot color={lane.color} /> : null}
            <span className="min-w-0 truncate">{lane.name}</span>
            {lane.archived ? <span className="text-micro text-subtle">Archived</span> : null}
            {lane.sourceQualification ? (
              <span className="text-micro text-subtle">{lane.sourceQualification}</span>
            ) : null}
            {displayCount !== undefined ? (
              <span className={SESSIONS_BOARD_LANE_COUNT} data-testid={`${testId}-count`}>
                {displayCount}
              </span>
            ) : null}
          </button>
        </header>
      </div>

      <StatusLaneDropHint hoverPlan={drop.hoverPlan} testId={testId} />
      {!collapsed ? (
        <>
          <StatusLabelLaneAlerts
            deniedNames={deniedNames}
            displayCount={displayCount}
            testId={testId}
            uncountedNames={uncountedNames}
          />
          <SessionListComputerContext value={mergedComputerMap}>
            <SessionCatalogMetadataProvider sessions={allLaneSessions}>
              <StatusLaneMoveProvider laneKey={lane.key} moves={moves}>
                <SessionsBoardColumnsRow
                  actions={actions}
                  collapsedColumns={collapsedColumns}
                  columns={activeColumns}
                  currentSessionId={currentSessionId}
                  layout="lane"
                  onColumnCollapsedChange={onColumnCollapsedChange}
                  onOpen={onOpen}
                  regionPrefix={lane.name}
                  selectionRow={{
                    key: `label-lane:${bandComputerId ?? "all"}:${lane.key}`,
                    rank: laneIndex,
                  }}
                  testIdPrefix={testId}
                  workspaceNameOf={workspaceNameOf}
                />
              </StatusLaneMoveProvider>
            </SessionCatalogMetadataProvider>
          </SessionListComputerContext>
        </>
      ) : null}
    </section>
  );
}

/**
 * Kanban Status label swimlanes (`_uiux.md` §F, `#238`): renders one horizontal swimlane per
 * authoritative bucket of the selected label group (active, used archived, `No {group}`),
 * each holding the 5 runtime Status columns read through `useSessionsBoardStatusLane`.
 */
export function SessionsBoardStatusLabelLanes({
  scope,
  lens,
  computerId = LOCAL_COMPUTER_ID,
  bandComputerId,
  bandSource,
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
  collapsedColumns,
  onColumnCollapsedChange,
  onOpen,
  actions,
  offline = false,
  rankOffset = 0,
}: SessionsBoardStatusLabelLanesProps) {
  const writableComputers = use(SessionWritableComputersContext);
  const parentComputerMap = use(SessionListComputerContext);
  const model = useSessionsBoardStatusLabelLanes({
    scope,
    lens,
    computerId,
    bandComputerId,
    bandSource,
    together,
    labelView,
    labelSources,
    baseFilters,
    matchedWorkspaceIdsByComputer,
    writableComputers,
    computerBySessionId: parentComputerMap,
    offline,
  });
  const moves = useBoardStatusLaneLabelMoves({
    groupRef: model.groupRef,
    facet: model.facet,
    lanes: model.lanes,
    labelSources: model.laneLabelSources,
    computerId,
    bandComputerId,
    writableComputers,
    offline: offline || model.offline,
  });

  if (!model.groupRef) return null;

  const invalidation = labelSources.confirmedGroupInvalidation(model.groupRef);
  if (invalidation.invalid) {
    return (
      <div className="p-4">
        <Alert role="status" variant="warning" data-testid="board-label-lanes-invalid">
          <AlertDescription>
            {invalidation.reason ?? "This label group is no longer available for grouping."}
          </AlertDescription>
          <AlertActions>
            <Button
              size="xs"
              variant="secondary"
              onClick={() => onLabelViewChange({ ...labelView, groupBy: null })}
            >
              Restore grouping
            </Button>
          </AlertActions>
        </Alert>
      </div>
    );
  }

  if (model.loading) {
    return <SessionsBoardLanesSkeleton />;
  }

  const { notices } = model;
  const sourceNames = sourceDisplayNameMap(labelSources);

  return (
    <div
      aria-label={`Sessions grouped by ${model.groupTitle}`}
      className={SESSIONS_BOARD_LANES}
      data-group-by={`label:${model.groupNameKey}`}
      data-testid="sessions-board-label-lanes"
    >
      <SessionsBoardStatusLabelLaneNotices
        allOffline={model.offline}
        hasLanes={model.lanes.length > 0}
        notices={notices}
        onRetryCatalogs={model.retryFailedCatalogs}
        onRetryHeads={model.retryFailedHeads}
      />
      {model.lanes.length === 0 ? (
        notices.hasDiscoveryIssues || model.hasLoadingOwnerSource ? null : (
          <p
            className="px-3 py-8 text-center text-small-body text-muted-foreground"
            data-testid="sessions-board-lanes-empty"
          >
            {model.offline
              ? `No cached matching sessions in ${model.groupTitle}.`
              : `No matching sessions in ${model.groupTitle}.`}
          </p>
        )
      ) : (
        model.lanes.map((lane, index) => (
          <SessionsBoardStatusLabelLaneRow
            actions={actions}
            bandComputerId={bandComputerId}
            baseFilters={baseFilters}
            boardPartial={notices.boardPartial}
            boardSort={boardSort}
            collapsedColumns={collapsedColumns}
            currentSessionId={currentSessionId}
            groupRef={model.groupRef!}
            key={lane.key}
            labelSources={model.laneLabelSources}
            labelView={labelView}
            lane={lane}
            laneIndex={rankOffset + index}
            laneSources={model.laneSources}
            lens={lens}
            moves={moves}
            onColumnCollapsedChange={onColumnCollapsedChange}
            onOpen={onOpen}
            onToggleFold={onToggleFold}
            scope={scope}
            sourceNames={sourceNames}
            workspaceNameOf={workspaceNameOf}
          />
        ))
      )}
    </div>
  );
}
