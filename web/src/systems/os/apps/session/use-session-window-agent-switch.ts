import type { SessionComposerSubmitInterceptor } from "@/components/assistant-ui/session-composer";
import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import {
  type SessionPayload,
  sessionComposerAgentSwitchOffered,
  useSessionComposerAgentSwitch,
} from "@/systems/session";

/**
 * The window composer's agent switch and its one submit interceptor. `/side` keeps first claim, so
 * a side question never starts a new session; otherwise an armed switch takes the send.
 */
export function useSessionWindowAgentSwitch({
  session,
  workspaceId,
  computerId,
  alwaysOnMain,
  sideChatInterceptor,
  openInThisWindow,
}: {
  session: SessionPayload;
  workspaceId: string;
  computerId: ComputerId;
  /** Null until the always-on instances read settles. */
  alwaysOnMain: boolean | null;
  sideChatInterceptor: SessionComposerSubmitInterceptor;
  openInThisWindow: (child: SessionPayload) => void;
}) {
  const agentSwitch = useSessionComposerAgentSwitch({
    session,
    workspaceId,
    offered: sessionComposerAgentSwitchOffered(session, {
      remote: isRemoteComputerId(computerId),
      alwaysOnMain,
    }),
    openInThisWindow,
  });
  const switchInterceptor = agentSwitch.submitInterceptor;
  const submitInterceptor: SessionComposerSubmitInterceptor = {
    claims: text => sideChatInterceptor.claims(text) || switchInterceptor.claims(),
    submit: submission =>
      sideChatInterceptor.claims(submission.text)
        ? sideChatInterceptor.submit(submission)
        : switchInterceptor.submit(submission),
  };
  return { agentSwitch, submitInterceptor };
}
