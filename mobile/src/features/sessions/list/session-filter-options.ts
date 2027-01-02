import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_list";

import { modelName } from "@/data/session-runtime";
import { ALL_PROJECTS_ID } from "@/data/session-summary";
import { SESSION_KINDS, type FacetMatch, type SessionKind } from "@/data/sessions";
import type { ComputerSnapshot } from "@/data/types";

import { projectName } from "../session-status";
import {
  sharedLabelGroups,
  ungroupedLabels,
  type SharedLabel,
  type SharedLabelGroup,
} from "./session-label-groups";
import {
  ALL_PROFILES,
  NO_LABEL,
  UNGROUPED,
  anyModel,
  facetChoice,
  isLabelFacet,
  isScopeFacet,
  modelOf,
  modelValue,
  parseModelValue,
  providerName,
  toggleAutomation,
  toggleFilter,
  toggleUnlabeled,
  usedFacets,
  type FilterFacet,
  type LabelFacet,
  type SessionListFilter,
} from "./session-list-filter";
import type { ComputerSessions } from "./session-list-model";
import { DEFAULT_PROFILE } from "./session-profiles";
import { projectKey } from "./session-sections";

export interface FilterOption {
  value: string;
  name: string;
  /** The color of a label. */
  color?: string;
  /** The provider of a model. */
  provider?: string;
}

export interface FilterGroup {
  facet: FilterFacet;
  title: string;
  match: FacetMatch;
  /** A facet with one value at a time has no "is not". */
  negatable: boolean;
  options: FilterOption[];
}

function kindName(kind: SessionKind, locale: Locale): string {
  switch (kind) {
    case "root":
      return m.mobile_list_type_root({}, { locale });
    case "child":
      return m.mobile_list_type_child({}, { locale });
    case "subagent":
      return m.mobile_list_type_subagent({}, { locale });
    case "always_on":
      return m.mobile_list_type_always_on({}, { locale });
  }
}

/** The words for a chosen value whose sessions left the list. */
function absentOption(
  facet: FilterFacet,
  value: string,
  title: string,
  locale: Locale
): FilterOption {
  // The cached list can lack the selected computer. Never show its internal ID.
  if (facet === "computer") return { value, name: title };
  if (value === NO_LABEL) {
    return { value, name: m.mobile_list_no_value({ value: title }, { locale }) };
  }
  if (facet === "project") {
    const name = projectName({ workspace_id: value, workspace_name: value }, locale) ?? value;
    return { value, name };
  }
  if (facet === "profile") return profileOption(value, locale);
  return facet === "model" ? modelOption(value) : { value, name: value };
}

const profileOption = (value: string, locale: Locale): FilterOption => ({
  value,
  name: value === ALL_PROFILES ? m.mobile_list_all_profiles({}, { locale }) : value,
});

/** Every profile with a session, when a computer has more than one. "All profiles" comes last. */
function profileOptions(computers: readonly ComputerSessions[], locale: Locale): FilterOption[] {
  const names = new Set(computers.flatMap(({ profiles = [] }) => profiles));
  names.delete(DEFAULT_PROFILE);
  // With more sessions than the phone can look through, "All profiles" leads to the other names.
  if (names.size === 0 && !computers.some(({ moreProfiles }) => moreProfiles)) return [];
  const others = [...names].sort((left, right) => left.localeCompare(right, locale));
  return [DEFAULT_PROFILE, ...others, ALL_PROFILES].map(value => profileOption(value, locale));
}

function modelOption(value: string): FilterOption {
  const parsed = parseModelValue(value);
  if (!parsed) return { value, name: value };
  const { provider, model } = parsed;
  const name = value === anyModel(provider) ? providerName(provider) : modelName(model);
  return { value, name, provider };
}

const byName = (locale: Locale) => (left: FilterOption, right: FilterOption) =>
  left.name.localeCompare(right.name, locale);

/** The providers by name, and each one with "every model" first. */
function modelOptions(computers: readonly ComputerSessions[], locale: Locale): FilterOption[] {
  const providers = new Map<string, Set<string>>();
  for (const { sessions } of computers) {
    for (const session of sessions) {
      const runs = modelOf(session);
      if (!runs) continue;
      const models = providers.get(runs.provider) ?? new Set();
      providers.set(runs.provider, models);
      if (runs.model) models.add(modelValue(runs.provider, runs.model));
    }
  }
  // Without a second provider or model there is no choice.
  if (providers.size < 2 && ![...providers.values()].some(models => models.size > 1)) return [];
  return [...providers]
    .map(([provider, models]) => ({ every: modelOption(anyModel(provider)), models }))
    .sort((left, right) => byName(locale)(left.every, right.every))
    .flatMap(({ every, models }) => [every, ...[...models].map(modelOption).sort(byName(locale))]);
}

function projectOptions(computers: readonly ComputerSessions[], locale: Locale): FilterOption[] {
  const found = new Map<string, FilterOption>();
  for (const { sessions, projects = [] } of computers) {
    for (const { name } of projects) found.set(name, { value: name, name });
    for (const session of sessions) {
      const value = projectKey(session);
      const name = projectName(session, locale);
      if (value && name) found.set(value, { value, name });
    }
  }
  return [...found.values()].sort(
    (left, right) =>
      Number(right.value === ALL_PROJECTS_ID) - Number(left.value === ALL_PROJECTS_ID) ||
      byName(locale)(left, right)
  );
}

