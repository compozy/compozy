import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_list";

import { ALL_PROJECTS_ID } from "@/data/session-summary";
import type { SessionListQuery, SessionSummary } from "@/data/sessions";

import { projectName, sessionTitle } from "../session-status";
import type { ComputerSessions } from "./session-list-model";
import type { ListedSession } from "./session-threads";

export type FilterFacet = "computer" | "project" | "label" | "provider";

/**
 * The filter of the list. The facets combine with AND, the values of one facet with OR. Projects
 * and labels go by name, because the same project has another ID on each computer.
 */
export type SessionListFilter = Record<FilterFacet, readonly string[]>;

export const NO_FILTER: SessionListFilter = { computer: [], project: [], label: [], provider: [] };

export interface FilterOption {
  value: string;
  name: string;
  /** The color of a label. */
  color?: string;
}

export interface FilterGroup {
  facet: FilterFacet;
  title: string;
  options: FilterOption[];
}

const FACETS: readonly FilterFacet[] = ["computer", "project", "label", "provider"];

function facetTitle(facet: FilterFacet, locale: Locale): string {
  switch (facet) {
    case "computer":
      return m.mobile_list_computer({}, { locale });
    case "project":
      return m.mobile_list_project({}, { locale });
    case "label":
      return m.mobile_list_labels({}, { locale });
    case "provider":
      return m.mobile_list_provider({}, { locale });
  }
}

/** Names of the built-in providers, as the computer reports them. */
const PROVIDER_NAME: Record<string, string> = {
  claude: "Claude Code",
  codex: "Codex",
  copilot: "GitHub Copilot CLI",
  cursor: "Cursor Agent",
  gemini: "Gemini CLI",
  opencode: "OpenCode",
};

export const providerName = (provider: string) => PROVIDER_NAME[provider] ?? provider;

/** One key for the same label on every computer. */
const labelKey = (label: { name: string; name_key: string }) =>
  label.name_key || label.name.toLowerCase();

/** One key for the same project on every computer. No language changes it. */
const projectKey = (session: SessionSummary) =>
  session.workspace_id === ALL_PROJECTS_ID ? ALL_PROJECTS_ID : session.workspace_name;

/** The words for a chosen value whose sessions left the list. */
function absentName(facet: FilterFacet, value: string, locale: Locale): string {
  if (facet === "provider") return providerName(value);
  if (facet !== "project") return value;
  return projectName({ workspace_id: value, workspace_name: value }, locale) ?? value;
}

/** The choices of the filter menu, from the loaded sessions. A facet with one choice is absent. */
export function filterGroups(
  computers: readonly ComputerSessions[],
  filter: SessionListFilter,
  locale: Locale
): FilterGroup[] {
  const options: Record<FilterFacet, Map<string, FilterOption>> = {
    computer: new Map(),
    project: new Map(),
    label: new Map(),
    provider: new Map(),
  };
  for (const { computer, sessions } of computers) {
    const { id, name } = computer.computer;
    options.computer.set(id, { value: id, name });
    for (const session of sessions) {
      const project = projectKey(session);
      const name = projectName(session, locale);
      if (project && name) options.project.set(project, { value: project, name });
      if (session.provider) {
        options.provider.set(session.provider, {
          value: session.provider,
          name: providerName(session.provider),
        });
      }
      for (const label of session.session_labels ?? []) {
        if (label.archived) continue;
        const value = labelKey(label);
        options.label.set(value, { value, name: label.name, color: label.color });
      }
    }
  }
  return FACETS.flatMap(facet => {
    // A chosen value stays in the menu when its last session leaves, so the user can remove it.
    for (const value of filter[facet]) {
      if (options[facet].has(value)) continue;
      options[facet].set(value, { value, name: absentName(facet, value, locale) });
    }
    const minimum = facet === "label" || filter[facet].length > 0 ? 1 : 2;
    const values = [...options[facet].values()];
    if (values.length < minimum) return [];
    values.sort((left, right) => left.name.localeCompare(right.name, locale));
    return [{ facet, title: facetTitle(facet, locale), options: values }];
  });
}

