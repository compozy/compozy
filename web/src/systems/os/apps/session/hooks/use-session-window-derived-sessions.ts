import { useAgentCommandInterceptor, type SessionPayload } from "@/systems/session";

import { useSessionWindowDerive } from "../use-session-window-derive";
import { useSessionWindowSideChat } from "../use-session-window-side-chat";

/**
 * The sessions a window derives from its own: Continue/Fork and the origin link (`derive`), and
 * the side chats beside it (`sideChat`).
 */
export function useSessionWindowDerivedSessions({
  windowId,
  session,
  workspaceId,
  agentName,
}: {
  windowId: string;
  session: SessionPayload;
  workspaceId: string;
  agentName: string;
}) {
  const derive = useSessionWindowDerive({ session, workspaceId });
  const sideChat = useSessionWindowSideChat({ windowId, session, workspaceId });
  const agentCommand = useAgentCommandInterceptor({
    workspaceId,
    sessionId: session.id,
    agentName,
    computerId: session.computerId,
  });
  const submitInterceptor = {
    claims: (text: string) => agentCommand.claims(text) || sideChat.submitInterceptor.claims(text),
    submit: (input: Parameters<typeof agentCommand.submit>[0]) =>
      agentCommand.claims(input.text)
        ? agentCommand.submit(input)
        : sideChat.submitInterceptor.submit(input),
  };
  return { derive, sideChat, submitInterceptor };
}
