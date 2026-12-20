import type { Locale } from "@compozy/i18n";
import { parseSessionPromptRefusal } from "./session-prompt-refusal";

const DETACHED_REBIND_BODY_TIMEOUT_MS = 5_000;

/**
 * Settles the composer draft a prompt POST took. The draft is consumed only
 * once the daemon accepts the prompt; a refusal, or a request that never got
 * an answer, gives it back to its session.
 */
export interface SessionPromptOutcome {
  accepted: (messageId: string | null) => void;
  canceled: (messageId: string | null) => void;
  /** The prompt never left this browser; its draft returns without a notice. */
  returned: (messageId: string | null) => void;
  /** The daemon refused it, or never answered: the draft returns with the reason. */
  notSent: (messageId: string | null, reason: string | null) => void;
}

/**
 * Runtime teardown (navigation, a profile switch) stops the chat while a POST
 * may still be waiting for admission. The daemon keeps executing it either
 * way, so the request runs on detached and its answer decides the draft.
 */
export function settleDetachedPrompt(
  request: Promise<Response>,
  messageId: string | null,
  outcome: SessionPromptOutcome,
  locale: Locale
): void {
  void request.then(
    async response => {
      if (response.ok) {
        outcome.accepted(messageId);
        await response.body?.cancel().catch(() => undefined);
        return;
      }
      if (response.status >= 500 && response.status !== 504) {
        // A 5xx may follow durable acceptance: not a refusal. With no composer left to hold
        // a retryable pending-ack row, the draft returns as unconfirmed instead of being lost.
        await response.body?.cancel().catch(() => undefined);
        outcome.notSent(messageId, null);
        return;
      }
      // Only the structured 504 is an explicit refusal. Bound the read after headers so
      // the draft returns even if the error body stalls after the composer closes.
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
      outcome.notSent(
        messageId,
        response.status < 500 || refusal.rebindTimeout ? refusal.reason : null
      );
    },
    () => outcome.notSent(messageId, null)
  );
}
