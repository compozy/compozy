import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_forms";
import type { HookCatalogEntry, SettingsHookEntry } from "../types";

export interface HookRetirementInfo {
  retired: true;
  replacement: string | null;
  isSafetyHook: boolean;
  note: string;
}

export interface HookDisplayRow {
  name: string;
  event: string;
  mode: string;
  enabled: boolean;
  matcher: SettingsHookEntry["declaration"]["matcher"];
  commandLine: string | null;
  retirement: HookRetirementInfo | null;
  settingsEntry: SettingsHookEntry | null;
}

const SAFETY_VETO_EVENT = "task.run.pre_claim";

/** Mirrors `internal/retired/catalog.go` (`HookEvent`). Empty string means no replacement. */
const RETIRED_HOOK_EVENTS: Readonly<Record<string, string>> = {
  "coordinator.decision": "",
  "coordinator.failed": "",
  "coordinator.pre_spawn": "",
  "coordinator.spawned": "",
  "coordinator.stopped": "",
  "task.blocked": "",
  "task.needs_attention": "",
  "task.recovered": "",
  "task.run.completed": "loop.execution.completed",
  "task.run.enqueued": "loop.execution.enqueued",
  "task.run.failed": "loop.execution.failed",
  "task.run.lease_expired": "loop.execution.lease_expired",
  "task.run.lease_extended": "loop.execution.lease_extended",
  "task.run.lease_recovered": "loop.execution.lease_recovered",
  "task.run.post_claim": "loop.execution.claimed",
  "task.run.pre_claim": "loop.execution.pre_claim",
  "task.run.released": "loop.execution.released",
  "task.status_changed": "",
  "task.unblocked": "",
};

const RETIRED_MATCHER_KEYS = new Set([
  "task_id",
  "run_id",
  "workflow_id",
  "coordinator_session_id",
]);

function hasNonEmptyString(record: Record<string, unknown>, keys: ReadonlySet<string>): boolean {
  for (const [key, value] of Object.entries(record)) {
    if (keys.has(key) && typeof value === "string" && value.trim() !== "") return true;
  }
  return false;
}

export function hasRetiredHookMatcher(
  matcher: SettingsHookEntry["declaration"]["matcher"] | undefined
): boolean {
  if (!matcher) return false;
  if (hasNonEmptyString(matcher as Record<string, unknown>, RETIRED_MATCHER_KEYS)) return true;
  const autonomy = matcher.autonomy;
  if (autonomy && hasNonEmptyString(autonomy as Record<string, unknown>, RETIRED_MATCHER_KEYS)) {
    return true;
  }
  return false;
}

export function buildHookRetirementInfo(
  event: string,
  replacement?: string | null,
  matcherRetired = false,
  locale: Locale = getLocale()
): HookRetirementInfo {
  const trimmed = replacement?.trim() || null;
  const isSafetyHook = event === SAFETY_VETO_EVENT;
  let note: string;
  if (isSafetyHook) {
    note = trimmed
      ? m.settings_forms_safety_hook_no_longer_vetoes_claims_use_trimmed({ trimmed }, { locale })
      : m.settings_forms_safety_hook_no_longer_vetoes_claims_no_replacement({}, { locale });
  } else if (trimmed) {
    note = m.settings_forms_retired_no_longer_runs_use_trimmed({ trimmed }, { locale });
  } else if (matcherRetired) {
    note = m.settings_forms_retired_matcher_filter_no_longer_runs_remove_the({}, { locale });
  } else {
    note = m.settings_forms_retired_no_replacement({}, { locale });
  }
  return {
    retired: true,
    replacement: trimmed,
    isSafetyHook,
    note,
  };
}

export function resolveHookRetirement(
  entry: { event: string; matcher?: SettingsHookEntry["declaration"]["matcher"] },
  catalog?: HookCatalogEntry | null,
  locale: Locale = getLocale()
): HookRetirementInfo | null {
  if (catalog?.retired) {
    const event = catalog.event || entry.event;
    const matcherRetired =
      !(event in RETIRED_HOOK_EVENTS) && hasRetiredHookMatcher(catalog.matcher ?? entry.matcher);
    const replacement =
      catalog.retirement_replacement?.trim() ||
      (event in RETIRED_HOOK_EVENTS ? RETIRED_HOOK_EVENTS[event] : "");
    return buildHookRetirementInfo(event, replacement, matcherRetired, locale);
  }
  if (entry.event in RETIRED_HOOK_EVENTS) {
    return buildHookRetirementInfo(
      entry.event,
      RETIRED_HOOK_EVENTS[entry.event],
      undefined,
      locale
    );
  }
  if (hasRetiredHookMatcher(entry.matcher)) {
    return buildHookRetirementInfo(entry.event, null, true, locale);
  }
  return null;
}

function formatMode(mode: string | undefined): string {
  return mode === "sync" ? "blocking" : (mode ?? "async");
}

function formatCommandLine(declaration: SettingsHookEntry["declaration"]): string | null {
  if (!declaration.command) return null;
  return [declaration.command, ...(declaration.args ?? [])].join(" ");
}

/**
 * Merges settings-scoped hook declarations with retired entries from the
 * resolved hook catalog so retired hooks stay visible, disabled, and preserved
 * with their daemon-reported replacement guidance.
 */
export function buildHooksDisplayRows(
  hooks: readonly SettingsHookEntry[],
  catalogHooks: readonly HookCatalogEntry[] = [],
  locale: Locale = getLocale()
): HookDisplayRow[] {
  const catalogByName = new Map<string, HookCatalogEntry>();
  for (const item of catalogHooks) {
    const existing = catalogByName.get(item.name);
    if (!existing || (item.retired && !existing.retired)) {
      catalogByName.set(item.name, item);
    }
  }

  const seen = new Set<string>();
  const rows: HookDisplayRow[] = hooks.map(entry => {
    seen.add(entry.name);
    const catalog = catalogByName.get(entry.name);
    const retirement = resolveHookRetirement(
      { event: entry.declaration.event, matcher: entry.declaration.matcher },
      catalog,
      locale
    );
    return {
      name: entry.name,
      event: entry.declaration.event,
      mode: formatMode(entry.declaration.mode),
      enabled: retirement === null && entry.declaration.enabled !== false,
      matcher: entry.declaration.matcher,
      commandLine: formatCommandLine(entry.declaration),
      retirement,
      settingsEntry: entry,
    };
  });

  for (const item of catalogHooks) {
    if (!item.retired || seen.has(item.name)) continue;
    seen.add(item.name);
    rows.push({
      name: item.name,
      event: item.event,
      mode: formatMode(item.mode),
      enabled: false,
      matcher: item.matcher,
      commandLine: null,
      retirement: resolveHookRetirement({ event: item.event, matcher: item.matcher }, item, locale),
      settingsEntry: null,
    });
  }

  return rows;
}
