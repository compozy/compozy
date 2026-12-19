import { use } from "react";
import { toast } from "@compozy/ui";

import { isRemoteComputerId } from "@/lib/computer-scope";
import type { BrowserScope } from "@/systems/browser";
import { OsShellContext, resolveAppForPath } from "@/systems/os";
import { itemBindingSearch } from "@/systems/workspace";

export function useOpenSessionBrowser({ workspaceId, computerId }: BrowserScope) {
  const shell = use(OsShellContext);
  if (!shell || !workspaceId) return null;
  return (tabId?: string) => {
    const pathname = tabId ? `/browser/${encodeURIComponent(tabId)}` : "/browser";
    const target = resolveAppForPath(pathname);
    if (!target || (tabId && target.instanceKey !== tabId)) {
      toast.error("Could not find the Browser tab.");
      return;
    }
    void shell.coordinator
      .userOpen({
        app: target.app.id,
        ...(tabId ? { instanceKey: tabId } : { forceNewInstance: true }),
        placement: "split",
        route: {
          pathname,
          search: {
            ...itemBindingSearch(workspaceId),
            ...(isRemoteComputerId(computerId) ? { computer: computerId } : {}),
          },
        },
      })
      .catch(() => toast.error("Could not open Browser."));
  };
}
