import { ALL_PROJECTS_ID } from "@/data/session-summary";
import type { FacetMatch, SessionKind, SessionListQuery } from "@/data/sessions";

import { labelKey } from "./session-label-groups";
import {
  NO_LABEL,
  UNGROUPED,
  chosenProfile,
  facetChoice,
  filteredComputers,
  isLabelFacet,
  narrows,
  usedFacets,
  type FacetChoice,
  type FilterFacet,
  type SessionListFilter,
} from "./session-list-filter";
import type { ComputerSessions } from "./session-list-model";
import type { ThreadOrder } from "./session-order";
import type { SearchRead } from "./session-search-store";
import { projectKey } from "./session-sections";
import { labelGroupIdOn, listOrderOn } from "./session-view";

/** The IDs that one computer has for the chosen project names. */
function projectIds({ projects = [], sessions }: ComputerSessions, names: readonly string[]) {
  const chosen = new Set(names);
  const ids = new Set(projects.filter(({ name }) => chosen.has(name)).map(({ id }) => id));
  for (const session of sessions) {
    if (chosen.has(projectKey(session) ?? "")) ids.add(session.workspace_id);
  }
  if (chosen.has(ALL_PROJECTS_ID)) ids.add(ALL_PROJECTS_ID);
  return [...ids].sort();
}

/** The IDs that one computer has for the chosen labels of a group. */
function labelIds(
  { labelCatalog, sessions }: ComputerSessions,
  groupId: string | null,
  keys: readonly string[]
) {
  const chosen = new Set(keys);
  const groups = new Set(labelCatalog?.groups.map(({ id }) => id));
  const labels = [
    ...(labelCatalog?.labels ?? []),
    ...sessions.flatMap(session => session.session_labels ?? []),
  ];
  const own = labels.filter(label => {
    // A group that the catalog does not have is no group, as on the rows.
    const group = label.group_id && groups.has(label.group_id) ? label.group_id : null;
    return group === groupId && chosen.has(labelKey(label));
  });
  return [...new Set(own.map(({ id }) => id))].sort();
}

interface LabelQuery {
  labelIds: string[];
  excludedLabelIds: string[];
  withoutLabelGroupIds: string[];
}

/** Adds one label facet to the query. False when no session of the computer can match it. */
function addLabels(
  query: LabelQuery,
  entry: ComputerSessions,
  facet: FilterFacet,
  { match, values }: FacetChoice
): boolean {
  const key = facet.slice(UNGROUPED.length);
  const groupId = key ? labelGroupIdOn(entry.labelCatalog, key) : null;
  if (values.includes(NO_LABEL)) {
    if (groupId) query.withoutLabelGroupIds.push(groupId);
    return true;
  }
  const ids = groupId === undefined ? [] : labelIds(entry, groupId, values);
  if (match === "is_not") {
    query.excludedLabelIds.push(...ids);
    return true;
  }
  query.labelIds.push(...ids);
  return ids.length > 0;
}

const orNone = (ids: string[]) => (ids.length > 0 ? ids : undefined);

const facetQuery = <Value extends string>(match: FacetMatch, values: readonly Value[]) =>
  values.length > 0 ? { match, values } : undefined;

/** What the computer must look for. Null when it has no such project or label. */
function queryOn(
  entry: ComputerSessions,
  filter: SessionListFilter,
  text: string
): SessionListQuery | null {
  const labels: LabelQuery = { labelIds: [], excludedLabelIds: [], withoutLabelGroupIds: [] };
  // Each profile has its own labels, so the computer refuses them in a read of every profile. The
  // phone then filters the answers by itself.
  const asksLabels = chosenProfile(filter) !== null;
  for (const [facet, choice] of usedFacets(filter)) {
    if (asksLabels && isLabelFacet(facet) && !addLabels(labels, entry, facet, choice)) return null;
  }
  const project = facetChoice(filter, "project");
  const ids = projectIds(entry, project.values);
  if (project.values.length > 0 && project.match === "is" && ids.length === 0) return null;
  const type = facetChoice(filter, "type");
  const agent = facetChoice(filter, "agent");
  const model = facetChoice(filter, "model");
  return {
    text: text || undefined,
    projects: facetQuery(project.match, ids),
    kinds: facetQuery(type.match, type.values as readonly SessionKind[]),
    agents: facetQuery(agent.match, agent.values),
    models: facetQuery(model.match, model.values),
    labelIds: orNone(labels.labelIds),
    excludedLabelIds: orNone(labels.excludedLabelIds),
    withoutLabelGroupIds: orNone(labels.withoutLabelGroupIds),
    unlabeled: (asksLabels && filter.unlabeled) || undefined,
    automation: filter.automation || undefined,
  };
}

/**
 * The read that finds more matches on each computer that answers. The phone holds only the first
 * pages, without subagents and automation runs. A computer that does not know a chosen project or
 * label gets no read.
 */
export function searchReads(
  computers: readonly ComputerSessions[],
  filter: SessionListFilter,
  search: string,
  order: ThreadOrder
): SearchRead[] {
  const text = search.trim();
  if (!text && !filter.automation && !narrows(filter)) return [];
  const profile = chosenProfile(filter);
  // These reads also find sessions that the list itself leaves out.
  const wider = text !== "" || filter.automation || facetChoice(filter, "type").values.length > 0;
  return filteredComputers(computers, filter).flatMap(entry => {
    if (!entry.live || (entry.nextCursor === null && !wider)) return [];
    const query = queryOn(entry, filter, text);
    if (!query) return [];
    const { id } = entry.computer.computer;
    const listOrder = listOrderOn(entry.labelCatalog, order, profile);
    return [{ computerId: id, profile, order: listOrder, query }];
  });
}
