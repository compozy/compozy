import type { TranscriptMarkerPayload } from "../types";

const QUOTA_WAIT_MARKER = "transcript_marker.provider_quota_wait";
const NOT_SENT_MARKER = "transcript_marker.prompt_not_sent";

export type QuotaMarkerView =
  /** The wait ended and the session continued; `null` without a recorded duration. */
  | { kind: "resumed"; durationMs: number | null }
  | { kind: "attempts-ended" }
  /** A message that the operator stopped before it ran. */
  | { kind: "not-sent"; text: string }
  /** The session notice, or the message's own bubble, tells this fact. */
  | { kind: "silent" };

function evidenceText(marker: TranscriptMarkerPayload, key: string): string | null {
  const value = marker.evidence?.[key];
  return typeof value === "string" && value.trim() ? value.trim() : null;
}

/** True for each marker of a quota wait. Each one is its own line and never joins a cluster. */
export function isQuotaMarkerKind(kind: string | null | undefined): boolean {
  return kind === QUOTA_WAIT_MARKER || kind === NOT_SENT_MARKER;
}

/** What the transcript draws for a quota marker; `null` for any other marker. */
export function quotaMarkerView(
  marker: TranscriptMarkerPayload | null | undefined
): QuotaMarkerView | null {
  if (marker?.kind === NOT_SENT_MARKER) {
    const text = evidenceText(marker, "authored_text");
    // The bubble of the named turn says "Not sent". An older marker names no turn.
    return evidenceText(marker, "user_turn_id") !== null || text === null
      ? { kind: "silent" }
      : { kind: "not-sent", text };
  }
  if (marker?.kind !== QUOTA_WAIT_MARKER) return null;
  if (marker.evidence?.reason === "attempt_limit") return { kind: "attempts-ended" };
  if (marker.evidence?.status !== "resumed") return { kind: "silent" };
  const duration = marker.evidence.duration_ms;
  return {
    kind: "resumed",
    durationMs: typeof duration === "number" && duration > 0 ? duration : null,
  };
}

/** A quota marker that draws a line. The reader finds it outside a folded turn. */
export function isVisibleQuotaMarker(marker: TranscriptMarkerPayload | null | undefined): boolean {
  const view = quotaMarkerView(marker);
  return view !== null && view.kind !== "silent";
}

interface ThreadMessageLike {
  role?: string;
  content?: unknown;
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

const NO_TURNS: ReadonlySet<string> = new Set();
// A stream delta replaces only the message that grows, so each other content hits the cache.
const turnsByContent = new WeakMap<readonly unknown[], ReadonlySet<string>>();

function notSentTurns(content: readonly unknown[]): ReadonlySet<string> {
  const cached = turnsByContent.get(content);
  if (cached) return cached;
  let turns: Set<string> | undefined;
  for (const part of content) {
    if (!isRecord(part) || !isRecord(part.data) || !isRecord(part.data.marker)) continue;
    const marker = part.data.marker as unknown as TranscriptMarkerPayload;
    if (marker.kind !== NOT_SENT_MARKER) continue;
    const turn = evidenceText(marker, "user_turn_id");
    if (turn !== null) (turns ??= new Set()).add(turn);
  }
  const found = turns ?? NO_TURNS;
  turnsByContent.set(content, found);
  return found;
}

/** The operator stopped the quota wait before the message of this turn ran. */
export function isTurnNotSent(
  messages: readonly ThreadMessageLike[],
  turnId: string | null | undefined
): boolean {
  if (!turnId) return false;
  return messages.some(
    ({ role, content }) =>
      role === "assistant" && Array.isArray(content) && notSentTurns(content).has(turnId)
  );
}
