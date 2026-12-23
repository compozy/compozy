import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/terminal";

import type {
  TerminalInputOutcome,
  TerminalInputRequest,
  TerminalResolvedInputRequest,
} from "@/systems/terminal/parts";

/** How a request ended: here (`sent`, `refused`), or somewhere else. */
export type SessionTerminalInputNote = "sent" | "refused" | "answered" | "superseded" | "expired";

export type SessionTerminalInputState =
  | { kind: "waiting" }
  /** The answer is on its way. The state never holds the answer. */
  | { kind: "sending" }
  /** One quiet line that says how the request ended. */
  | { kind: "settled"; note: SessionTerminalInputNote }
  /** The line was read. The record stays until the daemon drops the request too. */
  | { kind: "left" };

/** One terminal request as the conversation shows it. */
export interface SessionTerminalInput {
  request: TerminalInputRequest;
  /** The program that asks, when the daemon knows it. */
  program?: string;
  state: SessionTerminalInputState;
}

export type SessionTerminalInputSource = Omit<SessionTerminalInput, "state">;

/** The words for a request that ended without an answer from this client. */
export function sessionTerminalInputNote(
  outcome: TerminalInputOutcome | undefined
): SessionTerminalInputNote {
  switch (outcome) {
    case "answered":
      return "answered";
    case "rejected":
      return "refused";
    case "expired":
      return "expired";
    case "superseded":
    case undefined:
      return "superseded";
  }
}

/**
 * Joins what the conversation shows with what the daemon still waits for. A request that ends
 * elsewhere becomes a quiet line, and a request that is being answered here waits for that answer.
 * Returns the same array when nothing changes.
 */
export function syncSessionTerminalInputs(
  shown: readonly SessionTerminalInput[],
  live: readonly SessionTerminalInputSource[],
  resolved: readonly TerminalResolvedInputRequest[]
): readonly SessionTerminalInput[] {
  const open = new Map(live.map(item => [item.request.id, item]));
  let changed = false;
  const next = shown.flatMap((item): SessionTerminalInput[] => {
    const current = open.get(item.request.id);
    open.delete(item.request.id);
    if (current) {
      // The program leaves the screen before its request does, so the last known name stays.
      if (current.program === undefined || current.program === item.program) return [item];
      changed = true;
      return [{ ...item, program: current.program }];
    }
    if (item.state.kind === "left") {
      changed = true;
      return [];
    }
    if (item.state.kind !== "waiting") return [item];
    changed = true;
    const outcome = resolved.find(entry => entry.id === item.request.id)?.outcome;
    return [{ ...item, state: { kind: "settled", note: sessionTerminalInputNote(outcome) } }];
  });
  for (const item of open.values()) {
    changed = true;
    next.push({ ...item, state: { kind: "waiting" } });
  }
  return changed ? next : shown;
}

/** A request that still needs the person, also while the answer is on its way. */
export function sessionTerminalInputIsOpen(item: SessionTerminalInput): boolean {
  return item.state.kind === "waiting" || item.state.kind === "sending";
}

/** How a request ended, in one line. */
export function sessionTerminalInputNoteText(
  { request }: SessionTerminalInput,
  note: SessionTerminalInputNote,
  locale: Locale
): string {
  switch (note) {
    case "sent":
      return request.redacted
        ? m.terminal_input_password_sent({}, { locale })
        : m.terminal_input_answer_sent({}, { locale });
    case "refused":
      return request.source === "detected"
        ? m.terminal_input_command_stopped({}, { locale })
        : m.terminal_input_request_declined({}, { locale });
    case "answered":
      return m.terminal_input_already_answered({}, { locale });
    case "superseded":
      return m.terminal_input_not_needed({}, { locale });
    case "expired":
      return m.terminal_input_request_expired({}, { locale });
  }
}