/** The number on the filter button: one for each facet in use, as on the desktop. */
export function filterCount(filter: SessionListFilter): number {
  return FACETS.filter(facet => filter[facet].length > 0).length;
}

/** Adds or removes one value. Only one computer applies at a time. */
export function toggleFilter(
  filter: SessionListFilter,
  facet: FilterFacet,
  value: string
): SessionListFilter {
  const values = filter[facet];
  if (values.includes(value)) {
    return { ...filter, [facet]: values.filter(other => other !== value) };
  }
  return { ...filter, [facet]: facet === "computer" ? [value] : [...values, value] };
}

const normalized = (text: string) =>
  text
    .normalize("NFD")
    .replace(/\p{Diacritic}/gu, "")
    .toLowerCase();

const words = (search: string) => normalized(search).split(/\s+/).filter(Boolean);

function searchText({ session, computerName }: ListedSession, locale: Locale): string {
  const { agent_name, provider, branch, pull_request, session_labels } = session;
  return normalized(
    [
      sessionTitle(session, locale),
      projectName(session, locale),
      agent_name,
      provider && providerName(provider),
      branch,
      pull_request && `#${pull_request.number}`,
      ...(session_labels ?? []).map(label => label.name),
      computerName,
    ]
      .filter(Boolean)
      .join("\n")
  );
}

/** Null keeps every session. The computer facet is not here: it picks whole computers. */
export function sessionMatcher(
  filter: SessionListFilter,
  search: string,
  locale: Locale
): ((row: ListedSession) => boolean) | null {
  const { project, label, provider } = filter;
  const terms = words(search);
  if (project.length + label.length + provider.length + terms.length === 0) return null;
  const projects = new Set(project);
  const labels = new Set(label);
  const providers = new Set(provider);
  return row => {
    const { session_labels, provider: runs } = row.session;
    if (projects.size > 0 && !projects.has(projectKey(row.session) ?? "")) return false;
    if (providers.size > 0 && !providers.has(runs ?? "")) return false;
    if (labels.size > 0 && !session_labels?.some(item => labels.has(labelKey(item)))) {
      return false;
    }
    if (terms.length === 0) return true;
    const text = searchText(row, locale);
    return terms.every(term => text.includes(term));
  };
}

/** The computers that the filter keeps. A computer that left the account is not a filter. */
export function filteredComputers(
  computers: readonly ComputerSessions[],
  filter: SessionListFilter
): readonly ComputerSessions[] {
  if (filter.computer.length === 0) return computers;
  const chosen = new Set(filter.computer);
  return computers.filter(({ computer }) => chosen.has(computer.computer.id));
}

/**
 * The read that finds more matches on each computer that answers. The phone holds only the newest
 * pages. A computer whose loaded sessions do not know a chosen project or label gets no read.
 */
export function searchReads(
  computers: readonly ComputerSessions[],
  filter: SessionListFilter,
  search: string
): { computerId: string; query: SessionListQuery }[] {
  const text = search.trim();
  const { project, label, provider } = filter;
  if (!text && project.length + label.length + provider.length === 0) return [];
  const projects = new Set(project);
  const labels = new Set(label);
  return filteredComputers(computers, filter).flatMap(entry => {
    const { computer, sessions, live, nextCursor } = entry;
    // Every session of this computer is already on the phone.
    if (!live || nextCursor === null) return [];
    const workspaceIds = new Set<string>();
    const labelIds = new Set<string>();
    for (const session of sessions) {
      if (projects.has(projectKey(session) ?? "")) workspaceIds.add(session.workspace_id);
      for (const item of session.session_labels ?? []) {
        if (labels.has(labelKey(item))) labelIds.add(item.id);
      }
    }
    if (project.length > 0 && workspaceIds.size === 0) return [];
    if (label.length > 0 && labelIds.size === 0) return [];
    return [
      {
        computerId: computer.computer.id,
        query: {
          text,
          workspaceIds: [...workspaceIds].sort(),
          labelIds: [...labelIds].sort(),
          providers: provider,
        },
      },
    ];
  });
}
