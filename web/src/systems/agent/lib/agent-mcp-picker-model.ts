import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent";
import { foldSearchText, searchTextIncludes } from "@compozy/ui";
import { authorizeLabel, type SettingsMCPServerEntry } from "@/systems/settings";

import type { AgentPayload, UpdateAgentParams } from "../types";

export type ServerInput = NonNullable<UpdateAgentParams["agent"]["mcp_servers"]>[number];

export type AgentMCPPickerStatus =
  | { kind: "needs-sign-in" }
  | { kind: "tools"; count: number }
  | { kind: "none" };

export interface AgentMCPPickerRow {
  name: string;
  transport: "remote" | "local";
  source: string;
  status: AgentMCPPickerStatus;
  checked: boolean;
  /** Older daemons cannot remove saved attachments. */
  removable?: boolean;
  saved: boolean;
}

/**
 * Agent references resolve against configured servers only, so extension-owned
 * servers are not attachable; staged agent-local definitions keep their name.
 */
export function attachableServers(
  entries: SettingsMCPServerEntry[],
  additions: ServerInput[]
): SettingsMCPServerEntry[] {
  const stagedDefinitions = new Set(additions.flatMap(a => (a.reference ? [] : [a.name])));
  return entries.filter(
    entry => (!entry.owner || entry.owner === "manual") && !stagedDefinitions.has(entry.name)
  );
}

/** Plain-words origin line built from the effective source the daemon reports. */
export function agentMCPSourceLabel(
  entry: SettingsMCPServerEntry,
  locale: Locale = getLocale()
): string {
  const where =
    entry.transport === "http"
      ? m.agent_remote({}, { locale })
      : m.agent_runs_on_this_computer({}, { locale });
  const kind = entry.source_metadata.effective_source.kind;
  return kind.startsWith("workspace-")
    ? m.agent_where_added_by_a_file_in_this_project({ where }, { locale })
    : m.agent_where_added_by_you({ where }, { locale });
}

function pickerStatus(
  entry: SettingsMCPServerEntry,
  locale: Locale = getLocale()
): AgentMCPPickerStatus {
  if (authorizeLabel(entry, locale) !== null) return { kind: "needs-sign-in" };
  const count = entry.runtime_status?.tool_count ?? 0;
  return count > 0 ? { kind: "tools", count } : { kind: "none" };
}

/** Keep saved attachments checked unless the daemon supports explicit removal. */
export function agentMCPPickerRows(
  {
    entries,
    agent,
    additions,
    overrides,
  }: {
    entries: SettingsMCPServerEntry[];
    agent: AgentPayload;
    additions: ServerInput[];
    overrides: Record<string, boolean>;
  },
  locale: Locale = getLocale()
): AgentMCPPickerRow[] {
  const saved = new Set((agent.mcp_servers ?? []).map(server => server.name));
  const staged = new Set(additions.flatMap(a => (a.reference ? [a.name] : [])));
  return attachableServers(entries, additions).map(entry => {
    const isSaved = saved.has(entry.name);
    const removable = Boolean(isSaved && agent.can_remove_mcp_servers && !agent.package_owned);
    return {
      name: entry.name,
      transport: entry.transport === "http" ? "remote" : "local",
      source: agentMCPSourceLabel(entry, locale),
      status: pickerStatus(entry, locale),
      // Own keys only: a server named like an inherited property (`constructor`) has no toggle.
      checked:
        (isSaved && !removable) ||
        (Object.hasOwn(overrides, entry.name)
          ? overrides[entry.name]!
          : isSaved || staged.has(entry.name)),
      saved: isSaved,
      removable,
    };
  });
}

export function filterAgentMCPPickerRows(rows: AgentMCPPickerRow[], query: string) {
  const needle = foldSearchText(query.trim());
  if (!needle) return rows;
  return rows.filter(row => [row.name, row.source].some(text => searchTextIncludes(text, needle)));
}

/**
 * Applies the picker toggles to the staged additions: an unchecked staged
 * reference leaves staging, a newly checked server becomes a name reference,
 * and agent-local definitions are untouched.
 */
export function nextAgentMCPAdditions(
  additions: ServerInput[],
  overrides: Record<string, boolean>,
  saved: ReadonlySet<string>
): ServerInput[] {
  const kept = additions.filter(a => !(a.reference && overrides[a.name] === false));
  const present = new Set(kept.map(a => a.name));
  const added = Object.entries(overrides).flatMap(([name, checked]) =>
    checked && !present.has(name) && !saved.has(name) ? [{ name, reference: true }] : []
  );
  return [...kept, ...added];
}