function agentOptions(computers: readonly ComputerSessions[], locale: Locale): FilterOption[] {
  const names = new Set(
    computers.flatMap(({ sessions }) => sessions.map(({ agent_name: name }) => name))
  );
  names.delete("");
  return [...names].map(name => ({ value: name, name })).sort(byName(locale));
}

/** The label groups in use that no catalog has now. The key still has the name of the group. */
function absentLabelGroups(
  known: readonly SharedLabelGroup[],
  filter: SessionListFilter
): SharedLabelGroup[] {
  const keys = new Set(known.map(({ key }) => key));
  return usedFacets(filter).flatMap(([facet]) => {
    if (!isLabelFacet(facet) || facet === UNGROUPED) return [];
    const key = facet.slice(UNGROUPED.length);
    return keys.has(key) ? [] : [{ key, title: key.slice(key.indexOf(":") + 1), labels: [] }];
  });
}

const labelOption = ({ key, name, color }: SharedLabel): FilterOption => ({
  value: key,
  name,
  color,
});

/**
 * The choices of the filter menu, from the loaded sessions and from the lists of each computer. A
 * facet with one choice is absent.
 */
export function filterGroups(
  computers: readonly ComputerSessions[],
  filter: SessionListFilter,
  locale: Locale,
  blockedComputer?: ComputerSnapshot
): FilterGroup[] {
  const group = (
    facet: FilterFacet,
    title: string,
    options: FilterOption[],
    minimum: number
  ): FilterGroup[] => {
    const { match, values } = facetChoice(filter, facet);
    const known = new Set(options.map(({ value }) => value));
    // A chosen value stays in the menu when its last session leaves, so the user can remove it.
    const absent = values
      .filter(value => !known.has(value))
      .map(value => absentOption(facet, value, title, locale));
    const all = [...options, ...absent];
    if (all.length < (values.length > 0 ? 1 : minimum)) return [];
    return [{ facet, title, match, negatable: !isScopeFacet(facet), options: all }];
  };
  const labelGroups = sharedLabelGroups(computers, locale);
  const labels = [...labelGroups, ...absentLabelGroups(labelGroups, filter)].flatMap(
    ({ key, title, labels: own }) => {
      const facet: LabelFacet = `label:${key}`;
      const none = { value: NO_LABEL, name: m.mobile_list_no_value({ value: title }, { locale }) };
      // Without an active label there is nothing to choose, but a chosen value must stay removable.
      const offered = own.length > 0 || facetChoice(filter, facet).values.length > 0;
      return offered ? group(facet, title, [...own.map(labelOption), none], 1) : [];
    }
  );
  const ungrouped = ungroupedLabels(computers).map(labelOption);
  const ungroupedTitle =
    labels.length > 0
      ? m.mobile_list_ungrouped({}, { locale })
      : m.mobile_list_labels({}, { locale });
  const computerOptions = computers.map(({ computer: { computer } }) => ({
    value: computer.id,
    name: computer.name,
  }));
  if (
    blockedComputer &&
    !computerOptions.some(option => option.value === blockedComputer.computer.id)
  ) {
    const { id, name } = blockedComputer.computer;
    computerOptions.push({ value: id, name });
  }
  const kinds = SESSION_KINDS.map(value => ({ value, name: kindName(value, locale) }));
  return [
    ...group("computer", m.mobile_list_computer({}, { locale }), computerOptions, 2),
    ...group(
      "profile",
      m.mobile_list_profile({}, { locale }),
      profileOptions(computers, locale),
      1
    ),
    ...labels,
    ...group(UNGROUPED, ungroupedTitle, ungrouped, 1),
    ...group("type", m.mobile_list_type({}, { locale }), kinds, 1),
    ...group("agent", m.mobile_list_agent({}, { locale }), agentOptions(computers, locale), 2),
    ...group("model", m.mobile_list_model({}, { locale }), modelOptions(computers, locale), 2),
    ...group(
      "project",
      m.mobile_list_project({}, { locale }),
      projectOptions(computers, locale),
      2
    ),
  ];
}

/** One value of the filter in use. */
export interface FilterChip {
  key: string;
  /** The value, with "is not" when the filter drops it. */
  label: string;
  color?: string;
  /** The filter without this value. */
  without: SessionListFilter;
}

export function filterChips(
  groups: readonly FilterGroup[],
  filter: SessionListFilter,
  locale: Locale
): FilterChip[] {
  const chips = groups.flatMap(({ facet, title, match, options }) => {
    const chosen = new Set(facetChoice(filter, facet).values);
    return options
      .filter(({ value }) => chosen.has(value))
      .map(({ value, name, color }): FilterChip => {
        const facetName = facet === UNGROUPED ? m.mobile_list_labels({}, { locale }) : title;
        return {
          key: `${facet}:${value}`,
          label:
            match === "is_not"
              ? m.mobile_list_facet_is_not({ facet: facetName, name }, { locale })
              : name,
          color,
          without: toggleFilter(filter, facet, value),
        };
      });
  });
  if (filter.unlabeled) {
    const label = m.mobile_list_no_labels({}, { locale });
    chips.push({ key: "unlabeled", label, without: toggleUnlabeled(filter) });
  }
  if (filter.automation) {
    const label = m.mobile_list_automation_runs({}, { locale });
    chips.push({ key: "automation", label, without: toggleAutomation(filter) });
  }
  return chips;
}
