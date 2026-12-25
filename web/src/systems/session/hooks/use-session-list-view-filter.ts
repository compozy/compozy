import type { SessionLabelFilterSource } from "../components/session-list/session-list-filter-fields";
import type { SessionListFilterState } from "../lib/session-list-filter";
import type { SessionLabelViewState } from "../lib/session-labels-types";
import type { SessionLabelSourcesModel } from "./use-session-label-sources";
import {
  useSessionListAgentOptions,
  type SessionListAgentOption,
} from "./use-session-list-filter-sources";

/** The Filter of one session list view: what its facets offer, its stored choice and its writer. */
export interface SessionListViewFilter {
  agents: readonly SessionListAgentOption[];
  /** The projects the Project facet offers; `null` hides the facet. */
  projects: readonly { id: string; name: string }[] | null;
  labels: SessionLabelFilterSource | null;
  filters: SessionListFilterState;
  onChange: (filters: SessionListFilterState) => void;
}

export function useSessionListViewFilter(view: {
  allProjects?: boolean;
  computerId?: string;
  workspaces?: ReadonlyArray<{ id: string; name: string }>;
  listFilters: SessionListFilterState;
  setListFilters: (filters: SessionListFilterState) => void;
  labelView?: SessionLabelViewState;
  setLabelView?: (next: SessionLabelViewState) => void;
  clearLabelFilters?: () => void;
  labelSources?: SessionLabelSourcesModel;
}): SessionListViewFilter {
  const agents = useSessionListAgentOptions();
  // Project names this computer's projects, so only a local list that spans them offers it. The
  // view already holds the catalog it read: the Filter adds no read of its own.
  const projects =
    view.allProjects === true && view.computerId === undefined ? (view.workspaces ?? null) : null;
  const labels: SessionLabelFilterSource | null =
    view.labelView && view.setLabelView && view.clearLabelFilters && view.labelSources
      ? {
          view: view.labelView,
          facets: view.labelSources.facets,
          multiSource: view.labelSources.sources.length > 1,
          allUnsupported: view.labelSources.allUnsupported,
          onChange: view.setLabelView,
          onClear: view.clearLabelFilters,
        }
      : null;
  return { agents, projects, labels, filters: view.listFilters, onChange: view.setListFilters };
}
