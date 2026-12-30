import type { SessionStopState, SessionSummary } from "@/data/sessions";

import type { SessionChange } from "./session-changes-store";

/** A session that still stops can still work, so its row keeps the badge until a read. */
function stoppedRow(row: SessionSummary, state: SessionStopState): SessionSummary {
  if (state !== "stopped") return { ...row, state };
  const board_column = row.board_column === "working" ? "done" : row.board_column;
  return { ...row, state, badge: "stopped", turn_running: false, board_column };
}

const canMarkSeen = (row: SessionSummary) =>
  row.attention_dismissible === true || row.attention_acknowledgeable === true;

/** What a session shows after its signal is seen. A silenced request stays open. */
function seenRow(row: SessionSummary): SessionSummary {
  if (!canMarkSeen(row)) return row;
  const open = row.attention_acknowledgeable === true;
  const badge = row.state === "stopped" ? "stopped" : open ? "running" : "idle";
  const column = badge === "running" ? "working" : "done";
  return {
    ...row,
    badge,
    // A pull request or a check keeps the row in another column.
    board_column: row.board_column === "needs_you" ? column : row.board_column,
    attention: undefined,
    attention_dismissible: false,
    attention_acknowledgeable: false,
    attention_acknowledged: open || row.attention_acknowledged,
    returned_from_later_at: null,
  };
}

/** The same for a session whose child sessions are seen with it. */
function seenFamilyRow(row: SessionSummary): SessionSummary {
  const { children, annotated, subagent_summary: subagents } = row;
  return {
    ...seenRow(row),
    children: children && { ...children, needs_you: 0 },
    annotated: annotated && { ...annotated, needs_you: 0 },
    subagent_summary: subagents && {
      ...subagents,
      attention: Math.max(0, subagents.attention - (subagents.unseen ?? 0)),
      unseen: 0,
    },
  };
}

export const SEEN: SessionChange = { kind: "changed", draw: seenRow };
export const FAMILY_SEEN: SessionChange = { kind: "changed", draw: seenFamilyRow };

/** Shows the state that the computer answered to a stop. */
export function stoppedTo(state: SessionStopState): SessionChange {
  return { kind: "changed", draw: row => stoppedRow(row, state) };
}

/** Shows some values of the summary that the computer answered. */
export function changedTo(values: Partial<SessionSummary>): SessionChange {
  return { kind: "changed", draw: row => ({ ...row, ...values }) };
}
