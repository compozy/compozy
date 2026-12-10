import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import type { SessionPayload } from "@/systems/session";
import { useSessionPanelsHost } from "@/systems/session-panels";

import { useClientAttachmentToken, useShortcutActionLabel } from "./use-shortcut-action-label";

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
  const attachmentToken = useClientAttachmentToken();
  const shortcut = useShortcutActionLabel("session.panel.toggle");
  return useSessionPanelsHost({
    workspaceId,
    sessionId: session.id,
    profile: session.profile_name || undefined,
    enabled: workspaceId !== "" && !isRemoteComputerId(computerId),
    attachmentToken,
    shortcut: shortcut ?? undefined,
  });
}
