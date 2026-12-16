import { use } from "react";
import { isRemoteComputerId } from "@/lib/computer-scope";
import { SessionWritableComputersContext } from "../../lib/session-list-computer";
import { ChevronRight } from "@compozy/ui/icons";

import { Icon, StatusDot, cn } from "@compozy/ui";

import { ComputerMark } from "@/systems/computers";
import { openContextMenuFromKeyboard } from "@/systems/os";

import { useSessionsBoardColumns, type SessionsBoardLane } from "../../hooks/use-sessions-board";
import { useTogetherBoardColumns } from "../../hooks/use-together-board-columns";
import type { SessionBoardPayload } from "../../lib/session-board-contract";
import { gatedBoardColumns } from "../../lib/session-board-label-status";
import { sessionRowKeyFor } from "../../lib/session-row-ref";
import {
  sessionListGroupTarget,
  sessionListGroupEmptyMessage,
  sessionListGroupSignalLabel,
} from "../../lib/session-list-groups";
import { SessionListDisclosureMark } from "../session-list/session-list-disclosure-mark";
import {
  SessionListGroupIdentity,
  SessionListGroupSignal,
} from "../session-list/session-list-group-header";
import { SessionListGroupProjectMenu } from "../session-list/session-list-group-project-menu";
import { AlwaysOnProjectRow } from "../always-on/always-on-signals";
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
} from "./sessions-board-frame";
import { SessionsBoardSelectAll } from "./sessions-board-select-all";

/** The board header has room for a full crew. */
const BOARD_ROW_LIMIT = 12;

function laneName(lane: SessionsBoardLane): string {
  return lane.group.badge?.name ?? lane.group.owner?.name ?? "Group";
}

/**
 * One Group-by swimlane (GitHub Projects style): the group's identity and
 * count, then the same derived columns read through the group's own scope
 * and profile lens, so every column count is the group's server total.
 * Cards in a project lane omit the project name its header already shows.
 * A folded or empty lane is its header alone and reads no columns.
 */
export function SessionsBoardSwimlane({
  lane,
  ...props
}: Omit<SessionsBoardColumnsRowProps, "columns" | "layout" | "regionPrefix" | "testIdPrefix"> & {
  lane: SessionsBoardLane;
}) {
  const empty = lane.group.total === 0;
  const open = !lane.collapsed && !empty;
  const computerId = lane.group.computerId;
  const writable = use(SessionWritableComputersContext);
  const labelRead = lane.labelRead;
  const labelGateAllowsRead =
    labelRead !== undefined &&
    (labelRead.gate.kind === "ready" || labelRead.gate.kind === "unconstrained");
  const singleColumns = useSessionsBoardColumns(
    lane.filters,
    open && !labelRead && lane.group.offline !== true,
    computerId,
    open && !labelRead && lane.group.offline === true
  );
  const multiLane = useTogetherBoardColumns({
    sources: labelRead ? [labelRead.source] : [],
    scope: labelRead?.scope ?? null,
    shared: labelRead?.shared ?? lane.filters,
    localLens: labelRead?.localLens ?? { all_profiles: true },
    sort: labelRead?.sort ?? "created",
    enabled: Boolean(open && labelRead && labelGateAllowsRead),
    labelView: labelRead?.labelView,
    labelSources: labelRead?.labelSources,
  });
  const columns = labelRead
    ? labelGateAllowsRead
      ? (multiLane.columns ?? [])
      : gatedBoardColumns(labelRead.gate, [])
    : singleColumns;
  const name = laneName(lane);
  const testId = `sessions-board-lane-${lane.group.key}`;
  const alwaysOnScope =
    lane.group.kind === "project" ? sessionListGroupTarget(lane.group).workspaceId : null;
  // The lane's select-all covers the cards its columns show; a folded column shows none.
  const eligible =
    !computerId || !isRemoteComputerId(computerId) || writable?.has(computerId) !== false;
  const shownIds =
    open && eligible
      ? columns.flatMap(column =>
          props.collapsedColumns[column.id] === true
            ? []
            : column.sessions.map(session => sessionRowKeyFor(session))
        )
      : [];
  return (
    <section
      aria-label={name}
      className={SESSIONS_BOARD_LANE}
      data-collapsed={lane.collapsed ? "true" : undefined}
      data-testid={testId}
    >
      <div className="group/board-select flex items-center gap-1">
        <SessionsBoardSelectAll ids={shownIds} label={name} testId={`${testId}-select`}>
          <span className={SESSIONS_BOARD_LANE_SELECT_SLOT} />
        </SessionsBoardSelectAll>
        <SessionsBoardLaneToggle lane={lane} name={name} testId={testId} />
        {alwaysOnScope ? (
          <AlwaysOnProjectRow
            className="flex-1 pl-2"
            computerId={computerId}
            currentSessionId={props.currentSessionId}
            limit={BOARD_ROW_LIMIT}
            name={name}
            onOpenSession={session => props.onOpen(session as SessionBoardPayload)}
            surface="ring-canvas"
            workspaceId={alwaysOnScope}
          />
        ) : null}
      </div>
      {open ? (
        <SessionCatalogMetadataProvider sessions={columns.flatMap(column => column.sessions)}>
          <SessionsBoardColumnsRow
            {...props}
            // A project lane names its project once, in its header, like a List project group.
            workspaceNameOf={lane.group.kind === "project" ? () => null : props.workspaceNameOf}
            columns={columns}
            layout="lane"
            regionPrefix={name}
            testIdPrefix={testId}
          />
        </SessionCatalogMetadataProvider>
      ) : null}
      {empty && !lane.collapsed ? (
        <p className="px-1 text-small-body text-muted-foreground" data-testid={`${testId}-empty`}>
          {sessionListGroupEmptyMessage(lane.group, "active")}
        </p>
      ) : null}
    </section>
  );
}

