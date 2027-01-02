import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/computers";

import type { WorkspacePayload } from "@/systems/workspace";

/** The project on the other computer after **Add project**. */
export interface AddedProject {
  path: string;
  /** Null for an older computer, which does not say if it made the clone. */
  created: boolean | null;
  /** Null for an older computer, which does not say what is missing. */
  missing: readonly { state: string; name: string }[] | null;
}

export type AddProjectState =
  | { status: "idle" }
  | { status: "adding" }
  | { status: "failed"; message: string }
  | { status: "added"; project: AddedProject };

export interface ComputerProjectView {
  id: string;
  name: string;
  /** False when the other computer has no address to clone from. */
  hasOrigin: boolean;
  state: AddProjectState;
}

type ProjectIdentity = Pick<WorkspacePayload, "id" | "name" | "repository_key" | "root_missing">;

/** The clone writes files and registers a project, so the other computer needs both permissions. */
const ADD_PROJECT_SCOPES = ["settings:write", "files:write"] as const;

/** True when this device can add a project on the computer now. */
export function canAddProjects(computer: {
  enabled: boolean;
  status: string;
  scopes: readonly string[];
}): boolean {
  const connected = computer.status === "connected" || computer.status === "needs_attention";
  return (
    computer.enabled &&
    connected &&
    ADD_PROJECT_SCOPES.every(scope => computer.scopes.includes(scope))
  );
}

/**
 * The projects of this computer that the other one does not have. Two computers have the same
 * project when its origin is the same. A project stays after an action, with its result or with the
 * failure and another try: a failed action can leave the project there.
 */
export function computerProjectViews(
  local: readonly ProjectIdentity[],
  remote: readonly ProjectIdentity[],
  stateOf: (workspaceId: string) => AddProjectState
): ComputerProjectView[] {
  const present = new Set<string>();
  for (const { repository_key: key } of remote) if (key) present.add(key);
  const views: ComputerProjectView[] = [];
  for (const project of local) {
    if (project.root_missing) continue;
    const state = stateOf(project.id);
    const key = project.repository_key ?? "";
    if (present.has(key) && state.status === "idle") continue;
    views.push({ id: project.id, name: project.name, hasOrigin: key !== "", state });
  }
  return views;
}

/** Where the project is on the other computer. */
export function addedProjectText(project: AddedProject, computer: string, locale: Locale): string {
  const { created, path } = project;
  if (created === null) return m.computers_project_present_at({ computer, path }, { locale });
  return created
    ? m.computers_project_added_at({ path }, { locale })
    : m.computers_project_exists_at({ path }, { locale });
}

/** What the other computer still needs before it can run the project. */
export function missingItemTexts(
  project: AddedProject,
  computer: string,
  locale: Locale
): string[] {
  if (project.missing === null) {
    return [m.computers_project_update_to_check({ computer }, { locale })];
  }
  if (project.missing.length === 0) return [m.computers_project_ready({}, { locale })];
  return project.missing.map(({ state, name }) => {
    switch (state) {
      case "provider_unavailable":
        return m.computers_project_missing_provider({ computer, name }, { locale });
      case "model_unavailable":
        return m.computers_project_missing_model({ computer, name }, { locale });
      case "agent_unavailable":
        return m.computers_project_missing_agent({ computer, name }, { locale });
      default:
        return m.computers_project_missing_item({ computer, name }, { locale });
    }
  });
}
