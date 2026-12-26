import { useCurrentWindowLiveDataEnabled } from "../../../hooks/use-window-live-data-enabled";
import * as m from "@compozy/i18n/messages/shell_apps";
import { useLocale } from "@compozy/i18n/react";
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

/** A remote computer's daemon proves the bridged device, so its panels need no client attachment. */
const REMOTE_PANEL_ATTACHMENT = { current: null };

function readPanelAttachment(state: OsDesktopRuntimeStore | null | undefined) {
  const workspace = state?.client?.workspaceId;
  const token = state?.clientAttachmentToken;
  return workspace && token ? { workspace, token } : null;
}

/**
 * One session window's extension panels (ADR-011): the head toggles, the `session.panel.toggle`
 * targets and the open panel's content. Panels need a session in a project. A remote computer's
 * panels go through the controller bridge, and the remote daemon binds them to this device instead
 * of a client attachment. The panel routes and the asset URLs name the session's owner profile:
 * the asset route has no session, so without it the daemon reads the default profile.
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
  const locale = useLocale();
  const liveEnabled = useCurrentWindowLiveDataEnabled();
  const shell = use(OsShellContext);
  const desktopProfile = use(DeskProfileContext);
  const remote = isRemoteComputerId(computerId);
  // A remote session's profile lives on its own computer; the local desktop profile does not gate it.
  const differentProfile =
    !remote &&
    desktopProfile !== null &&
    !!session.profile_name &&
    desktopProfile !== session.profile_name;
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
    computerId: remote ? computerId : undefined,
    enabled: workspaceId !== "",
    liveEnabled,
    attachment: remote
      ? REMOTE_PANEL_ATTACHMENT
      : {
          current: differentProfile ? null : attachment,
          unavailableMessage: differentProfile
            ? session.profile_name
              ? m.shell_apps_switch_to_the_profile_to_open_this_panel(
                  { profile_name: session.profile_name },
                  { locale }
                )
              : m.shell_apps_switch_to_the_sessions_profile_to_open_this({}, { locale })
            : undefined,
          readCurrent: getCurrentAttachment,
          recover: recoverAttachment,
        },
    shortcut: shortcut ?? undefined,
  });
}
