import {
  useSubagentTarget,
  type SessionInspectorProps,
  type SessionPayload,
} from "@/systems/session";

import { useSessionWindowController } from "../use-session-window-controller";
import type { useSessionWindowDerivedSessions } from "./use-session-window-derived-sessions";
import { useSessionWindowPanels } from "./use-session-window-panels";
import { useSessionWindowWorktreeDialogs } from "./use-session-window-worktree-dialogs";

type DerivedSessions = ReturnType<typeof useSessionWindowDerivedSessions>;

/**
 * The page controller of one session window, with the worktree dialogs and the extension panels
 * it drives, and what opens a subagent of its session. The derived sessions (origin and side chats) come in from the caller.
 */
export function useSessionWindowPage({
  windowId,
  sessionId,
  session,
  workspaceId,
  liveDataEnabled,
  derive,
  sideChat,
}: {
  windowId: string;
  sessionId: string;
  session: SessionPayload;
  workspaceId: string;
  liveDataEnabled: boolean;
  derive: DerivedSessions["derive"];
  sideChat: DerivedSessions["sideChat"];
}) {
  const { computerId, onOpenWorktreeContext, onResolveMissingWorktree } =
    useSessionWindowWorktreeDialogs();
  const panels = useSessionWindowPanels({ session, workspaceId, computerId });
  const page = useSessionWindowController({
    windowId,
    sessionId,
    workspaceId,
    session,
    liveDataEnabled,
    onOpenWorktreeContext,
    onResolveMissingWorktree,
    origin: derive.origin,
    onOpenOriginSource: derive.onOpenOriginSource,
    sideChatsControl: sideChat.control,
    panelsControl: panels.panelsControl,
    activePanelIds: panels.activePanelIds,
  });
  const targetOf = useSubagentTarget(computerId);
  const openSubagent: NonNullable<SessionInspectorProps["onOpenSubagent"]> = (
    subagent,
    options
  ) => {
    const target = targetOf(subagent, workspaceId);
    if (target) page.sidebar.openSession(target, options);
  };
  return { computerId, openSubagent, panels, page };
}
