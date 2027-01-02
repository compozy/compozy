import type { Locale } from "@compozy/i18n";

import { sessionRuntimeProjection } from "@/data/session-runtime";
import type { FacetMatch, SessionKind, SessionSummary } from "@/data/sessions";

import { projectName, sessionTitle } from "../session-status";
import type { ComputerSessions } from "./session-list-model";
import { DEFAULT_PROFILE, profileOf } from "./session-profiles";
import { projectKey } from "./session-sections";
import { hierarchyParentId, type ListedSession, type SessionMatch } from "./session-threads";

/** One facet for each label group. `label:` alone has the labels outside every group. */
export type LabelFacet = `label:${string}`;
export type FilterFacet =
  | "computer"
  | "profile"
  | "type"
  | "agent"
  | "model"
  | "project"
  | LabelFacet;

export const UNGROUPED: LabelFacet = "label:";

/** The value of the profile facet that lists every profile. No profile has this name. */
export const ALL_PROFILES = "*";

/** The value for a session without a label of the group. No label has a name that starts so. */
export const NO_LABEL = " none";

export interface FacetChoice {
  match: FacetMatch;
  values: readonly string[];
}

/**
 * The filter of the list. The facets combine with AND, the values of one facet with OR. Projects
 * and labels go by name, because the same project has another ID on each computer.
 */
export interface SessionListFilter {
  /** A facet without values filters nothing. It can still wait with "is not". */
  facets: Partial<Record<FilterFacet, FacetChoice>>;
  /** Only the sessions without a label. */
  unlabeled: boolean;
  /** Adds the sessions that an automation started. */
  automation: boolean;
}

export const NO_FILTER: SessionListFilter = { facets: {}, unlabeled: false, automation: false };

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

export const isLabelFacet = (facet: string): facet is LabelFacet => facet.startsWith("label:");

export const facetChoice = (filter: SessionListFilter, facet: FilterFacet): FacetChoice =>
  filter.facets[facet] ?? { match: "is", values: [] };

/** The facets that filter now. */
export const usedFacets = ({ facets }: SessionListFilter): [FilterFacet, FacetChoice][] =>
  (Object.entries(facets) as [FilterFacet, FacetChoice][]).filter(
    ([, choice]) => choice.values.length > 0
  );

/** These facets choose what the computers send. They take one value, and no "is not". */
export const isScopeFacet = (facet: FilterFacet): boolean =>
  facet === "computer" || facet === "profile";

/** The profile that the list reads. Null reads every profile. */
export function chosenProfile(filter: SessionListFilter): string | null {
  const [profile = DEFAULT_PROFILE] = facetChoice(filter, "profile").values;
  return profile === ALL_PROFILES ? null : profile;
}

/** The value is in use. Without a choice, the list shows the default profile. */
export const isChosen = (filter: SessionListFilter, facet: FilterFacet, value: string): boolean =>
  facet === "profile"
    ? (chosenProfile(filter) ?? ALL_PROFILES) === value
    : facetChoice(filter, facet).values.includes(value);

/** The filter drops sessions of the computers and the profile that it reads. */
export const narrows = (filter: SessionListFilter): boolean =>
  filter.unlabeled || usedFacets(filter).some(([facet]) => !isScopeFacet(facet));

/** The number on the filter button: one for each facet in use, as on the desktop. */
export const filterCount = (filter: SessionListFilter): number =>
  usedFacets(filter).length + Number(filter.unlabeled) + Number(filter.automation);

function withChoice(
  filter: SessionListFilter,
  facet: FilterFacet,
  choice: FacetChoice
): SessionListFilter {
  const facets = { ...filter.facets };
  if (choice.match === "is" && choice.values.length === 0) delete facets[facet];
  else facets[facet] = choice;
  return {
    ...filter,
    facets,
    // A session cannot have a label and be without one.
    unlabeled: filter.unlabeled && !(isLabelFacet(facet) && choice.values.length > 0),
  };
}

/** Adds or removes one value. Only one computer and one profile apply at a time. */
export function toggleFilter(
  filter: SessionListFilter,
  facet: FilterFacet,
  value: string
): SessionListFilter {
  const { match, values } = facetChoice(filter, facet);
  if (values.includes(value)) {
    return withChoice(filter, facet, { match, values: values.filter(other => other !== value) });
  }
  if (value === NO_LABEL) return withChoice(filter, facet, { match: "is", values: [value] });
  if (facet === "profile" && value === DEFAULT_PROFILE) {
    return withChoice(filter, facet, { match: "is", values: [] });
  }
  if (isScopeFacet(facet)) return withChoice(filter, facet, { match: "is", values: [value] });
  return withChoice(filter, facet, {
    match,
    values: [...values.filter(other => other !== NO_LABEL), value],
  });
}

/** The filter without one facet. */
export function withoutFacet(filter: SessionListFilter, facet: FilterFacet): SessionListFilter {
  const facets = { ...filter.facets };
  delete facets[facet];
  return { ...filter, facets };
}

/** Changes a facet between "is" and "is not". It keeps the values. */
export function matchFilter(
  filter: SessionListFilter,
  facet: FilterFacet,
  match: FacetMatch
): SessionListFilter {
  const values = facetChoice(filter, facet).values;
  return withChoice(filter, facet, {
    match,
    values: match === "is" ? values : values.filter(value => value !== NO_LABEL),
  });
}