function SessionsBoardLaneToggle({
  lane,
  name,
  testId,
}: {
  lane: SessionsBoardLane;
  name: string;
  testId: string;
}) {
  const waiting = lane.group.instancesNeedingAttention;
  const projectLane = lane.group.kind === "project" && lane.group.scope.kind === "project";
  const signal = lane.collapsed ? sessionListGroupSignalLabel(lane.group) : null;
  const mark =
    lane.group.computerName && lane.group.computerPlatform && lane.group.computerIconKind ? (
      <ComputerMark iconKind={lane.group.computerIconKind} platform={lane.group.computerPlatform} />
    ) : undefined;
  return (
    <SessionListGroupProjectMenu group={lane.group}>
      <header className="min-w-0">
        <button
          aria-expanded={!lane.collapsed}
          className={cn(
            SESSIONS_BOARD_LANE_HEADER,
            "group/disclosure rounded-sm transition-colors outline-none hover:bg-surface-2 focus-visible:shadow-focus-ring"
          )}
          data-testid={`${testId}-header`}
          onClick={lane.onToggle}
          type="button"
          {...(projectLane
            ? {
                "aria-label": signal ? `${name} project, ${signal}` : `${name} project`,
                onKeyDown: openContextMenuFromKeyboard,
              }
            : {})}
        >
          {mark ? (
            <SessionListDisclosureMark
              mark={mark}
              open={!lane.collapsed}
              signal={{
                needsYou: lane.group.needsYou,
                working: lane.group.working,
                slot: "session-group",
              }}
            />
          ) : (
            <Icon
              as={ChevronRight}
              className={cn(
                "shrink-0 text-faint transition-transform",
                !lane.collapsed && "rotate-90"
              )}
              size="sm"
            />
          )}
          <SessionListGroupIdentity group={lane.group} />
          {lane.collapsed ? <SessionListGroupSignal group={lane.group} /> : null}
          <span className={SESSIONS_BOARD_LANE_COUNT} data-testid={`${testId}-count`}>
            {lane.group.total}
          </span>
          {waiting > 0 ? (
            <span
              className="flex items-center gap-1.5 text-small-body text-muted-foreground"
              data-testid={`${testId}-agents-waiting`}
            >
              <StatusDot size="sm" tone="attn" />
              {waiting === 1 ? "1 agent needs you" : `${waiting} agents need you`}
            </span>
          ) : null}
        </button>
      </header>
    </SessionListGroupProjectMenu>
  );
}
