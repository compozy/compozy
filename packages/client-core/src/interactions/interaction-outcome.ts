/**
 * Interaction outcome mapping (Business Rule 24, `_dx.md` § Late answers). The computer accepts the
 * first answer. A later answer gets a 200 with `outcome: "already-resolved"` and the winner's
 * `resolved_by`; the interaction read returns the stored status.
 */

/** Who settled an interaction, read from the stored `resolved_by` actor. */
export type InteractionResolver =
  /** `device:<id>`; `deviceName` is null when the cloud device list does not know the ID. */
  | { readonly kind: "device"; readonly deviceId: string; readonly deviceName: string | null }
  /** `operator`, `operator:control`, or a computer rule or policy. */
  | { readonly kind: "computer" }
  /** `session:<id>` (also the daemon's `agent_session:<id>`). */
  | { readonly kind: "agent"; readonly sessionId: string }
  /** The system actor: the request expired. */
  | { readonly kind: "system" }
  | { readonly kind: "unknown" };

/** `decision` is the winning choice of a permission, or the winning answer text of a question. */
export type InteractionState =
  | { readonly kind: "pending" }
  /** This client's answer won. */
  | {
      readonly kind: "answered";
      readonly decision: string | null;
      readonly resolvedBy: InteractionResolver;
      readonly resolvedAt: string | null;
    }
  /** Another answer won first; no decision of this client was applied. */
  | {
      readonly kind: "already-answered";
      readonly decision: string | null;
      readonly resolvedBy: InteractionResolver;
      readonly resolvedAt: string | null;
    }
  /** The session queue is full: the computer applied nothing and the request still waits. */
  | { readonly kind: "queue-full" }
  | { readonly kind: "expired" }
  | { readonly kind: "canceled" }
  /** The computer does not know the request, or it was settled more than 24 hours ago. */
  | { readonly kind: "unavailable" };

const ALREADY_RESOLVED_OUTCOME = "already-resolved";
const QUEUE_FULL_OUTCOME = "queue-full";
const CANCELED_OUTCOME = "canceled";
const INTERACTION_NOT_FOUND_CODE = "interaction_not_found";

/** Who this client is, and the names of the account's devices (`GET /v1/devices`). */
export interface InteractionReader {
  readonly selfDeviceId?: string | null;
  readonly deviceNameOf?: (deviceId: string) => string | null | undefined;
}

const SYSTEM_ACTORS: ReadonlySet<string> = new Set(["system", "timeout", "provider"]);
const COMPUTER_ACTORS: ReadonlySet<string> = new Set(["operator", "rule", "policy"]);

/** Reads a `resolved_by` actor. `deviceNameOf` reads the name from the cloud device list. */
export function interactionResolver(
  resolvedBy: string | null | undefined,
  deviceNameOf: (deviceId: string) => string | null | undefined = () => null
): InteractionResolver {
  const actor = resolvedBy?.trim() ?? "";
  if (actor.startsWith("device:")) {
    const deviceId = actor.slice("device:".length);
    return { kind: "device", deviceId, deviceName: deviceNameOf(deviceId)?.trim() || null };
  }
  if (COMPUTER_ACTORS.has(actor) || actor.startsWith("operator:")) return { kind: "computer" };
  if (actor.startsWith("session:")) return { kind: "agent", sessionId: actor.slice(8) };
  if (actor.startsWith("agent_session:")) return { kind: "agent", sessionId: actor.slice(14) };
  if (SYSTEM_ACTORS.has(actor)) return { kind: "system" };
  return { kind: "unknown" };
}

/** The fields of an approve or answer 200 response that the mapping reads. */
export interface InteractionAnswerResult {
  readonly outcome?: string | null;
  readonly decision?: string | null;
  readonly resolved_decision?: string | null;
  readonly resolved_answer?: string | null;
  readonly resolved_by?: string | null;
  readonly resolved_at?: string | null;
}

function isSelf(resolver: InteractionResolver, reader: InteractionReader): boolean {
  return (
    resolver.kind === "device" &&
    reader.selfDeviceId != null &&
    resolver.deviceId === reader.selfDeviceId
  );
}

/**
 * Maps an approve or answer 200. `already-resolved` reads the winner: a system resolution reads
 * as expired, and a win by this same device is a retry of an answer that already reached the
 * computer. `queue-full` applied nothing. Any other outcome is this client's answer.
 */
export function interactionAnswerState(
  result: InteractionAnswerResult,
  reader: InteractionReader = {}
): InteractionState {
  if (result.outcome === QUEUE_FULL_OUTCOME) return { kind: "queue-full" };
  if (result.outcome === CANCELED_OUTCOME) return { kind: "canceled" };
  const resolvedBy = interactionResolver(result.resolved_by, reader.deviceNameOf);
  const resolvedAt = result.resolved_at ?? null;
  if (result.outcome === ALREADY_RESOLVED_OUTCOME) {
    if (resolvedBy.kind === "system") return { kind: "expired" };
    return {
      kind: isSelf(resolvedBy, reader) ? "answered" : "already-answered",
      decision: result.resolved_decision || result.resolved_answer || null,
      resolvedBy,
      resolvedAt,
    };
  }
  return {
    kind: "answered",
    decision: result.decision || result.resolved_answer || null,
    resolvedBy,
    resolvedAt,
  };
}

/** The fields of `GET …/interactions/:request_id` that the mapping reads. */
export interface InteractionRead {
  readonly status: string;
  /** Set for a permission. */
  readonly decision?: string | null;
  /** Set for a question. */
  readonly answer?: string | null;
  readonly resolved_by?: string | null;
  readonly resolved_at?: string | null;
}

/**
 * Maps the stored interaction status. `orphaned` shows as pending; a resolution by another
 * actor than `selfDeviceId` reads as already answered, a system resolution as expired.
 */
export function interactionReadState(
  read: InteractionRead,
  reader: InteractionReader = {}
): InteractionState {
  switch (read.status) {
    case "pending":
    case "orphaned":
      return { kind: "pending" };
    case "timed_out":
      return { kind: "expired" };
    case "canceled":
      return { kind: "canceled" };
    default: {
      const resolvedBy = interactionResolver(read.resolved_by, reader.deviceNameOf);
      if (resolvedBy.kind === "system") return { kind: "expired" };
      return {
        kind: isSelf(resolvedBy, reader) ? "answered" : "already-answered",
        decision: read.decision || read.answer || null,
        resolvedBy,
        resolvedAt: read.resolved_at ?? null,
      };
    }
  }
}

/**
 * Maps a refused interaction read or answer. Null means a connection or access error, which says
 * nothing about the request.
 */
export function interactionStateForRefusal(refusal: {
  readonly status: number;
  readonly code?: string | null;
}): InteractionState | null {
  return refusal.status === 404 && refusal.code === INTERACTION_NOT_FOUND_CODE
    ? { kind: "unavailable" }
    : null;
}
