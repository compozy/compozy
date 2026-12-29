import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/terminal";
import type { Filter, FilterFieldsConfig } from "@compozy/ui";

import type { TerminalActorKind, TerminalJournalFilters } from "../types";

/**
 * The journal's filters, spoken through the shared `Filters` primitive.
 *
 * Chips are the single source of interaction state; the query reads the
 * `TerminalJournalFilters` projection derived from them. Only complete values
 * project — a text chip still being typed filters nothing yet.
 */

const isOperatorForLocale = (locale = getLocale()) => [
  { value: "is", label: m.terminal_is({}, { locale }) },
];

const ACTOR_KINDS: readonly TerminalActorKind[] = ["human", "agent", "remote_agent", "system"];

function isActorKind(value: string): value is TerminalActorKind {
  return (ACTOR_KINDS as readonly string[]).includes(value);
}

export function terminalJournalFilterFields(locale = getLocale()): FilterFieldsConfig<string> {
  return [
    {
      key: "actor",
      label: m.terminal_who({}, { locale }),
      type: "select",
      operators: isOperatorForLocale(locale),
      options: [
        { value: "human", label: m.terminal_a_person({}, { locale }) },
        { value: "agent", label: m.terminal_an_agent({}, { locale }) },
        {
          value: "remote_agent",
          label: m.terminal_an_agent_on_another_computer({}, { locale }),
        },
        { value: "system", label: "CompozyOS" },
      ],
    },
    {
      key: "result",
      label: m.terminal_result({}, { locale }),
      type: "select",
      operators: isOperatorForLocale(locale),
      options: [{ value: "failed", label: m.terminal_finished_with_errors({}, { locale }) }],
    },
    {
      key: "since",
      label: m.terminal_since({}, { locale }),
      type: "text",
      operators: isOperatorForLocale(locale),
      placeholder: "24h",
    },
    {
      key: "terminal",
      label: m.terminal_terminal({}, { locale }),
      type: "text",
      operators: isOperatorForLocale(locale),
      placeholder: "term-…",
    },
  ];
}

/** One chip per fact — the journal never carries two values for one field. */
export function terminalJournalChipsFromFilters(filters: TerminalJournalFilters): Filter<string>[] {
  return [
    ...(filters.actor
      ? [{ id: "actor", field: "actor", operator: "is", values: [filters.actor] }]
      : []),
    ...(filters.failed
      ? [{ id: "result", field: "result", operator: "is", values: ["failed"] }]
      : []),
    ...(filters.since
      ? [{ id: "since", field: "since", operator: "is", values: [filters.since] }]
      : []),
    ...(filters.terminalId
      ? [{ id: "terminal", field: "terminal", operator: "is", values: [filters.terminalId] }]
      : []),
  ];
}

export function terminalJournalFiltersFromChips(chips: Filter<string>[]): TerminalJournalFilters {
  const next: TerminalJournalFilters = {};
  for (const chip of chips) {
    const value = chip.values[0]?.trim() ?? "";
    if (value === "") continue;
    if (chip.field === "actor" && isActorKind(value)) next.actor = value;
    if (chip.field === "result" && value === "failed") next.failed = true;
    if (chip.field === "since") next.since = value;
    if (chip.field === "terminal") next.terminalId = value;
  }
  return next;
}
