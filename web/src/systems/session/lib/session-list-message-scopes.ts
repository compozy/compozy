import { LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";
import type { ProfileScopeParams } from "@/systems/profiles";
import type { DataScope } from "@/systems/workspace";

import type { ComputerSessionsSource } from "../hooks/use-computer-sessions-sources";
import type { SessionListViewModel } from "../hooks/session-list-view-types";
import type { SessionListFilters } from "../types";
import { sessionCatalogScopedFilters } from "./session-catalog-scope";
import {
  translateLabelFiltersForTarget,
  type LabelSourcesLookup,
} from "./session-labels-target-query";
import type { SessionLabelViewState } from "./session-labels-types";
import { hasActiveLabelFilters } from "./session-labels-view-state";
import { computerProfileCatalogs } from "./session-list-multi-profile-merge";
import { sessionListShelfListsAlone, type SessionListShelf } from "./session-list-shelf";
import { buildTogetherComputerFilters } from "./session-list-together";

interface LabelFilterRead {
  labelView: SessionLabelViewState | undefined;
  labelSources: LabelSourcesLookup | undefined;
}

/**
 * The population of the list in the terms of the message search. The list leaves out a shelf that
 * it does not name, and the search includes it, so both shelves are explicit here. The page size
 * of the list stays out: the search has its own.
 */
function messagePopulation(filters: SessionListFilters): SessionListFilters {
  const { limit: _limit, ...population } = filters;
  return {
    ...population,
    archive: filters.archive ?? "exclude",
    later: filters.later ?? "exclude",
  };
}

/**
 * Adds the label filter. The id of a label belongs to one profile of one computer, so each label
 * catalog has its own entry. A catalog that is not here yet, or that has none of the labels, gives
 * no entry: a search never gets wider than the list.
 */
function withLabelFilters(
  filters: SessionListFilters,
  computerId: ComputerId,
  { labelView, labelSources }: LabelFilterRead
): SessionListFilters[] {
  if (labelView === undefined || !hasActiveLabelFilters(labelView)) return [filters];
  const filterOnly = { ...labelView, groupBy: null, columnGroup: null, sortGroup: null };
  return computerProfileCatalogs(labelSources, computerId).flatMap(({ profileId }) => {
    if (filters.profile && filters.profile !== profileId) return [];
    const read = translateLabelFiltersForTarget({
      baseFilters: filters,
      computerId,
      profileId,
      labelView: filterOnly,
      labelSources,
      mode: "list",
    });
    if (!read.enabled) return [];
    const { all_profiles: _allProfiles, ...oneProfile } = read.filters;
    return [{ ...oneProfile, profile: profileId }];
  });
}

/**
 * What the message search asks this computer for a list. `undefined` when the list does not search
 * messages: it has no text, or its shelf shows one read alone (Pinned, Always-on), without the end of
 * the list where the messages are.
 */
export function localMessageScopes({
  scope,
  lens,
  shelf,
  filters,
  ...labels
}: LabelFilterRead & {
  scope: DataScope | null;
  lens: ProfileScopeParams;
  shelf: SessionListShelf;
  /** The filters that every group of the list shares, with the settled text. */
  filters: SessionListFilters;
}): readonly SessionListFilters[] | undefined {
  if (scope === null || sessionListShelfListsAlone(shelf) || !filters.q?.trim()) return undefined;
  const scoped = sessionCatalogScopedFilters(scope, messagePopulation(filters), lens);
  return withLabelFilters(scoped, LOCAL_COMPUTER_ID, labels);
}

/** What the message search asks each linked computer that the list shows, by computer. */
export function remoteMessageScopes(
  sources: readonly ComputerSessionsSource[],
  scope: DataScope | null,
  view: Pick<SessionListViewModel, "groupFilters" | "labelView" | "labelSources">
): ReadonlyMap<ComputerId, readonly SessionListFilters[]> {
  const scopes = new Map<ComputerId, readonly SessionListFilters[]>();
  for (const source of sources) {
    if (source.isLocal) continue;
    const read = buildTogetherComputerFilters(
      source,
      scope,
      messagePopulation(view.groupFilters),
      // A linked computer reads all of its own profiles.
      { all_profiles: true }
    );
    if (read.emptyRemoteMatch) continue;
    const filters = withLabelFilters(read.filters, source.key, {
      labelView: view.labelView,
      labelSources: view.labelSources,
    });
    if (filters.length > 0) scopes.set(source.key, filters);
  }
  return scopes;
}
