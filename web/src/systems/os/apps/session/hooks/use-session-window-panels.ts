import { use, useCallback } from "react";

import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import type { SessionPayload } from "@/systems/session";
import { useSessionPanelsHost, type AcquirePanelAttachment } from "@/systems/session-panels";
import { USER_DESKTOP_WORKSPACE_ID, USER_SCOPE_SELECTOR } from "@/systems/workspace";

import {
  registerWindowManagerClient,
  unregisterWindowManagerClient,
} from "../../../adapters/window-manager-api";
import { OsShellContext } from "../../../contexts/os-shell-context";
import { randomWindowManagerId } from "../../../runtime/window-manager-runtime-helpers";
import { useShortcutActionLabel } from "./use-shortcut-action-label";

async function registerPanelAttachment(workspaceId: string, profile: string) {
  // A separate client id keeps this registration from rotating the desktop's token.
  const clientId = randomWindowManagerId("panel");
  let released = false;
  const release = () => {
    if (released) return;
    released = true;
    window.removeEventListener("pagehide", onPageHide);
    void unregisterWindowManagerClient(workspaceId, profile, clientId).catch(() => undefined);
  };
  const onPageHide = (event: PageTransitionEvent) => {
    if (!event.persisted) release();
  };
  try {
    // Let registration settle even if the panel unmounts. Its caller can then retire it.
    const client = await registerWindowManagerClient(workspaceId, profile, clientId);
    if (client.workspaceId !== workspaceId || client.clientId !== clientId) {
      throw new Error("CompozyOS registered a different window-manager client.");
    }
    window.addEventListener("pagehide", onPageHide);
    return { token: client.attachmentToken, release };
  } catch (error) {
    release();
    throw error;
  }
}

/**
 * One session window's extension panels (ADR-011): the head toggles, the `session.panel.toggle`
 * targets and the open panel's content. Panels need a local session in a project; a remote
 * computer's session shows none. The panel routes and the asset URLs name the session's owner
 * profile: the asset route has no session, so without it the daemon reads the default profile.
 */
export function useSessionWindowPanels({
  session,
  workspaceId,
  computerId,
}: {
  session: SessionPayload;
  workspaceId: string;
  computerId: ComputerId;
}) {
  const shell = use(OsShellContext);
  const acquireAttachment = useCallback<AcquirePanelAttachment>(
    ({ workspaceId, profile }, fresh) => {
      if (!profile) throw new Error("The session's profile is unavailable.");
      const partition =
        workspaceId === USER_SCOPE_SELECTOR ? USER_DESKTOP_WORKSPACE_ID : workspaceId;
      const token = fresh ? null : shell?.attachmentTokenFor?.(partition, profile);
      return token ? Promise.resolve({ token }) : registerPanelAttachment(partition, profile);
    },
    [shell]
  );
  const shortcut = useShortcutActionLabel("session.panel.toggle");
  return useSessionPanelsHost({
    workspaceId,
    sessionId: session.id,
    profile: session.profile_name || undefined,
    enabled: workspaceId !== "" && !isRemoteComputerId(computerId),
    acquireAttachment,
    shortcut: shortcut ?? undefined,
  });
}
