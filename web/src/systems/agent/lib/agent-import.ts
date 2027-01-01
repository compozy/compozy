import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent";
import { queryOptions } from "@tanstack/react-query";

import { AgentImportError, fetchAgentImportSources } from "../adapters/agent-import-api";
import type { AgentImportItem, AgentImportPlan } from "../types";
import { agentKeys } from "./query-keys";

/** Other apps change their own files, so each visit looks at the disk again. */
export function agentImportSourcesOptions(profile: string) {
  return queryOptions({
    queryKey: agentKeys.importSources(profile),
    queryFn: ({ signal }) => fetchAgentImportSources(profile, signal),
    staleTime: 0,
    gcTime: 0,
    retry: false,
    refetchOnWindowFocus: false,
  });
}

/** The preview on screen, and only the choices that differ from its default selection. */
export interface AgentImportDraft {
  sourceId: string;
  plan: AgentImportPlan;
  choices: Readonly<Record<string, boolean>>;
  /** The source changed after the last preview, and nothing was imported. */
  changed: boolean;
}

export function isImportItemChosen(draft: AgentImportDraft, item: AgentImportItem) {
  return item.selectable && (draft.choices[item.id] ?? item.selected);
}

export function importSelection(draft: AgentImportDraft) {
  return draft.plan.items.filter(item => isImportItemChosen(draft, item)).map(item => item.id);
}

/**
 * Moves the choices to a new preview of the same agent. A cleared item stays cleared. An item that
 * the person added stays only while its text and its reason are the ones that the person read.
 */
function carriedChoices(previous: AgentImportDraft, plan: AgentImportPlan) {
  const before = new Map(previous.plan.items.map(item => [item.id, item]));
  return Object.fromEntries(
    plan.items.flatMap(item => {
      const choice = previous.choices[item.id];
      const read = before.get(item.id);
      if (choice === undefined || !read || !item.selectable) return [];
      const same = read.text === item.text && read.reason === item.reason;
      return !choice || same ? [[item.id, choice] as const] : [];
    })
  );
}

export function nextImportDraft(
  sourceId: string,
  plan: AgentImportPlan,
  previous: AgentImportDraft | null,
  changed = false
): AgentImportDraft {
  const choices = previous?.sourceId === sourceId ? carriedChoices(previous, plan) : {};
  return { sourceId, plan, choices, changed };
}

export type AgentImportIssue = "name" | "expired" | "refused" | "failed";

/** What the person can do about a failure. A changed source is not one: it has a new preview. */
export function agentImportIssue(error: Error | null): AgentImportIssue | null {
  if (!error) return null;
  if (!(error instanceof AgentImportError)) return "failed";
  if (error.plan) return null;
  if (error.code === "agent_import_conflict") return "name";
  if (error.status === 404) return "expired";
  return error.status === 400 ? "refused" : "failed";
}

const PRODUCTS: Record<string, string> = {
  hermes: "Hermes",
  openclaw: "OpenClaw",
  openbot: "OpenBot",
};

export function importProductName(product: string) {
  return PRODUCTS[product] ?? product;
}

const KINDS: Record<AgentImportItem["kind"], typeof m.agent_import_kind_note> = {
  instructions: m.agent_import_kind_instructions,
  note: m.agent_import_kind_note,
  routine: m.agent_import_kind_routine,
  skill: m.agent_import_kind_skill,
  heartbeat: m.agent_import_kind_heartbeat,
  excluded: m.agent_import_kind_excluded,
};

export function importKindLabel(item: AgentImportItem, locale: Locale) {
  return KINDS[item.kind]({}, { locale });
}

const EXCLUDED: Partial<Record<AgentImportItem["reason"], typeof m.agent_import_title_settings>> = {
  permissions: m.agent_import_title_permissions,
  channels: m.agent_import_title_channels,
  credentials: m.agent_import_title_credentials,
  history: m.agent_import_title_history,
  settings: m.agent_import_title_settings,
};

/** An excluded part has a code for a title. Every other title is the person's own text. */
export function importItemTitle(item: AgentImportItem, locale: Locale) {
  if (item.kind !== "excluded") {
    return item.title === item.kind ? importKindLabel(item, locale) : item.title;
  }
  return EXCLUDED[item.reason]?.({}, { locale }) ?? item.title;
}

const REASONS: Record<
  Exclude<AgentImportItem["reason"], "included">,
  typeof m.agent_import_reason_secret
> = {
  secret: m.agent_import_reason_secret,
  suspicious: m.agent_import_reason_suspicious,
  critical: m.agent_import_reason_critical,
  memory_limit: m.agent_import_reason_memory_limit,
  unsupported_schedule: m.agent_import_reason_unsupported_schedule,
  script: m.agent_import_reason_script,
  chained: m.agent_import_reason_chained,
  bundled: m.agent_import_reason_bundled,
  permissions: m.agent_import_reason_permissions,
  channels: m.agent_import_reason_channels,
  credentials: m.agent_import_reason_credentials,
  history: m.agent_import_reason_history,
  settings: m.agent_import_reason_settings,
  unsupported: m.agent_import_reason_unsupported,
  too_large: m.agent_import_reason_too_large,
  existing: m.agent_import_reason_existing,
  schedule_changed: m.agent_import_reason_schedule_changed,
};

/** Why an item stays out, or what the person chose for it. Nothing for an item that just enters. */
export function importItemReason(item: AgentImportItem, chosen: boolean, locale: Locale) {
  if (item.reason !== "included") {
    const reason = REASONS[item.reason]({}, { locale });
    return chosen ? `${reason} ${m.agent_import_you_added({}, { locale })}` : reason;
  }
  return chosen ? null : m.agent_import_you_cleared({}, { locale });
}
