import { isRecord } from "../internal/records";
import type { TranscriptMarkerPayload } from "./payloads";

const QUOTA_WAIT_MARKER = "transcript_marker.provider_quota_wait";
const NOT_SENT_MARKER = "transcript_marker.prompt_not_sent";
const RUNTIME_CHANGED_MARKER = "transcript_marker.runtime_changed";

/** A provider and its model, as the daemon records them in a marker. */
export interface LimitRoute {
  provider: string;
  model: string;
}

/** The conversation changed its model because of a provider limit, or came back after it. */
export interface LimitChangeView {
  kind: "model-changed" | "model-returned";
  from: LimitRoute;
  to: LimitRoute;
  /** When the limit ends; `null` when the provider gave no time. */
  until: string | null;
  /** When the change occurred; `null` in a marker without that fact. */
  at: string | null;
}

export type QuotaMarkerView =
  /** The wait ended and the session continued; `null` without a recorded duration. */
  | { kind: "resumed"; durationMs: number | null }
  | { kind: "attempts-ended" }
  /** A message that the operator stopped before it ran. */
  | { kind: "not-sent"; text: string }
  | LimitChangeView
  /** The session notice, or the message's own bubble, tells this fact. */
  | { kind: "silent" };

function evidenceText(marker: TranscriptMarkerPayload, key: string): string | null {
  const value = marker.evidence?.[key];
  return typeof value === "string" && value.trim() ? value.trim() : null;
}

// The person's own model change uses the same marker kind and has none of these reasons.
const LIMIT_CHANGES: Readonly<Record<string, LimitChangeView["kind"]>> = {
  provider_limit: "model-changed",
  provider_limit_return: "model-returned",
};

function limitChangeView(marker: TranscriptMarkerPayload): LimitChangeView | null {
  const kind = LIMIT_CHANGES[evidenceText(marker, "reason") ?? ""];
  const provider = evidenceText(marker, "provider");
  const fromProvider = evidenceText(marker, "from_provider");
  if (kind === undefined || provider === null || fromProvider === null) return null;
  return {
    kind,
    from: { provider: fromProvider, model: evidenceText(marker, "from_model") ?? "" },
    to: { provider, model: evidenceText(marker, "model") ?? "" },
    until: evidenceText(marker, "until"),
    at: evidenceText(marker, "at"),
  };
}

/** True for each marker of a provider limit. Each one is its own line and never joins a cluster. */
export function isQuotaMarker(marker: TranscriptMarkerPayload | null | undefined): boolean {
  return quotaMarkerView(marker) !== null;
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
  if (marker?.kind === RUNTIME_CHANGED_MARKER) return limitChangeView(marker);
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
