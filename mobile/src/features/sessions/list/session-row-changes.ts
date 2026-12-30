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
  // A pull request or a check keeps the row in another column.
  const board_column = row.board_column === "needs_you" ? column : row.board_column;
  return {
    ...row,
    // The checks and the schedules of an always-on agent decide its place, so the next read has it.
    ...(row.instance_summary ? {} : { badge, board_column }),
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
      // `unseen` counts failures and open requests. More of them than failures must be requests.
      attention: Math.max(
        0,
        subagents.attention - Math.max(0, (subagents.unseen ?? 0) - subagents.failed)
      ),
      unseen: 0,
    },
  };
}

/** Draws the mark only on the signals that these sessions had. A newer one stays on its row. */
function seenSince(
  sessions: readonly SessionSummary[],
  draw: (row: SessionSummary) => SessionSummary
): SessionChange {
  const marked = new Map(sessions.map(row => [row.id, row.attention_changed_at]));
  // A row without a time has no newer signal: `NaN` is not greater than any time.
  const isNewer = ({ id, attention_changed_at: at }: SessionSummary) =>
    marked.has(id) && Date.parse(at ?? "") > (Date.parse(marked.get(id) ?? "") || 0);
  return { kind: "changed", draw: row => (isNewer(row) ? row : draw(row)) };
}

export const seen = (session: SessionSummary) => seenSince([session], seenRow);
export const familySeen = (sessions: readonly SessionSummary[]) =>
  seenSince(sessions, seenFamilyRow);

/** Shows the state that the computer answered to a stop. */
export function stoppedTo(state: SessionStopState): SessionChange {
  return { kind: "changed", draw: row => stoppedRow(row, state) };
}

/** Shows some values of the summary that the computer answered. */
export function changedTo(values: Partial<SessionSummary>): SessionChange {
  return { kind: "changed", draw: row => ({ ...row, ...values }) };
}
