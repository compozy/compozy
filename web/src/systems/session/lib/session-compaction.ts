import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_status";
import { SessionApiError } from "../adapters/session-api-errors";
import type { SessionPayload } from "../types";
import { hasActivePrompt } from "./session-running";

export type SessionCompactionCommand = "compact" | "compress";

/** Daemon refusals the rail explains in the daemon's own words. */
const COMPACTION_REFUSAL_CODES: ReadonlySet<string> = new Set([
  "session_busy",
  "compaction_unsupported",
]);

export const getCompactionFailureMessage = m.session_status_couldnt_request_compaction_try_again;

/**
 * Selects the agent's compaction command the way the daemon does
 * (`session.ResolveCompactionCommand`): a name is the exact advertised name
 * after trimming, and `compact` wins over `compress`. The request is refused
 * as `compaction_unsupported` for any other spelling, so the action is not
 * offered for one.
 */
export function resolveCompactionCommand(
  commands: readonly { name: string }[]
): SessionCompactionCommand | null {
  let compress = false;
  for (const command of commands) {
    const name = command.name.trim();
    if (name === "compact") return "compact";
    if (name === "compress") compress = true;
  }
  return compress ? "compress" : null;
}

/**
 * Whether a compaction request can be admitted now: the agent advertises a
 * compaction command, the session is active, and no prompt is in flight. A
 * stalled prompt (`hung`/`unhealthy` badge) is still in flight, so this reads
 * the active turn, not the display badge. The daemon still owns the verdict
 * (`session_busy`); this keeps the control honest about requests it would
 * certainly refuse.
 */
export function canCompactNow(session: SessionPayload): boolean {
  return (
    resolveCompactionCommand(session.available_commands) !== null &&
    session.state === "active" &&
    !hasActivePrompt(session)
  );
}

/**
 * The literal fallback is admissible whenever the session can take a turn, even
 * though the agent never announced a compaction command. The endpoint still owns
 * the verdict and reports the send as "not advertised".
 */
export function canSendCompactionFallback(session: SessionPayload): boolean {
  return session.state === "active" && !hasActivePrompt(session);
}

/** The inline sentence for a failed request: the daemon's message for a refusal, otherwise a generic line. */
export function describeCompactionFailure(error: unknown, locale: Locale): string {
  if (
    error instanceof SessionApiError &&
    error.code !== null &&
    COMPACTION_REFUSAL_CODES.has(error.code)
  ) {
    return error.message;
  }
  return getCompactionFailureMessage({}, { locale });
}
