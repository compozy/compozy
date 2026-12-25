import { useQuery } from "@tanstack/react-query";
import {
  BROWSER_RECOVERY_INTERVAL_MS,
  browserQueries,
  useBrowserCatalogStream,
} from "@/systems/browser";
import { useProfileReadScope } from "@/systems/profiles";
import { focusedWorkspaceSelector, useActiveWorkspace } from "@/systems/workspace";
import { isDesktopShell } from "../lib/desktop-shell-bridge";

/** Every Browser of the workspace in one mark: its tabs, awake or asleep, sign-ins and sound. */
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
  const live = useBrowserCatalogStream(scope, { enabled: active });
  const badges = useQuery({
    ...browserQueries.counts(scope),
    enabled: active,
    refetchInterval: live ? false : BROWSER_RECOVERY_INTERVAL_MS,
  });
  const data = active && !badges.isError ? badges.data : undefined;
  return {
    browser: data?.total ?? 0,
    browserLogins: data?.pending_logins ?? 0,
    // Only the desktop app plays the pages of this computer.
    browserAudible: isDesktopShell() && (data?.audible ?? 0) > 0,
  };
}
