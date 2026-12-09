import type { SessionComposerSubmitInterceptor } from "@/components/assistant-ui/session-composer";
import type { ComputerId } from "@/lib/computer-scope";
import type { SessionPayload } from "@/systems/session";

import { useForkDeadSession } from "../use-fork-dead-session";
import { useSessionWindowAgentSwitch } from "../use-session-window-agent-switch";

/**
 * The sessions that replace this one in the window: the recovery fork of a dead session
 * (`deadSession`), and the Continue with the agent chosen in the composer (`agentSwitch`).
 */
export function useSessionWindowReplacements({
  session,
  sessionId,
  workspaceId,
  computerId,
  alwaysOnMain,
  alwaysOnMainReadFailed,
  sideChatInterceptor,
  openInThisWindow,
}: {
  session: SessionPayload;
  sessionId: string;
  workspaceId: string;
  computerId: ComputerId;
  /** Null until the always-on instances read settles. */
  alwaysOnMain: boolean | null;
  alwaysOnMainReadFailed: boolean;
  sideChatInterceptor: SessionComposerSubmitInterceptor;
  openInThisWindow: (next: SessionPayload) => void;
}) {
  const deadSession = useForkDeadSession(session, sessionId, workspaceId, openInThisWindow);
  const { agentSwitch, submitInterceptor } = useSessionWindowAgentSwitch({
    session,
    workspaceId,
    computerId,
    alwaysOnMain,
    alwaysOnMainReadFailed,
    sideChatInterceptor,
    openInThisWindow,
  });
  return { deadSession, agentSwitch, submitInterceptor };
}
