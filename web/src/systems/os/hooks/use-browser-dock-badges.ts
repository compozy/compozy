import { useQuery } from "@tanstack/react-query";
import { browserQueries } from "@/systems/browser";
import { useProfileReadScope } from "@/systems/profiles";
import { focusedWorkspaceSelector, useActiveWorkspace } from "@/systems/workspace";

export function useBrowserDockBadges(enabled: boolean) {
  const { dataScope, pending } = useActiveWorkspace();
  const workspaceId = pending
    ? ""
    : dataScope?.kind === "all"
      ? "global"
      : focusedWorkspaceSelector(dataScope);
  const { destination: profile } = useProfileReadScope();
  const scope = { workspaceId, profile };
  const active = enabled && Boolean(workspaceId);
  const badges = useQuery({ ...browserQueries.counts(scope), enabled: active });
  const data = active && !badges.isError ? badges.data : undefined;
  return { browser: data?.total ?? 0, browserLogins: data?.pending_logins ?? 0 };
}
