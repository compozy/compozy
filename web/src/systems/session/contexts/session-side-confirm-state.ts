import type { SessionSideItem } from "../adapters/session-side-api";
import { leaveSideChat, type SessionSidePanelState } from "./session-side-panel-state";

/**
 * How a side-only delete settled, as the confirmation needs it: a family change carries the
 * reread row (null when the reread failed); every other kind only names the outcome.
 */
export type SessionSideDeleteSettlement =
  | { kind: "changed"; side: SessionSideItem | null }
  | { kind: "deleted" | "gone" | "cleanup-failed" | "failed" | "restore-failed" };

/** Close asks first for a side chat that still answers (US-008.AC-2). */
export function confirmSideClose(state: SessionSidePanelState, id: string | null) {
  return state.closingId === id ? state : { ...state, closingId: id };
}

/** A closed side chat leaves the panel, and its confirmation with it. */
export function closeSide(state: SessionSidePanelState, id: string, openIds: readonly string[]) {
  return leaveSideChat({ ...state, closingId: null }, id, openIds);
}

/** Opens the delete confirmation on `side` as listed now; `token` names this dialog instance. */
export function confirmSideDelete(
  state: SessionSidePanelState,
  token: string,
  side: SessionSideItem
): SessionSidePanelState {
  return {
    ...state,
    deleteConfirm: { token, side, confirmedSubagentCount: null, ready: true, restoreFailed: false },
  };
}

export function dismissSideDelete(state: SessionSidePanelState): SessionSidePanelState {
  return state.deleteConfirm === null ? state : { ...state, deleteConfirm: null };
}

/** The confirmed delete runs: the reviewed row cannot be confirmed again until it settles. */
export function startSideDelete(state: SessionSidePanelState, token: string) {
  const confirm = state.deleteConfirm;
  if (confirm?.token !== token) return state;
  return { ...state, deleteConfirm: { ...confirm, ready: false } };
}

/**
 * The confirmation after a delete settled. Only a family change replaces the reviewed row: the
 * dialog names what grew and the operator confirms again against the reread row (`_uiux.md` S4).
 * A failed reread stays unconfirmable. A rolled-back delete deleted nothing, so the same reviewed
 * row can be confirmed again. A delete whose file restore failed stays open, unconfirmable, until
 * the operator checks the files and opens it again. Any other outcome dismisses it. A settlement
 * for another dialog instance leaves the confirmation as it is.
 */
function settledDeleteConfirm(
  state: SessionSidePanelState,
  token: string,
  reviewed: SessionSideItem,
  outcome: SessionSideDeleteSettlement
): SessionSidePanelState["deleteConfirm"] {
  const confirm = state.deleteConfirm;
  if (confirm?.token !== token) return confirm;
  switch (outcome.kind) {
    case "changed":
      return {
        token,
        side: outcome.side ?? confirm.side,
        confirmedSubagentCount: reviewed.owned_subagent_count,
        ready: outcome.side !== null,
        restoreFailed: false,
      };
    case "failed":
      return { ...confirm, ready: true };
    case "restore-failed":
      return { ...confirm, ready: false, restoreFailed: true };
    default:
      return null;
  }
}

/**
 * A settled delete updates its confirmation and, once the family is gone (deleted, or deleted
 * with failed cleanup), leaves the panel for the side chats listed now.
 */
export function settleSideDelete(
  state: SessionSidePanelState,
  event: {
    token: string;
    side: SessionSideItem;
    outcome: SessionSideDeleteSettlement;
    openIds: readonly string[];
  }
): SessionSidePanelState {
  const deleteConfirm = settledDeleteConfirm(state, event.token, event.side, event.outcome);
  const next = deleteConfirm === state.deleteConfirm ? state : { ...state, deleteConfirm };
  const gone = event.outcome.kind === "deleted" || event.outcome.kind === "cleanup-failed";
  return gone ? leaveSideChat(next, event.side.id, event.openIds) : next;
}