export function toggleUnlabeled(filter: SessionListFilter): SessionListFilter {
  if (filter.unlabeled) return { ...filter, unlabeled: false };
  const facets = { ...filter.facets };
  for (const facet of Object.keys(facets)) if (isLabelFacet(facet)) delete facets[facet];
  return { ...filter, facets, unlabeled: true };
}

export const toggleAutomation = (filter: SessionListFilter): SessionListFilter => ({
  ...filter,
  automation: !filter.automation,
});

/** The computers that the filter keeps. A computer that left the account is not a filter. */
export function filteredComputers(
  computers: readonly ComputerSessions[],
  filter: SessionListFilter
): readonly ComputerSessions[] {
  const chosen = new Set(facetChoice(filter, "computer").values);
  if (chosen.size === 0) return computers;
  return computers.filter(({ computer }) => chosen.has(computer.computer.id));
}

/**
 * The kind of a session, by the rules of the computer. A continuation can show under a parent, and
 * it is still a session of its own.
 */
function kindOf(session: SessionSummary): SessionKind {
  const { lineage, instance_summary: instance } = session;
  if (lineage?.spawn_role === "subagent") return "subagent";
  if (instance) return "always_on";
  return hierarchyParentId(session) === null ? "root" : "child";
}

export const modelValue = (provider: string, model: string) => `${provider}/${model}`;

/** Only the first slash separates the provider from the model. */
export function parseModelValue(value: string) {
  const split = value.indexOf("/");
  if (split < 1 || split === value.length - 1) return null;
  return { provider: value.slice(0, split), model: value.slice(split + 1) };
}

/** Every model of a provider. */
export const anyModel = (provider: string) => modelValue(provider, "*");

/** What the session runs, as the model filter names it. */
export function modelOf(session: SessionSummary): { provider: string; model: string } | null {
  const { current } = sessionRuntimeProjection(session.runtime);
  const provider = current?.provider || session.provider;
  return provider ? { provider, model: current?.model?.trim() ?? "" } : null;
}

/** The values that a session has for a facet. */
function valuesOf({ session, labels, ref }: ListedSession, facet: FilterFacet): string[] {
  switch (facet) {
    case "computer":
      return [ref.computerId];
    case "profile":
      return [profileOf(session)];
    case "type":
      return [kindOf(session)];
    case "agent":
      return [session.agent_name];
    case "model": {
      const runs = modelOf(session);
      return runs ? [anyModel(runs.provider), modelValue(runs.provider, runs.model)] : [];
    }
    case "project":
      return [projectKey(session) ?? ""];
    default: {
      const group = facet.slice(UNGROUPED.length) || null;
      const own = labels.filter(label => label.group === group).map(label => label.key);
      return own.length > 0 ? own : [NO_LABEL];
    }
  }
}

/** A text for a search, without accents and capital letters: "revisao" finds "Revisão". */
export const normalized = (text: string) =>
  text
    .normalize("NFD")
    .replace(/\p{Diacritic}/gu, "")
    .toLowerCase();

const words = (search: string) => normalized(search).split(/\s+/).filter(Boolean);

/** The text of the session itself. */
function ownText({ session }: ListedSession, locale: Locale): string {
  const { agent_name, provider, branch, pull_request } = session;
  return normalized(
    [
      sessionTitle(session, locale),
      agent_name,
      provider && providerName(provider),
      branch,
      pull_request && `#${pull_request.number}`,
    ]
      .filter(Boolean)
      .join("\n")
  );
}

/** The project, the computer, and the labels. Every session of a thread has the same ones. */
const threadText = ({ session, computerName, labels }: ListedSession, locale: Locale) =>
  normalized(
    [projectName(session, locale), computerName, ...labels.map(label => label.name)]
      .filter(Boolean)
      .join("\n")
  );

/** Null keeps every session. The scope facets are not here: the computers already apply them. */
export function sessionMatcher(
  filter: SessionListFilter,
  search: string,
  locale: Locale
): SessionMatch | null {
  const terms = words(search);
  const facets = usedFacets(filter)
    .filter(([facet]) => !isScopeFacet(facet))
    .map(([facet, { match, values }]) => ({ facet, match, values: new Set(values) }));
  if (facets.length + terms.length === 0 && !filter.unlabeled) return null;
  const keeps = (row: ListedSession) => {
    if (filter.unlabeled && row.labels.length > 0) return false;
    return facets.every(({ facet, match, values }) => {
      const has = valuesOf(row, facet).some(value => values.has(value));
      return has === (match === "is");
    });
  };
  const has = (text: string) => (term: string) => text.includes(term);
  return {
    keeps,
    finds: row => {
      if (!keeps(row)) return false;
      if (terms.length === 0) return true;
      return terms.every(has(`${ownText(row, locale)}\n${threadText(row, locale)}`));
    },
    names: row => {
      if (terms.length === 0) return false;
      // A word that the whole thread has does not open it.
      const own = ownText(row, locale);
      return terms.some(has(own)) && terms.every(has(`${own}\n${threadText(row, locale)}`));
    },
  };
}
