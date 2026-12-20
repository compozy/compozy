import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_status";
import { notifyUser } from "@/lib/user-feedback";

import { parseTerminalQuote } from "@/systems/terminal/parts";

import { stageSessionTerminalQuote } from "./session-terminal-quote";
import { sessionStore, type SessionFirstPrompt } from "../stores/session-store";

/** What the operator is told when the runtime refuses the message they typed. */
export const getFirstPromptSendFailed =
  m.session_status_couldnt_send_the_first_message_it_is_waiting;

/**
 * Hands a session's queued first message to the runtime, at most once.
 *
 * The guard is the pair of statements at the top: a fresh read followed by the
 * claim, with nothing awaited between them. JavaScript runs that pair to
 * completion, so a second attempt — a StrictMode double-invoke, a remount, two
 * mounted threads — reads an already-claimed slot and returns without sending.
 *
 * A refusal never costs the operator their words: the message becomes an
 * ordinary composer draft, visible and editable, instead of disappearing.
 */
export function sendFirstPrompt(
  sessionId: string,
  send: (text: string, prompt: SessionFirstPrompt) => void | Promise<void>,
  signal?: AbortSignal,
  locale: Locale = getLocale()
): void {
  const prompt = sessionStore.getSnapshot().context.firstPrompts[sessionId];
  if (!prompt || prompt.claimed || signal?.aborted) {
    return;
  }
  sessionStore.trigger.firstPromptClaimed({ sessionId });
  const quote = parseTerminalQuote(prompt.text);
  if (quote) {
    stageSessionTerminalQuote({
      sessionId,
      terminalId: quote.terminalId,
      fromLine: quote.fromLine,
      lines: quote.lines,
    });
    sessionStore.trigger.firstPromptSent({ sessionId });
    return;
  }
  try {
    const result = send(prompt.text, prompt);
    if (result) {
      const release = () => sessionStore.trigger.firstPromptReleased({ sessionId });
      signal?.addEventListener("abort", release, { once: true });
      void result.then(
        () => {
          signal?.removeEventListener("abort", release);
          if (!signal?.aborted) sessionStore.trigger.firstPromptSent({ sessionId });
        },
        () => {
          signal?.removeEventListener("abort", release);
          if (!signal?.aborted) recoverFirstPrompt(sessionId, locale);
        }
      );
    } else {
      sessionStore.trigger.firstPromptSent({ sessionId });
    }
  } catch {
    recoverFirstPrompt(sessionId, locale);
  }
}

/** Returns an unsent handoff to the editable draft and reports the failed delivery once. */
function recoverFirstPrompt(sessionId: string, locale: Locale) {
  if (!sessionStore.getSnapshot().context.firstPrompts[sessionId]) return;
  sessionStore.trigger.firstPromptRecovered({ sessionId });
  notifyUser({ message: getFirstPromptSendFailed({}, { locale }), tone: "error" });
}
