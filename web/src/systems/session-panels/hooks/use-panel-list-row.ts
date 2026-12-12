import { useState, type MouseEventHandler } from "react";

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
  const { renderBlocks, onOpenSession, sendEvent, swarmId } = usePanelBlockHost();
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
      if (blockId)
        sendEvent?.("focus", panelMemberFocusArgs(blockId, detailOpen ? "" : row.id, swarmId));
    },
  };
}

export type RowInteraction = "member" | "static" | "assignment" | "inspect" | "expand";

function rowInteraction(
  { row, blockId, onInspect }: RowControlOptions,
  hasDetail: boolean,
  assignment: boolean
): RowInteraction {
  if (hasDetail) return onInspect ? "inspect" : "expand";
  if (assignment && !blockId && !onInspect && !row.detail?.length && !row.actions?.length) {
    return "assignment";
  }
  return "static";
}

/** The primary member destination replaces redundant open and roster detail controls. */
export function usePanelListRow(
  {
    row,
    blockId,
    onInspect,
    initiallyExpanded = false,
    bound,
    sessionId,
    deleted = false,
  }: RowControlOptions,
  assignment: boolean
) {
  const { inspectMember } = usePanelBlockHost();
  const liveSessionId = bound?.kind === "live" ? sessionId : undefined;
  const state = useRowDisclosure({ row, blockId, onInspect, initiallyExpanded, liveSessionId });
  const { details, dialogs } = panelRowDetail(row.detail, deleted);
  const hasDetail = details.length > 0;
  if (inspectMember && liveSessionId) {
    const inspect: MouseEventHandler<HTMLButtonElement> = event =>
      inspectMember(liveSessionId, event.currentTarget);
    return {
      state,
      details,
      dialogs,
      interaction: "member" as const,
      onToggle: inspect,
      openSession: null,
      showDetailsToggle: hasDetail && !onInspect,
    };
  }
  return {
    state,
    details,
    dialogs,
    interaction: rowInteraction(
      { row, blockId, onInspect },
      hasDetail,
      assignment && bound?.kind === "live"
    ),
    onToggle: state.toggleDetail,
    openSession: state.openSession,
    showDetailsToggle: hasDetail,
  };
}
