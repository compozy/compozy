import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/terminal";
import type { TerminalActorKind, TerminalJournalEntry } from "../types";
import { terminalRemoteAgentLabel, type TerminalRemoteOwner } from "./terminal-owner";

const UUID_SHAPE = /^[0-9a-f]{8}-[0-9a-f]{4}-[1-8][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/i;

const kindLabelForLocale = (locale = getLocale()): Record<TerminalActorKind, string> => ({
  human: m.terminal_a_person({}, { locale }),
  agent: m.terminal_an_agent({}, { locale }),
  remote_agent: m.terminal_an_agent_on_another_computer({}, { locale }),
  system: "CompozyOS",
});

/**
 * Who ran the command, from the fields the journal row actually carries.
 *
 * A UUID is a machine id, not a name, so the kind label stands in. A readable
 * id is shown as itself.
 */
export function terminalJournalActorLabel(
  actor: Pick<TerminalJournalEntry["actor"], "id" | "kind">,
  locale = getLocale()
): string {
  return readableId(actor.id) ?? kindLabelForLocale(locale)[actor.kind];
}

function readableId(value: string): string | undefined {
  const id = value.trim();
  return id === "" || UUID_SHAPE.test(id) ? undefined : id;
}

/**
 * The actor of a row, with the computer of an agent that ran the command from another one. The row
 * keeps the computer after the terminal closes. An older row has only the agent, so there the
 * terminal that is still open says the computer.
 */
export function terminalJournalActorName(
  actor: TerminalJournalEntry["actor"],
  openedBy: TerminalRemoteOwner | undefined,
  locale: Locale
): string {
  const label = terminalJournalActorLabel(actor, locale);
  if (actor.kind !== "remote_agent") return label;
  const agent = readableId(actor.id);
  if (actor.computer_id || actor.computer_name) {
    return terminalRemoteAgentLabel(
      { agent_name: agent, computer_name: actor.computer_name },
      locale
    );
  }
  return openedBy && agent && openedBy.agent_name?.trim() === agent
    ? terminalRemoteAgentLabel(openedBy, locale)
    : label;
}
