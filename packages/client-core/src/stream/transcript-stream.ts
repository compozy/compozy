import { SESSION_MOVED_EVENT_TYPE, type SessionMoveEvent } from "./session-move-events";

/** Where the transcript can still be read (US-013.EC-2). */
export type TranscriptAvailability =
  | { readonly kind: "available" }
  /** "This session moved to {computerName}." */
  | {
      readonly kind: "moved";
      readonly computerId: string;
      readonly computerName: string;
      readonly sessionId: string;
    }
  /** "This session no longer exists." */
  | { readonly kind: "gone" };

/** The stream connection: `reconnecting` shows the "Reconnecting…" line (US-013.EC-1). */
export type TranscriptConnection = "connecting" | "live" | "reconnecting" | "closed";

/**
 * The connection and availability of one stream. The resume cursor is not here: it comes from the
 * applied pages (`transcriptStreamCursor`), because a received frame can still fail to apply.
 */
export interface TranscriptStreamState {
  readonly connection: TranscriptConnection;
  readonly availability: TranscriptAvailability;
}

export type TranscriptStreamAction =
  /** The client opens the stream, for the first time or again after a drop or a suspend. */
  | { readonly type: "open" }
  | { readonly type: "event"; readonly moveEvents?: readonly SessionMoveEvent[] }
  | { readonly type: "error" }
  | { readonly type: "refused"; readonly status: number; readonly code?: string | null };

export const AVAILABLE_TRANSCRIPT: TranscriptAvailability = { kind: "available" };

export const INITIAL_TRANSCRIPT_STREAM_STATE: TranscriptStreamState = {
  connection: "connecting",
  availability: AVAILABLE_TRANSCRIPT,
};

/**
 * The availability after the move events of one frame. A `session.moved` event where this
 * session is the source moves the reader to the target computer. A target-side event keeps the
 * session available: the session arrived here.
 */
export function transcriptAvailabilityAfterMoves(
  current: TranscriptAvailability,
  events: readonly SessionMoveEvent[]
): TranscriptAvailability {
  let next = current;
  for (const event of events) {
    if (event.type !== SESSION_MOVED_EVENT_TYPE || event.role !== "source") continue;
    next = {
      kind: "moved",
      computerId: event.target?.computerId ?? "",
      computerName: event.target?.name ?? "",
      sessionId: event.target?.sessionId ?? "",
    };
  }
  return next;
}

/**
 * Maps a refused stream or read to an availability. A 404 (`session_not_found` or no code) means
 * the session no longer exists. Other refusals return null: they are connection errors, not
 * availability.
 */
export function transcriptAvailabilityForRefusal(refusal: {
  readonly status: number;
  readonly code?: string | null;
}): TranscriptAvailability | null {
  if (refusal.status === 404 && (refusal.code == null || refusal.code === "session_not_found")) {
    return { kind: "gone" };
  }
  return null;
}

/** Returns the same state when it already reports the lost connection. */
function reconnecting(state: TranscriptStreamState): TranscriptStreamState {
  return state.connection === "reconnecting" ? state : { ...state, connection: "reconnecting" };
}

/**
 * The transcript stream state machine shared by every client (US-013). It returns the same state
 * object when nothing changed, so a client can skip its update.
 */
export function reduceTranscriptStream(
  state: TranscriptStreamState,
  action: TranscriptStreamAction
): TranscriptStreamState {
  if (state.availability.kind !== "available") return state;
  switch (action.type) {
    case "open":
      // Only the first open connects. Every later one resumes, and only an event proves it live.
      return state.connection === "connecting" ? state : reconnecting(state);
    case "event": {
      const availability = transcriptAvailabilityAfterMoves(
        state.availability,
        action.moveEvents ?? []
      );
      const connection = availability.kind === "available" ? "live" : "closed";
      return connection === state.connection && availability === state.availability
        ? state
        : { connection, availability };
    }
    case "error":
      return reconnecting(state);
    case "refused": {
      const availability = transcriptAvailabilityForRefusal(action);
      return availability ? { ...state, connection: "closed", availability } : reconnecting(state);
    }
  }
}
