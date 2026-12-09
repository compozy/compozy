/**
 * Session move state read from the session payload: `computer_move` (the latest hop) and
 * `computer_move_request` (the agent's open card). Each function maps the wire strings of
 * `_dx.md` §Computer move object to the view words the status line, banner, menu and card use.
 */
import type { SessionMoveLocationResponse } from "../adapters/session-move-api";
import type {
  ComputerMovePayload,
  ComputerMoveRequestPayload,
  ComputerMoveWritersPayload,
  SessionPayload,
} from "../types";
import { isSubagentSession, sessionTreeParentId } from "./session-hierarchy";
import type {
  SessionMovedWorktreeReason,
  SessionMoveRequestStatus,
  SessionMoveStatusPhase,
  SessionMoveWriter,
} from "./session-move-view";
import { isUserControllableSession } from "./session-running";

type MoveOf = ComputerMovePayload | null | undefined;

/** The hop where this session is the source; a target hop (an arrival) never seals the session. */
function sourceMove(move: MoveOf): ComputerMovePayload | null {
  return move?.role === "source" ? move : null;
}

/**
 * Whether "Continue on another computer…" is offered (`_uiux.md` S1, UT-060): a live, top-level
 * user session that is not an always-on main and has no open or finished move as a source. An
 * aborted move leaves the session eligible again. It mirrors the daemon's `move_not_eligible`
 * check, so the menu never offers a move the daemon refuses for these reasons.
 */
export function sessionCanMoveToComputer(session: SessionPayload): boolean {
  if (
    !isUserControllableSession(session) ||
    session.archived_at !== null ||
    session.replaced_by_session_id
  )
    return false;
  if (session.instance_id?.trim()) return false;
  if (isSubagentSession(session) || sessionTreeParentId(session) !== "") return false;
  const move = sourceMove(session.computer_move);
  return move === null || move.phase === "aborted";
}

/** The status line word of an open move on the source (`_uiux.md` S3), or null. */
export function sessionMoveStatusPhase(move: MoveOf): SessionMoveStatusPhase | null {
  const source = sourceMove(move);
  switch (source?.phase) {
    case "pending":
      return source.pending_reason === "writers_changed" ? "review" : "after-turn";
    case "freezing":
    case "exporting":
      return "moving";
    case "committed":
      return "waiting";
    default:
      return null;
  }
}

/**
 * The source copy is sealed and read-only once the move commits (US-005). Writes on a sealed copy
 * return `session_moved` or `session_move_in_progress`, so the views drop their write controls.
 */
export function sessionMoveIsSealed(move: MoveOf): boolean {
  const phase = sourceMove(move)?.phase;
  return phase === "committed" || phase === "moved";
}

/** The computer a moved copy points to: "Moved to {name}" (`_uiux.md` S5, S8). */
export function sessionMovedTargetName(move: MoveOf): string | null {
  const source = sourceMove(move);
  return source?.phase === "moved" ? source.target.computer_name : null;
}

/** A session copy on one computer, as the chain resolver names it. */
export interface SessionMoveChainParty {
  computerId: string;
  computerName: string;
  sessionId: string;
}

/** Where "Open on" leads from a moved copy (C2, ADR-003 §6). */
export interface SessionMovedDestination extends SessionMoveChainParty {
  /**
   * The chain stopped early (`last_seen`): the last location the resolver verified. Null when
   * the chain resolved to its end or no answer exists yet.
   */
  lastSeen: SessionMoveChainParty | null;
}

function chainParty(at: SessionMoveLocationResponse["location"]): SessionMoveChainParty {
  return {
    computerId: at.computer_id,
    computerName: at.computer_name || at.computer_id,
    sessionId: at.session_id,
  };
}

/**
 * The computer and session that "Open on" opens, bound to the resolver's answer. A complete chain
 * opens its end. A chain that stopped after a hop opens the last verified location and names it
 * "Last seen". A chain that stopped at this copy verified only this copy: "Open on" keeps this
 * copy's own target, whose registry status then marks it offline or unlinked.
 */
