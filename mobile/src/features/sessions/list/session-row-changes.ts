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

/** The place of a session that has nothing new to see. A silenced request stays open. */
function seenPlace(row: SessionSummary): Pick<SessionSummary, "badge" | "board_column"> {
  const { instance_summary: agent, state, turn_running: working } = row;
  if (agent) {
    // The computer places an always-on agent by its work, checks and schedules, also when stopped.
    if (working || agent.last_check_status === "running") {
      return { badge: "running", board_column: "working" };
    }
    return agent.state === "active" && (agent.checks_enabled || agent.active_schedules_count > 0)
      ? { badge: "waiting", board_column: "waiting" }
      : { badge: "idle", board_column: "done" };
  }
  // A session that a restart released keeps its work, so it rests as Idle and not as Stopped.
  if (state === "stopped" && !row.restart) return { badge: "stopped", board_column: "done" };
  return row.attention_acknowledgeable
    ? { badge: "running", board_column: "working" }
    : { badge: "idle", board_column: "done" };
}

/** What a session shows after its signal is seen. */
function seenRow(row: SessionSummary): SessionSummary {
  if (!canMarkSeen(row)) return row;
  const open = row.attention_acknowledgeable === true;
  const { badge, board_column } = seenPlace(row);
  return {
    ...row,
    badge,
    // A pull request or a check keeps the row in another column.
    board_column: row.board_column === "needs_you" ? board_column : row.board_column,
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
