import type { Locale } from "@compozy/i18n";
import { parseSessionPromptRefusal } from "./session-prompt-refusal";
import type { SessionSendEnvelope } from "./session-unconfirmed-send";

const DETACHED_REBIND_BODY_TIMEOUT_MS = 5_000;

/**
 * Settles the composer draft a prompt POST took. The draft is consumed once the
 * daemon accepts the prompt, and given back when the daemon refuses it. A prompt
 * without an authoritative answer may already run: its identity waits for Retry,
 * because the draft would come back as a new message that runs twice.
 */
export interface SessionPromptOutcome {
  accepted: (messageId: string | null) => void;
  canceled: (messageId: string | null) => void;
  /** The prompt never left this browser; its draft returns without a notice. */
  returned: (messageId: string | null) => void;
  /** The daemon refused it: the draft returns with the reason. */
  notSent: (messageId: string | null, reason: string | null) => void;
  /** Nobody knows if the daemon recorded it: only a replay of this identity can tell. */
  unconfirmed: (envelope: SessionSendEnvelope) => void;
}

/**
 * Runtime teardown (navigation, a profile switch) stops the chat while a POST
 * may still be waiting for admission. The daemon keeps executing it either
 * way, so the request runs on detached and its answer decides the draft.
 */
export function settleDetachedPrompt(
  request: Promise<Response>,
  messageId: string | null,
  envelope: SessionSendEnvelope | null,
  outcome: SessionPromptOutcome,
  locale: Locale
): void {
  const settleUnconfirmed = () => {
    if (envelope) outcome.unconfirmed(envelope);
    else outcome.notSent(messageId, null);
  };
  void request.then(async response => {
    if (response.ok) {
      outcome.accepted(messageId);
      await response.body?.cancel().catch(() => undefined);
      return;
    }
    if (response.status >= 500 && response.status !== 504) {
      // A 5xx may follow durable acceptance: not a refusal.
      await response.body?.cancel().catch(() => undefined);
      settleUnconfirmed();
      return;
    }
    // Only the structured 504 is an explicit refusal. Bound the read after headers so
    // the prompt settles even if the error body stalls after the composer closes.
    const refusalBody =
      response.status === 504 && response.body
        ? new Response(
            response.body.pipeThrough(new TransformStream<Uint8Array, Uint8Array>(), {
              signal: AbortSignal.timeout(DETACHED_REBIND_BODY_TIMEOUT_MS),
            })
          )
        : response;
    const refusal = parseSessionPromptRefusal(
      response.status,
      await refusalBody.text().catch(() => ""),
      locale
    );
    if (response.status < 500 || refusal.rebindTimeout) {
      outcome.notSent(messageId, refusal.reason);
      return;
    }
    settleUnconfirmed();
  }, settleUnconfirmed);
}
