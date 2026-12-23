import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/terminal";
import type { TerminalInputRequest } from "../types";

/**
 * The words the pin puts in its title — who is waiting, and for what.
 *
 * The program on screen is what the person recognizes, so it wins. Without one, an agent's
 * request names the agent, and a prompt that the daemon found names no one: its requester is
 * the daemon's own watcher.
 */
export function terminalInputRequestTitle(
  request: TerminalInputRequest,
  locale = getLocale(),
  program?: string
): string {
  const name = program?.trim();
  if (name) {
    return request.redacted
      ? m.terminal_program_needs_password({ program: name }, { locale })
      : m.terminal_program_needs_answer({ program: name }, { locale });
  }
  if (request.source === "detected") {
    return request.redacted
      ? m.terminal_command_needs_password({}, { locale })
      : m.terminal_command_needs_answer({}, { locale });
  }
  return m.terminal_id_needs_value(
    {
      id: request.requester.id,
      value: request.redacted
        ? m.terminal_a_password({}, { locale })
        : m.terminal_an_answer({}, { locale }),
    },
    { locale }
  );
}

/** Bell title: what kind of question this is, never a paraphrase of the reason. */
export function terminalInputAttentionTitle(redacted: boolean, locale = getLocale()): string {
  return redacted
    ? m.terminal_password_requested({}, { locale })
    : m.terminal_answer_requested({}, { locale });
}

/** True when stacked cards would otherwise look interchangeable. */
export function terminalInputStackNeedsOrigin(
  requests: readonly Pick<TerminalInputRequest, "terminal_id">[]
): boolean {
  const terminals = new Set(requests.map(request => request.terminal_id));
  return terminals.size > 1;
}
