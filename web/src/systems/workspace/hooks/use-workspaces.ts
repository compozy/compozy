import {
  useMutation,
  useQuery,
  useQueryClient,
  type NotifyOnChangeProps,
  type QueryClient,
} from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";
import {
  createWorkspace,
  setWorkspaceArchived,
  deleteWorkspace,
  resolveWorkspace,
  type CreateWorkspaceParams,
  type ResolveWorkspaceParams,
} from "@/systems/workspace/adapters/workspace-api";
import { agentKeys } from "@/systems/agent";
import { automationKeys } from "@/systems/automation";
import { dashboardKeys } from "@/systems/dashboard";
import { terminalKeys } from "@/systems/terminal";
import { loopsKeys } from "@/systems/loops";
import { sessionKeys } from "@/systems/session";
import { workspaceKeys } from "@/systems/workspace/lib/query-keys";
import {
  workspaceDetailOptions,
  workspacesListOptions,
} from "@/systems/workspace/lib/query-options";
import type { WorkspacePayload } from "@/systems/workspace/types";

import { reconcileWorkspaceList } from "../lib/workspace-list-reconciliation";

interface UseWorkspaceOptions {
  enabled?: boolean;
  computerId?: ComputerId;
  profile?: string;
  includeProfileProviders?: boolean;
}

interface UseWorkspacesOptions extends UseWorkspaceOptions {
  /**
   * The result fields whose change re-renders the caller. The catalog polls, so
   * a caller that reads nothing during render must say so: with no read field,
   * every refresh, even an unchanged one, re-renders it.
   */
  notifyOnChangeProps?: NotifyOnChangeProps;
}

/** The registered workspace catalog, polled every 10 s while observed. */
export function useWorkspaces(options: UseWorkspacesOptions = {}) {
  return useQuery({
    ...workspacesListOptions(options.enabled ?? true, false, options.computerId),
    notifyOnChangeProps: options.notifyOnChangeProps,
  });
}

export function useWorkspace(workspaceID: string, options?: UseWorkspaceOptions) {
  return useQuery({
    ...workspaceDetailOptions(
      workspaceID,
      options?.computerId,
      options?.profile,
      options?.includeProfileProviders
    ),
    enabled: options?.enabled ?? Boolean(workspaceID),
  });
}

export function useResolveWorkspace() {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (params: ResolveWorkspaceParams) => resolveWorkspace(params),
    onSuccess: workspace => {
      queryClient.setQueryData<WorkspacePayload[]>(workspaceKeys.list(), current =>
        reconcileWorkspaceList(current, workspace)
      );
      void queryClient.invalidateQueries({ queryKey: workspaceKeys.lists() });
    },
  });
}

export function useCreateWorkspace() {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (params: CreateWorkspaceParams) => createWorkspace(params),
    onSuccess: workspace => {
      queryClient.setQueryData<WorkspacePayload[]>(workspaceKeys.list(), current =>
        reconcileWorkspaceList(current, workspace)
      );
      void queryClient.invalidateQueries({ queryKey: workspaceKeys.lists() });
    },
  });
}

/** Rereads what lists projects or their work. The caller does not wait for the slow catalogs. */
function rereadProjectCatalogs(queryClient: QueryClient) {
  // The Run on picker stores the full local project list directly at the root key.
  void queryClient.invalidateQueries({ queryKey: workspaceKeys.all, exact: true });
  for (const queryKey of [
    workspaceKeys.lists(),
    workspaceKeys.worktreeAggregates(),
    sessionKeys.lists(),
    sessionKeys.attentionSummary(),
    sessionKeys.launchPreview({ all_workspaces: true }),
    [...sessionKeys.searches(), { all_workspaces: true }],
    agentKeys.aggregates(),
    terminalKeys.aggregates(),
    dashboardKeys.overviewRoot(),
    dashboardKeys.summariesRoot(),
    dashboardKeys.attentionNodesRoot(),
    automationKeys.all,
    loopsKeys.all,
  ]) {
    void queryClient.invalidateQueries({ queryKey });
  }
}

export function useDeleteWorkspace() {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (workspaceID: string) => deleteWorkspace(workspaceID),
    onSuccess: (_data, workspaceID) => {
      queryClient.setQueryData<WorkspacePayload[]>(workspaceKeys.list(), current =>
        current?.filter(workspace => workspace.id !== workspaceID)
      );
      queryClient.removeQueries({ queryKey: workspaceKeys.detail(workspaceID) });
      rereadProjectCatalogs(queryClient);
    },
  });
}

export function useArchivedWorkspaces(options: UseWorkspaceOptions = {}) {
  return useQuery(workspacesListOptions(options.enabled ?? true, true, options.computerId));
}

export function useSetWorkspaceArchived() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({ id, archived }: { id: string; archived: boolean }) =>
      setWorkspaceArchived(id, archived),
    onSuccess: workspace => {
      queryClient.setQueryData<WorkspacePayload[]>(workspaceKeys.list(), current =>
        workspace.archived_at
          ? current?.filter(item => item.id !== workspace.id)
          : reconcileWorkspaceList(current, workspace)
      );
      void queryClient.invalidateQueries({ queryKey: workspaceKeys.detail(workspace.id) });
      void queryClient.invalidateQueries({ queryKey: workspaceKeys.worktrees(workspace.id) });
      rereadProjectCatalogs(queryClient);
    },
  });
}
