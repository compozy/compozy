import { useEffect, useRef, useState } from "react";

import { panelMemberFocusArgs } from "../lib/panel-events";
import {
  isRosterList,
  memberCells,
  rosterCounts,
  type PanelMemberCell,
} from "../lib/panel-member-roster";
import type { PanelBlock } from "../types";
import { usePanelBlockHost } from "./use-panel-block-host";

export type RosterMode = "list" | "grid";

export function usePanelMemberRoster(blocks: readonly PanelBlock[]) {
  const { renderBlocks, sendEvent } = usePanelBlockHost();
  const [mode, setMode] = useState<RosterMode>("list");
  const [filter, setFilter] = useState<string | null>(null);
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const lists = blocks.filter(isRosterList);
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
    returnFocus.current =
      document.activeElement instanceof HTMLElement ? document.activeElement : null;
    setSelectedId(cell.row.id);
    sendEvent?.("focus", panelMemberFocusArgs(cell.blockId, cell.row.id));
  };

  const back = () => {
    if (selected) sendEvent?.("focus", panelMemberFocusArgs(selected.blockId, ""));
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
    changeMode: setMode,
  };
}
