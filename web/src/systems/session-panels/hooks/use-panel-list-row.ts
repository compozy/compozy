import { useState } from "react";

import type { PanelRow } from "../types";
import { usePanelBlockHost } from "./use-panel-block-host";

interface PanelListRowOptions {
  row: PanelRow;
  blockId?: string;
  onInspect?: (row: PanelRow) => void;
  initiallyExpanded: boolean;
  /** The bound session when it is live; only a live session opens. */
  liveSessionId?: string;
}

/**
 * The view state of one `list` row: the inline detail and the folded helpers. With `onInspect`
 * the row opens the inspector instead of its inline detail. Each inline toggle sends `focus`.
 */
export function usePanelListRow({
  row,
  blockId,
  onInspect,
  initiallyExpanded,
  liveSessionId,
}: PanelListRowOptions) {
  const { renderBlocks, onOpenSession, sendEvent } = usePanelBlockHost();
  const [detailOpen, setDetailOpen] = useState(() => initiallyExpanded);
  const [helpersFolded, setHelpersFolded] = useState(() => Boolean(onInspect));
  return {
    renderBlocks,
    detailOpen,
    helpersFolded,
    openSession: liveSessionId && onOpenSession ? () => onOpenSession(liveSessionId) : null,
    toggleHelpers: () => setHelpersFolded(folded => !folded),
    toggleDetail: () => {
      if (onInspect) {
        onInspect(row);
        return;
      }
      setDetailOpen(!detailOpen);
      if (blockId) sendEvent?.("focus", [{ block: blockId, member: detailOpen ? "" : row.id }]);
    },
  };
}
