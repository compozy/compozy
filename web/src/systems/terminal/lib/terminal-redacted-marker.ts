import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/terminal";
/**
 * The only thing that may survive a redacted answer: how long it was.
 *
 * Stream, replay, and the resolved pin all quote this exact phrase so a
 * length marker cannot drift into a second wording that looks like content.
 */
export function terminalRedactedInputCopy(characters: number, locale = getLocale()): string {
  return characters === 1
    ? m.terminal_hidden_input_characters_character({ characters }, { locale })
    : m.terminal_hidden_input_characters_characters({ characters }, { locale });
}
