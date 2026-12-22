import { useMutation, useQueryClient } from "@tanstack/react-query";
import { shallowEqual } from "@xstate/store";

import { normalizeComputerId } from "@/lib/computer-scope";
import { notifyUser } from "@/lib/user-feedback";
import { browserApi, browserKeys, type BrowserScope, type BrowserTab } from "@/systems/browser";
import {
  attachToSessionComposer,
  pageContentTarget,
  quotePageText,
  type SessionComposerArrival,
} from "@/systems/session";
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

type PageAction<Args extends unknown[]> = (
  tab: BrowserTab
) => ((...args: Args) => void) | undefined;

/**
 * What one Browser window can add to a conversation: the image of a page, or text that the
 * operator selected on it, each with the page address. For a page that no composer can receive,
 * an action is undefined. Nothing is sent: the operator finishes the message.
 */
export function useBrowserConversationActions(
  windowId: string,
  scope: BrowserScope,
  readOnly: boolean
): { addScreenshot: PageAction<[]>; addSelection: PageAction<[text: string]> } {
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
  const target = (tab: BrowserTab) =>
    readOnly
      ? null
      : pageContentTarget(
          {
            homeSessionId: tab.home_session_id || null,
            ephemeral: tab.browser_profile === "incognito",
            vaultTainted: tab.vault_tainted,
          },
          beside
        );
  const add = (tab: BrowserTab, sessionId: string, arrival: SessionComposerArrival) => {
    attachToSessionComposer(sessionId, computerId, arrival);
    const neighbor = sessionWindowsBeside(manager.getState(), windowId, computerId).find(
      item => item.sessionId === sessionId
    );
    if (neighbor) {
      void coordinator.userActivateWindow(neighbor.window.id);
      return;
    }
    const { workspaceId } = owner(tab);
    jump({
      sessionId,
      computerId,
      workspaceId: workspaceId === USER_SCOPE_SELECTOR ? "" : workspaceId,
      placement: "split",
    });
  };
  const { mutate, isPending } = useMutation({
    mutationFn: async ({ tab }: ScreenshotRequest) => {
      const { artifact_id } = await browserApi.screenshot(owner(tab), tab.tab_id);
      return browserApi.artifact(owner(tab), artifact_id);
    },
    onSuccess: (image, { tab, sessionId }) => {
      const type = image.type || "image/png";
      add(tab, sessionId, {
        file: new File([image], imageName(tab, type), { type }),
        text: tab.url,
      });
      void client.invalidateQueries({ queryKey: browserKeys.journal(owner(tab), {}) });
      void client.invalidateQueries({ queryKey: browserKeys.facets(owner(tab)) });
    },
    onError: error => notifyUser({ message: error.message, tone: "error" }),
  });
  return {
    addScreenshot: tab => {
      const sessionId = target(tab);
      if (!sessionId) return undefined;
      return () => {
        if (!isPending) mutate({ tab, sessionId });
      };
    },
    addSelection: tab => {
      const sessionId = target(tab);
      if (!sessionId) return undefined;
      return text => {
        if (text.trim()) add(tab, sessionId, { text: quotePageText(text, tab.url) });
      };
    },
  };
}
