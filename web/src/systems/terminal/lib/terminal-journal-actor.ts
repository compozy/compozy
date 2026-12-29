import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/terminal";
import type { TerminalActorKind, TerminalJournalEntry } from "../types";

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
 * The wire has `actor.id` and `actor.kind` only. A UUID is a machine id, not a
 * name, so the kind label stands in. A readable id is shown as itself.
 */
export function terminalJournalActorLabel(
  actor: Pick<TerminalJournalEntry["actor"], "id" | "kind">,
  locale = getLocale()
): string {
  const id = actor.id.trim();
  if (id === "" || UUID_SHAPE.test(id)) return kindLabelForLocale(locale)[actor.kind];
  return id;
}
