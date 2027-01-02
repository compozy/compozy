import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_subagents";
import { formatRelativeTime, type StateGlyphState } from "@compozy/ui";

import { isSubagentInFlight, isSubagentLive } from "./subagent-status";
import type { SubagentComputerView, SubagentView } from "./types";

export interface SubagentRemoteState {
  glyph: StateGlyphState;
  word: string;
  tone: "live" | "attention" | "settled" | "unconfirmed";
}

/**
 * The state that only a subagent on another computer has, or `null` when the state of the child
 * says it. The order is a contract: removed, offline with a requested stop, offline, stopping, then
 * the child. Work that finished keeps its real result, whatever the connection does later.
 */
export function subagentRemoteState(
  subagent: SubagentView,
  now: number,
  locale: Locale
): SubagentRemoteState | null {
  const { computer } = subagent;
  if (!computer) return null;
  if (!isSubagentInFlight(subagent)) {
    // The link ended before a result arrived.
    return computer.connection === "removed" && subagent.status === "interrupted"
      ? removedState(computer, locale)
      : null;
  }
  return connectionState(computer, now, locale) ?? remoteChildState(subagent, computer, locale);
}

function removedState({ name }: SubagentComputerView, locale: Locale): SubagentRemoteState {
  return {
    glyph: "stopped",
    word: m.session_subagents_no_longer_linked({ computer: name }, { locale }),
    tone: "settled",
  };
}

function connectionState(
  computer: SubagentComputerView,
  now: number,
  locale: Locale
): SubagentRemoteState | null {
  const { connection, name, stop_requested: stopRequested } = computer;
  if (connection === "removed") return removedState(computer, locale);
  if (connection === "offline") {
    return {
      glyph: "delegated",
      word: stopRequested
        ? m.session_subagents_stopping_when_back({ computer: name }, { locale })
        : lastContactText(computer, now, locale),
      tone: "unconfirmed",
    };
  }
  if (!stopRequested) return null;
  return { glyph: "running", word: m.session_subagents_stopping({}, { locale }), tone: "live" };
}

function lastContactText(computer: SubagentComputerView, now: number, locale: Locale): string {
  const { last_contact_at: lastContact } = computer;
  if (lastContact === null) return m.session_subagents_offline({}, { locale });
  const time = formatRelativeTime(lastContact, now, locale);
  return m.session_subagents_offline_last_contact({ time }, { locale });
}

/** What the child waits for on its computer, before its work starts and after it ends. */
function remoteChildState(
  subagent: SubagentView,
  { name, start, waiting_for: waitingFor }: SubagentComputerView,
  locale: Locale
): SubagentRemoteState | null {
  if (start === "pending") {
    const word = m.session_subagents_sending_to({ computer: name }, { locale });
    return { glyph: "queued", word, tone: "live" };
  }
  if (start === "unknown") {
    const word = m.session_subagents_start_not_confirmed({}, { locale });
    return { glyph: "queued", word, tone: "unconfirmed" };
  }
  // The child settled there. Its commits and files are on the way.
  if (isSubagentLive(subagent.status) && (subagent.code_return || subagent.file_return)) {
    const word = m.session_subagents_returning_results({}, { locale });
    return { glyph: "running", word, tone: "live" };
  }
  // The operator answered, and the child did not go on yet.
  if (subagent.attention_acknowledged) return null;
  switch (waitingFor) {
    case "approval":
    case "question":
      return needsYouState(locale);
    case "slot": {
      const word = m.session_subagents_queued_on({ computer: name }, { locale });
      return { glyph: "queued", word, tone: "live" };
    }
    case "subagents": {
      const word = m.session_subagents_waiting_on_subagents({}, { locale });
      return { glyph: "delegated", word, tone: "live" };
    }
    default:
      return subagent.status === "waiting" ? needsYouState(locale) : null;
  }
}

function needsYouState(locale: Locale): SubagentRemoteState {
  const word = m.session_subagents_needs_you({}, { locale });
  return { glyph: "attention", word, tone: "attention" };
}

/** What a screen reader hears after the title of a row: the state and the computer. */
export function subagentStateDescription(
  { computer }: SubagentView,
  word: string,
  locale: Locale
): string {
  // Most remote states name the computer.
  if (!computer || word.includes(computer.name)) return word;
  return m.session_subagents_word_on_computer({ word, computer: computer.name }, { locale });
}
