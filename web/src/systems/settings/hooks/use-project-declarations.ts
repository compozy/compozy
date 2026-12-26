import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { useActiveWorkspace } from "@/systems/workspace";
import { useProfileReadScope } from "@/systems/profiles";
import { changeProjectApproval, type ProjectDeclaration } from "../adapters/project-declarations";
import { projectDeclarationOptions } from "../lib/query-options";
import { settingsKeys } from "../lib/query-keys";

export function useProjectDeclarations() {
  const computerId = useCurrentComputerId();
  const { activeWorkspaceId: workspaceId, activeWorkspace } = useActiveWorkspace();
  const { destination: profile } = useProfileReadScope();
  const query = useQuery(projectDeclarationOptions(computerId, workspaceId, profile));
  return {
    computerId,
    workspaceId,
    profile,
    project: activeWorkspace?.name ?? workspaceId,
    data: query.data?.declarations,
    isLoading: query.isLoading,
    error: query.error,
    retry: query.refetch,
  };
}

export function useProjectApprovals() {
  const source = useProjectDeclarations();
  const { computerId, workspaceId, profile } = source;
  const cache = useQueryClient();
  const mutation = useMutation({
    mutationFn: changeProjectApproval,
    onSettled: (_result, _error, change) => {
      const keys = settingsKeys.forComputer(change.computerId);
      return Promise.all([
        cache.invalidateQueries({
          queryKey: keys.projectDeclarations(change.workspaceId, change.profile),
        }),
        cache.invalidateQueries({ queryKey: keys.hooksRoot() }),
      ]);
    },
  });
  const request = mutation.variables;
  const current =
    request?.workspaceId === workspaceId &&
    request?.profile === profile &&
    request?.computerId === computerId;
  return {
    ...source,
    pending: current && mutation.isPending,
    failure: current ? mutation.error : null,
    change: (declaration: ProjectDeclaration) => {
      if (workspaceId) mutation.mutate({ computerId, workspaceId, profile, declaration });
    },
  };
}
