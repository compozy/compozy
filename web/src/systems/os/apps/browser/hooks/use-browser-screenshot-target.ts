import { useMutation, useQueryClient } from "@tanstack/react-query";
import { shallowEqual } from "@xstate/store";

import { normalizeComputerId } from "@/lib/computer-scope";
import { notifyUser } from "@/lib/user-feedback";
import { browserApi, browserKeys, type BrowserScope, type BrowserTab } from "@/systems/browser";
import { attachToSessionComposer, pageImageTarget } from "@/systems/session";
import { USER_SCOPE_SELECTOR } from "@/systems/workspace";

import { useAttentionJump } from "../../../hooks/use-attention-jump";
import { useDesktop } from "../../../hooks/use-desktop";
import { useOsShell } from "../../../hooks/use-os-shell";
import { matchSessionInstance } from "../../../lib/app-catalog";
import type { OsDesktopRuntimeStore, OsWindow } from "../../../lib/os-types";
import { sessionWindowRouteComputer } from "../../../lib/session-window-identity";

interface ScreenshotRequest {
  tab: BrowserTab;
  sessionId: string;
}

type DesktopWindows = Pick<OsDesktopRuntimeStore, "windows" | "client">;

/** The session windows in the desktop tab of a Browser window, the last used one first. */
function sessionWindowsBeside(
  { windows, client }: DesktopWindows,
  windowId: string,
  computerId: string
): Array<{ window: OsWindow; sessionId: string }> {
  const tabId = windows[windowId]?.tabId;
  if (!tabId) return [];
  const ordered = new Set([...(client?.focusOrder ?? []), ...Object.keys(windows)]);
  return [...ordered].flatMap(id => {
    const window = windows[id];
    if (window?.app !== "session" || window.tabId !== tabId) return [];
    if (sessionWindowRouteComputer(window.route) !== computerId) return [];
    const sessionId = matchSessionInstance(window.route.pathname);
    return sessionId ? [{ window, sessionId }] : [];
  });
}

/** The composer tile and the agent read this name, so it says which page the image shows. */
function imageName({ title, url }: BrowserTab, type: string): string {
  const name = (title.trim() || url.replace(/^https?:\/\//, ""))
    .replace(/[\\/:*?"<>|\s]+/g, " ")
    .trim()
    .slice(0, 80);
  return `${name || "page"}.${type === "image/jpeg" ? "jpg" : "png"}`;
}

/**
 * "Add screenshot to conversation" of one Browser window: for a page, the action that attaches its
 * image and address to a composer, or undefined when no composer can receive it.
 */
export function useBrowserScreenshotTarget(
  windowId: string,
  scope: BrowserScope,
  readOnly: boolean
): (tab: BrowserTab) => (() => void) | undefined {
  const client = useQueryClient();
  const { coordinator, manager } = useOsShell();
  const jump = useAttentionJump();
  const computerId = normalizeComputerId(scope.computerId);
  const beside = useDesktop(
    state => sessionWindowsBeside(state, windowId, computerId).map(item => item.sessionId),
    shallowEqual
  );
  const owner = (tab: BrowserTab) => ({
    ...scope,
    workspaceId: tab.workspace_id || scope.workspaceId,
  });
  const { mutate, isPending } = useMutation({
    mutationFn: async ({ tab }: ScreenshotRequest) => {
      const { artifact_id } = await browserApi.screenshot(owner(tab), tab.tab_id);
      return browserApi.artifact(owner(tab), artifact_id);
    },
    onSuccess: (image, { tab, sessionId }) => {
      const type = image.type || "image/png";
      attachToSessionComposer(sessionId, computerId, {
        file: new File([image], imageName(tab, type), { type }),
        text: tab.url,
      });
      const neighbor = sessionWindowsBeside(manager.getState(), windowId, computerId).find(
        item => item.sessionId === sessionId
      );
      const { workspaceId } = owner(tab);
      if (neighbor) void coordinator.userActivateWindow(neighbor.window.id);
      else
        jump({
          sessionId,
          computerId,
          workspaceId: workspaceId === USER_SCOPE_SELECTOR ? "" : workspaceId,
          placement: "split",
        });
      void client.invalidateQueries({ queryKey: browserKeys.journal(owner(tab), {}) });
      void client.invalidateQueries({ queryKey: browserKeys.facets(owner(tab)) });
    },
    onError: error => notifyUser({ message: error.message, tone: "error" }),
  });
  return tab => {
    if (readOnly) return undefined;
    const sessionId = pageImageTarget(
      {
        homeSessionId: tab.home_session_id || null,
        ephemeral: tab.browser_profile === "incognito",
        vaultTainted: tab.vault_tainted,
      },
      beside
    );
    if (!sessionId) return undefined;
    return () => {
      if (!isPending) mutate({ tab, sessionId });
    };
  };
}
