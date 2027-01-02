import type { AgentMove, AgentMoveEndpoint } from "@/systems/agent/companion-view";

/** Where the agent is, as this computer's copy of the move says it. */
export type AgentMovePlace =
  /** No move holds the agent: it works on this computer. */
  | "here"
  /** The move ended before its confirmation, so the agent works here again. */
  | "failed"
  | "moving"
  | "canceling"
  /** The move is confirmed, and the other computer starts the agent. */
  | "confirmed"
  /** The move is confirmed, and the other computer does not answer. */
  | "no-answer"
  | "moved"
  /** The agent moved to a computer that left the account. */
  | "lost"
  | "arriving"
  /** The copy arrived, and the source left the account before the confirmation. */
  | "prepared"
  | "restoring"
  /** A later move gave the agent to another computer. */
  | "elsewhere";

const SOURCE_PLACES: Readonly<Record<string, AgentMovePlace>> = {
  freeze: "moving",
  export: "moving",
  prepare: "moving",
  reserve: "moving",
  confirm: "moving",
  canceling: "canceling",
  archive: "confirmed",
  activate: "confirmed",
  complete: "confirmed",
  completed: "moved",
  failed: "failed",
  restoring: "restoring",
  superseded: "elsewhere",
};

const TARGET_PLACES: Readonly<Record<string, AgentMovePlace>> = {
  arriving: "arriving",
  prepared: "arriving",
  restoring: "restoring",
  superseded: "elsewhere",
};

/** The places that only the facts of the daemon can change (`can_restore`, `can_retry`, owner). */
const OPEN_PLACES: ReadonlySet<AgentMovePlace> = new Set(["confirmed", "moved", "arriving"]);

/** The side of the move that is the computer the record came from. */
export function agentMoveOwnSide(move: AgentMove): AgentMoveEndpoint {
  return move.role === "target" ? move.target : move.source;
}

/** The side of the move that is the other computer. */
export function agentMoveOtherSide(move: AgentMove): AgentMoveEndpoint {
  return move.role === "target" ? move.source : move.target;
}

/** The owner that the account names, when it is not the computer that the move itself implies. */
function ownerPlace(move: AgentMove): AgentMovePlace | null {
  const owner = move.owner_computer_id;
  if (!owner || move.phase !== "completed") return null;
  if (owner === agentMoveOwnSide(move).computer_id) return "here";
  return owner === move.target.computer_id ? null : "elsewhere";
}

export function agentMovePlace(move: AgentMove): AgentMovePlace {
  const places = move.role === "target" ? TARGET_PLACES : SOURCE_PLACES;
  const place = places[move.phase] ?? "here";
  if (!OPEN_PLACES.has(place)) return place;
  const owner = ownerPlace(move);
  if (owner) return owner;
  if (move.can_restore) return move.role === "target" ? "prepared" : "lost";
  return move.can_retry ? "no-answer" : place;
}

/** The computer that has the agent now, or null when the record does not name it. */
export function agentMoveOwnerName(move: AgentMove): string | null {
  return move.owner_computer_name || null;
}

const STEP_OF_PHASE: Readonly<Record<string, number>> = {
  freeze: 0,
  export: 1,
  prepare: 1,
  reserve: 2,
  confirm: 2,
  archive: 3,
  activate: 3,
  complete: 3,
  completed: 4,
};

/** The step that runs now: Pausing, Copying, Confirming, Starting. 4 when all of them ended. */
export function agentMoveStep(move: Pick<AgentMove, "phase">): number {
  return STEP_OF_PHASE[move.phase] ?? 0;
}

/** The places where the steps of the dialog still go on. */
const RUNNING_PLACES: ReadonlySet<AgentMovePlace> = new Set(["moving", "confirmed", "no-answer"]);

/** The last step that a dialog saw: the present step of a move that runs, or else the one before. */
export function agentMoveLastStep(
  move: AgentMove | undefined,
  before: number | null
): number | null {
  return move && RUNNING_PLACES.has(agentMovePlace(move)) ? agentMoveStep(move) : before;
}

interface AgentMoveSubject {
  /** The move that the dialog shows, or null when it offers a plan. */
  current: AgentMove | null;
  /** A failed move from before, which the plan mentions. */
  earlier: AgentMove | null;
}

/** What the last move of an agent is for a dialog. A move that it does not follow is history. */
export function agentMoveSubject(move: AgentMove | undefined, followed: boolean): AgentMoveSubject {
  if (!move) return { current: null, earlier: null };
  const place = agentMovePlace(move);
  if (followed && place !== "here") return { current: move, earlier: null };
  return { current: null, earlier: place === "failed" ? move : null };
}

/** The archived agent of this session works on another computer, so nobody can restore it here. */
export function sessionAgentMovedAway(session: {
  instance_summary?: { moved_to_computer_id?: string } | null;
}): boolean {
  return Boolean(session.instance_summary?.moved_to_computer_id);
}
