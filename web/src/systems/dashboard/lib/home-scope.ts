import {
  breadthQuery,
  loopBreadthTarget,
  workspaceSelectorOrAll,
  type DataScope,
  type LoopBreadthTarget,
} from "@/systems/workspace";

export type HomeSummaryWorkspaceScope = { all_workspaces: true } | { workspace_id: string[] };

export interface HomeScope {
  /** The data scope Home reads; the label and every query derive from it. */
  dataScope: DataScope;
  /**
   * Workspace selector for per-scope reads (sessions, activity): a project id,
   * `@user` for User, or empty for All projects, whose omission already reads
   * every project.
   */
  workspaceParam: string;
  /** Loop list breadth: aggregate route under All projects, or one workspace path (`@user` for User). */
  loopTarget: LoopBreadthTarget;
  /** Summary route breadth (`/api/loop-executions/summary`, `/api/sessions/finished-summary`). */
  summaryScope: HomeSummaryWorkspaceScope;
  /**
   * Overview breadth. Its omission reads only User's scope, so All projects
   * asks for the aggregate explicitly.
   */
  overview: { allWorkspaces: true } | { workspace: string };
}

/**
 * Maps the menubar destination onto dashboard query params. User reads
 * `@user`, never the aggregate. Returns `null` until the destination is known.
 */
export function homeScopeForActiveWorkspace(dataScope: DataScope | null): HomeScope | null {
  if (!dataScope) {
    return null;
  }
  const selector = workspaceSelectorOrAll(dataScope);
  return {
    dataScope,
    workspaceParam: selector ?? "",
    loopTarget: loopBreadthTarget(breadthQuery(dataScope)),
    summaryScope: selector === null ? { all_workspaces: true } : { workspace_id: [selector] },
    overview: selector === null ? { allWorkspaces: true } : { workspace: selector },
  };
}