export function sessionMovedDestination(
  move: ComputerMovePayload,
  location: SessionMoveLocationResponse | null | undefined
): SessionMovedDestination {
  const target: SessionMoveChainParty = {
    computerId: move.target.computer_id,
    computerName: move.target.computer_name,
    sessionId: move.target.session_id,
  };
  if (!location) return { ...target, lastSeen: null };
  const at = chainParty(location.location);
  const open = location.hops > 0 ? at : target;
  return { ...open, lastSeen: location.last_seen ? at : null };
}

const WORKTREE_REASONS: ReadonlySet<string> = new Set<SessionMovedWorktreeReason>([
  "changed_after_move",
  "shared",
  "cleanup_failed",
  "changed_after_release_preview",
]);

/** Why the source kept its worktree, or null when it was removed, never existed or is pending. */
export function sessionMovedWorktreeReason(move: MoveOf): SessionMovedWorktreeReason | null {
  const worktree = sourceMove(move)?.worktree;
  if (worktree?.disposition !== "retained") return null;
  const reason = worktree.reason ?? "";
  return WORKTREE_REASONS.has(reason) ? (reason as SessionMovedWorktreeReason) : "cleanup_failed";
}

/**
 * The writers that stop before the copy (Q21). A writer that was not in the confirmed list is
 * marked new, so the review shows what started after the operator confirmed.
 */
export function sessionMoveWriters(writers: ComputerMoveWritersPayload): SessionMoveWriter[] {
  const confirmed = new Set(writers.confirmed.map(writer => writer.id));
  return writers.current.map(writer => ({
    id: writer.id,
    name: writer.name,
    command: writer.command ?? "",
    kind: writer.kind === "terminal" ? "terminal" : "process",
    isNew: !confirmed.has(writer.id),
  }));
}

/**
 * What "Stop and move" confirms (`POST /api/session-moves/{id}/confirm`): the list on screen and
 * its revision. The daemon answers `409 move_writers_changed` when either is stale.
 */
export function sessionMoveWritersConfirmation(writers: ComputerMoveWritersPayload): {
  writers_revision: number;
  confirmed_writers: string[];
} {
  return {
    writers_revision: writers.revision,
    confirmed_writers: writers.current.map(writer => writer.id),
  };
}

/**
 * The live card status of an open request (ADR-007 §1): `pending` proposes; a `confirmed` card
 * follows its move until the move settles and the card leaves a receipt row.
 */
export function sessionMoveRequestStatus(
  request: ComputerMoveRequestPayload,
  move: MoveOf
): SessionMoveRequestStatus {
  if (request.status !== "confirmed") return "proposed";
  const phase = sessionMoveStatusPhase(move);
  if (phase === "after-turn") return "pending-after-turn";
  if (phase === "review") return "writers-changed";
  return "moving";
}

const RECEIPT_STATUSES: Readonly<Record<string, SessionMoveRequestStatus>> = {
  moved: "moved",
  failed: "failed",
  dismissed: "dismissed",
  dismissed_by_input: "dismissed-by-message",
  superseded: "superseded",
  expired: "expired",
};

/** The receipt row of a terminal card status from the transcript, or null for a live status. */
export function sessionMoveReceiptStatus(status: string): SessionMoveRequestStatus | null {
  return RECEIPT_STATUSES[status] ?? null;
}

/** What "Continue on another computer…" opens (`_uiux.md` S11). */
export type SessionMoveEntry = "dialog" | "upgrade" | "link";

/**
 * The menu item stays for every eligible session. Without Pro it opens the upgrade prompt. When
 * this computer is not linked to the account, it opens the link prompt. Otherwise the dialog.
 */
export function sessionMoveEntry({
  pro,
  linked,
}: {
  pro: boolean;
  linked: boolean;
}): SessionMoveEntry {
  if (!pro) return "upgrade";
  return linked ? "dialog" : "link";
}
