import type { BrowserScope } from "@/systems/browser";
import {
  focusedWorkspaceSelector,
  GLOBAL_DESKTOP_WORKSPACE_ID,
  windowDataScope,
} from "@/systems/workspace";

import type { BrowserHome } from "./browser-window-identity";

/** The tabs a desktop lists: one project, User, or every project on the All projects desktop. */
export function desktopBrowserScope(partition: string | null, profile: string): BrowserScope {
  const scope = windowDataScope(partition, undefined);
  return {
    workspaceId:
      scope?.kind === "all" ? GLOBAL_DESKTOP_WORKSPACE_ID : focusedWorkspaceSelector(scope),
    profile,
  };
}

/** Where the daemon keeps the tabs of one Browser. */
export function browserHomeScope(home: BrowserHome, profile: string): BrowserScope {
  return { workspaceId: home.workspaceId, computerId: home.computerId, profile };
}
