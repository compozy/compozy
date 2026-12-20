import * as m from "@compozy/i18n/messages/shell_apps";
import { useLocale } from "@compozy/i18n/react";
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
  alwaysOnMainReadFailed = false,
  sideChatInterceptor,
  openInThisWindow,
}: {
  session: SessionPayload;
  workspaceId: string;
  computerId: ComputerId;
  /** Null until the always-on instances read settles. */
  alwaysOnMain: boolean | null;
  alwaysOnMainReadFailed?: boolean;
  sideChatInterceptor: SessionComposerSubmitInterceptor;
  openInThisWindow: (child: SessionPayload) => void;
}) {
  const locale = useLocale();
  const eligible = sessionComposerAgentSwitchOffered(session, { alwaysOnMain: false });
  const remote = isRemoteComputerId(computerId);
  const agentSwitch = useSessionComposerAgentSwitch({
    session,
    workspaceId,
    computerId,
    offered: eligible && alwaysOnMain === false,
    availabilityError:
      remote && eligible && alwaysOnMain === null && alwaysOnMainReadFailed
        ? m.shell_apps_could_not_check_always_on_agents_on_this({}, { locale })
        : null,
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
