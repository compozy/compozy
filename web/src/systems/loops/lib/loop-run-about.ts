import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import type { LoopDefinition, LoopRunRecord } from "../types";

export interface LoopRunInputRow {
  key: string;
  label: string;
  value: string;
  /** Declared `type: agent` inputs render with an avatar seed. */
  isAgent: boolean;
}

function isScalar(value: unknown): value is string | number | boolean {
  return typeof value === "string" || typeof value === "number" || typeof value === "boolean";
}

/** `pr` → "PR" (short keys read as initialisms); `max_files` → "Max files". */
export function humanizeInputKey(key: string): string {
  const spaced = key.replace(/[_-]+/g, " ").trim();
  if (spaced.length <= 3 && !spaced.includes(" ")) return spaced.toUpperCase();
  return spaced.charAt(0).toUpperCase() + spaced.slice(1);
}

function scalarEntries(run: LoopRunRecord): [string, string | number | boolean][] {
  return Object.entries(run.inputs ?? {})
    .filter((entry): entry is [string, string | number | boolean] => isScalar(entry[1]))
    .sort(([a], [b]) => a.localeCompare(b));
}

/** One About row per scalar run input, agent-bound inputs flagged for an avatar. */
export function buildInputRows(
  run: LoopRunRecord,
  definition: Pick<LoopDefinition, "inputs"> | undefined
): LoopRunInputRow[] {
  return scalarEntries(run).map(([key, value]) => ({
    key,
    label: humanizeInputKey(key),
    value: String(value),
    isAgent: definition?.inputs?.[key]?.type === "agent",
  }));
}

const startOriginLabelsForLocale = (locale = getLocale()): Record<string, string> => ({
  manual: m.loops_start_hand({}, { locale }),
  cli: m.loops_the_cli({}, { locale }),
  http: m.loops_an_api_call({}, { locale }),
  uds: m.loops_a_local_socket_call({}, { locale }),
  native_tool: m.loops_an_agent_tool_call({}, { locale }),
  schedule: m.loops_a_schedule({}, { locale }),
  webhook: m.loops_a_webhook({}, { locale }),
  event: m.loops_an_event({}, { locale }),
});

/** Unprefixed origin/actor (`hand`, `A schedule · nightly`) for the About rail. */
export function humanizeStartOrigin(run: LoopRunRecord, locale = getLocale()): string {
  const kind = run.started_origin_kind?.trim() ?? "";
  const ref = run.started_origin_ref?.trim() ?? "";
  const label =
    startOriginLabelsForLocale(locale)[kind] ?? (kind || m.loops_start_hand({}, { locale }));
  return ref ? `${label} · ${ref}` : label;
}
