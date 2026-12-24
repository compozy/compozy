import { useState } from "react";

import { panelMemberFocusArgs } from "../lib/panel-events";
import type { PanelBoundSession } from "../lib/panel-bound-session";
import { panelRowDetail } from "../lib/panel-list-row";
import type { PanelRow } from "../types";
import { usePanelBlockHost } from "./use-panel-block-host";

interface RowControlOptions {
  row: PanelRow;
  blockId?: string;
  onInspect?: (row: PanelRow) => void;
  initiallyExpanded?: boolean;
  bound?: PanelBoundSession;
  sessionId?: string;
  deleted?: boolean;
}

interface RowDisclosureOptions extends Pick<RowControlOptions, "row" | "blockId" | "onInspect"> {
  initiallyExpanded: boolean;
  /** The bound session when it is live; only a live session opens. */
  liveSessionId?: string;
}

/**
 * The view state of one `list` row: the inline detail and the folded helpers. With `onInspect`
 * the row opens the inspector instead of its inline detail. Each inline toggle sends `focus`.
 */
function useRowDisclosure({
  row,
  blockId,
  onInspect,
  initiallyExpanded,
  liveSessionId,
}: RowDisclosureOptions) {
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
      if (blockId) sendEvent?.("focus", panelMemberFocusArgs(blockId, detailOpen ? "" : row.id));
    },
  };
}

export type RowInteraction = "static" | "inspect" | "expand";

/** What a row does when the operator selects it, and the parts of its detail. */
export function usePanelListRow({
  row,
  blockId,
  onInspect,
  initiallyExpanded = false,
  bound,
  sessionId,
  deleted = false,
}: RowControlOptions) {
  const liveSessionId = bound?.kind === "live" ? sessionId : undefined;
  const state = useRowDisclosure({ row, blockId, onInspect, initiallyExpanded, liveSessionId });
  const { details, dialogs } = panelRowDetail(row.detail, deleted);
  const detailInteraction: RowInteraction = onInspect ? "inspect" : "expand";
  const interaction: RowInteraction = details.length > 0 ? detailInteraction : "static";
  return { state, details, dialogs, interaction };
}
