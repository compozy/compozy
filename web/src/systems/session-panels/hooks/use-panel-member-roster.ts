import { useEffect, useRef, useState } from "react";

// Deep imports avoid the session window's dependency on this panel host.
import { useSessionDetails } from "@/systems/session/hooks/use-sessions";
import { sessionBadgeOf } from "@/systems/session/lib/session-badge";

import { panelMemberFocusArgs } from "../lib/panel-events";
import {
  groupStuckMembers,
  isRosterList,
  memberCells,
  PREVIOUS_MEMBERS,
  rosterCounts,
  type PanelMemberCell,
} from "../lib/panel-member-roster";
import type { PanelBlock } from "../types";
import { usePanelBlockHost } from "./use-panel-block-host";

export type RosterMode = "list" | "grid";

function useRosterLists(blocks: readonly PanelBlock[], workspaceId?: string) {
  const lists = blocks.filter(isRosterList);
  const ids = memberCells(lists).flatMap(({ row, group }) =>
    row.session_id && group !== "Lead" && group !== PREVIOUS_MEMBERS ? [row.session_id] : []
  );
  const sessions = useSessionDetails(ids);
  const hung = new Set(
    sessions.flatMap(({ data }) =>
      data && workspaceId && data.workspace_id === workspaceId && sessionBadgeOf(data) === "hung"
        ? [data.id]
        : []
    )
  );
  return lists.map(block => groupStuckMembers(block, hung));
}

export function usePanelMemberRoster(blocks: readonly PanelBlock[]) {
  const { renderBlocks, sendEvent, workspaceId, inspectMember, swarmId } = usePanelBlockHost();
  const [mode, setMode] = useState<RosterMode>("list");
  const [filter, setFilter] = useState<string | null>(null);
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const lists = useRosterLists(blocks, workspaceId);
  const cells = memberCells(lists);
  const counts = rosterCounts(cells);
  const selected = cells.find(cell => cell.row.id === selectedId);
  const view = counts.length === 0 ? "list" : mode;
  const backButton = useRef<HTMLButtonElement>(null);
  const returnFocus = useRef<HTMLElement | null>(null);
  const filterGroup = useRef<HTMLDivElement>(null);
  const detailOpen = Boolean(selected);
  useEffect(() => {
    if (detailOpen) {
      backButton.current?.focus();
    } else if (returnFocus.current) {
      const trigger = returnFocus.current;
      returnFocus.current = null;
      if (trigger.isConnected) trigger.focus({ preventScroll: true });
      // A live regroup can remove the row or leave its summary disabled.
      if (!trigger.isConnected || document.activeElement !== trigger) {
        filterGroup.current?.focus({ preventScroll: true });
      }
    }
  }, [detailOpen]);

  const inspect = (cell: PanelMemberCell) => {
    if (inspectMember && cell.row.session_id) {
      inspectMember(cell.row.session_id);
      return;
    }
    returnFocus.current =
      document.activeElement instanceof HTMLElement ? document.activeElement : null;
    setSelectedId(cell.row.id);
    sendEvent?.("focus", panelMemberFocusArgs(cell.blockId, cell.row.id, swarmId));
  };

  const back = () => {
    if (selected) sendEvent?.("focus", panelMemberFocusArgs(selected.blockId, "", swarmId));
    setSelectedId(null);
  };

  return {
    renderBlocks,
    lists,
    cells,
    counts,
    selected,
    view,
    filter,
    backButton,
    filterGroup,
    inspect,
    back,
    toggleFilter: (group: string) => setFilter(current => (current === group ? null : group)),
    clearFilter: () => setFilter(null),
    changeMode: (next: RosterMode) => {
      if (next === "list" && filter === PREVIOUS_MEMBERS) setFilter(null);
      setMode(next);
    },
  };
}
