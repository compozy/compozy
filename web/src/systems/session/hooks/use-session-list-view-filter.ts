import { useActiveWorkspace } from "@/systems/workspace";

import type { SessionListFilterState } from "../lib/session-list-filter";
import {
  useSessionListAgentOptions,
  type SessionListAgentOption,
} from "./use-session-list-filter-sources";

/** The Filter of one session list view: what its facets offer, its stored choice and its writer. */
export interface SessionListViewFilter {
  agents: readonly SessionListAgentOption[];
  /** The projects the Project facet offers; `null` hides the facet. */
  projects: readonly { id: string; name: string }[] | null;
  filters: SessionListFilterState;
  onChange: (filters: SessionListFilterState) => void;
}

export function useSessionListViewFilter(view: {
  allProjects?: boolean;
  computerId?: string;
  workspaces?: ReadonlyArray<{ id: string; name: string }>;
  listFilters: SessionListFilterState;
  setListFilters: (filters: SessionListFilterState) => void;
}): SessionListViewFilter {
  const { registeredWorkspaces } = useActiveWorkspace();
  const agents = useSessionListAgentOptions();
  // Project names this computer's projects, so only a local list that spans them offers it.
  const projects =
    view.allProjects === true && view.computerId === undefined
      ? (view.workspaces ?? registeredWorkspaces)
      : null;
  return { agents, projects, filters: view.listFilters, onChange: view.setListFilters };
}
