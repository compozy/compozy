import { createAtom } from "@xstate/store";
import { useAtom } from "@xstate/store-react";
import { use, useCallback } from "react";

import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import type { SessionPayload } from "@/systems/session";
import { useSessionPanelsHost } from "@/systems/session-panels";

import { DeskProfileContext } from "../../../contexts/desk-profile-context";
import { OsShellContext } from "../../../contexts/os-shell-context";
import type { OsDesktopRuntimeStore } from "../../../lib/os-types";
import { useShortcutActionLabel } from "./use-shortcut-action-label";

const emptyDesktop = createAtom<OsDesktopRuntimeStore | null>(null);

function readPanelAttachment(state: OsDesktopRuntimeStore | null | undefined) {
  const workspace = state?.client?.workspaceId;
  const token = state?.clientAttachmentToken;
  return workspace && token ? { workspace, token } : null;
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
  const desktopProfile = use(DeskProfileContext);
  const differentProfile =
    desktopProfile !== null && !!session.profile_name && desktopProfile !== session.profile_name;
  const attachment = useAtom(
    shell?.projection ?? emptyDesktop,
    readPanelAttachment,
    (left, right) => left?.workspace === right?.workspace && left?.token === right?.token
  );
  const getCurrentAttachment = useCallback(
    () => (differentProfile ? null : readPanelAttachment(shell?.projection.get())),
    [differentProfile, shell]
  );
  const recoverAttachment = useCallback(
    (rejectedToken: string) => {
      if (!differentProfile) shell?.recoverClient?.(rejectedToken);
    },
    [differentProfile, shell]
  );
  const shortcut = useShortcutActionLabel("session.panel.toggle");
  return useSessionPanelsHost({
    workspaceId,
    sessionId: session.id,
    profile: session.profile_name || undefined,
    enabled: workspaceId !== "" && !isRemoteComputerId(computerId),
    attachment: {
      current: differentProfile ? null : attachment,
      unavailableMessage: differentProfile
        ? session.profile_name
          ? `Switch to the ${session.profile_name} profile to open this panel.`
          : "Switch to the session's profile to open this panel."
        : undefined,
      readCurrent: getCurrentAttachment,
      recover: recoverAttachment,
    },
    shortcut: shortcut ?? undefined,
  });
}
