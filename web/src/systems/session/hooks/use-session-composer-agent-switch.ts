import { useQueryClient } from "@tanstack/react-query";
import { useSelector, useStore } from "@xstate/store-react";
import { toast } from "@compozy/ui";
import { use } from "react";

import { AgentIdentityScopeContext, useAgents } from "@/systems/agent";

import {
  SessionDeriveCommittedError,
  type ContinueSessionRequest,
} from "../adapters/session-derive-api";
import { sessionDetailOptions } from "../lib/query-options";
import {
  SESSION_COMPOSER_SWITCH_ATTACHMENTS_REFUSED,
  SESSION_COMPOSER_SWITCH_COMMITTED,
  SESSION_COMPOSER_SWITCH_FAILED,
  SESSION_COMPOSER_SWITCH_OPEN_CHILD,
  SESSION_COMPOSER_SWITCH_OPEN_CHILD_FAILED,
  sessionComposerSwitchAgents,
  sessionComposerSwitchTarget,
} from "../lib/session-composer-agent-switch";
import { discardSessionTerminalQuote } from "../lib/session-terminal-quote";
import { composeSessionPromptWithTerminalQuote } from "../lib/session-terminal-quote-prompt";
import { sessionComposerAgentSwitchLogic } from "../stores/session-composer-agent-switch-store";
import type { SessionPayload } from "../types";
import {
  sessionDeriveFailureText,
  useSessionContinue,
  useSessionDeriveAbort,
} from "./use-session-derive";

export interface UseSessionComposerAgentSwitchInput {
  session: SessionPayload;
  workspaceId: string;
  /** False where the composer cannot switch: the hook then lists nothing and claims nothing. */
  offered: boolean;
  /** The host's in-place landing: the new session replaces this one in the window. */
  openInThisWindow: (child: SessionPayload) => void;
}

function newIdempotencyKey(): string {
  return `web-composer-switch-${globalThis.crypto.randomUUID()}`;
}

/**
 * The composer's agent picker. Choosing another agent arms a switch: the next send continues this
 * session with that agent (`POST …/continue`), and the new session opens in this window. The
 * message is the typed text with any staged terminal quote. This session stays unchanged, as with
 * "Continue with another agent…". Choosing this session's agent again disarms the switch.
 *
 * Each armed switch keeps one idempotency key across failures, as the dialog does: a retry after a
 * lost response replays, and a retry after a failure that followed the commit completes that same
 * session instead of creating a second one. Arming again takes a new key. A refusal after the
 * commit keeps the created session reachable from the refusal toast, as the dialog keeps it
 * reachable from its own footer.
 */
export function useSessionComposerAgentSwitch({
  session,
  workspaceId,
  offered,
  openInThisWindow,
}: UseSessionComposerAgentSwitchInput) {
  const owner = use(AgentIdentityScopeContext);
  const catalog = useAgents(workspaceId, {
    enabled: offered,
    profile: owner.profile ?? undefined,
  });
  const store = useStore(sessionComposerAgentSwitchLogic);
  const armed = useSelector(store, snapshot => snapshot.context.armed);
  const queryClient = useQueryClient();
  const mutation = useSessionContinue();
  const abort = useSessionDeriveAbort();

  const target = offered ? sessionComposerSwitchTarget(armed, session) : null;
  const agents = offered ? sessionComposerSwitchAgents(catalog.data ?? [], session.agent_name) : [];

  const land = (child: SessionPayload) => {
    store.trigger.switchLanded();
    openInThisWindow(child);
  };

  const openCommittedChild = async (childSessionId: string) => {
    try {
      land(await queryClient.fetchQuery(sessionDetailOptions(workspaceId, childSessionId)));
    } catch (error) {
      toast.error(
        error instanceof Error && error.message
          ? error.message
          : SESSION_COMPOSER_SWITCH_OPEN_CHILD_FAILED
      );
    }
  };

  const refuse = (error: unknown, committedChildId: string | null) => {
    let childSessionId = committedChildId;
    if (error instanceof SessionDeriveCommittedError) {
      store.trigger.childCommitted({ childSessionId: error.childSessionId });
      childSessionId ??= error.childSessionId;
    }
    const failure = error instanceof Error ? sessionDeriveFailureText(error) : "";
    if (failure === null) return;
    const message = failure || SESSION_COMPOSER_SWITCH_FAILED;
    if (!childSessionId) {
      toast.error(message);
      return;
    }
    const childId = childSessionId;
    toast.error(message, {
      description: SESSION_COMPOSER_SWITCH_COMMITTED,
      action: {
        label: SESSION_COMPOSER_SWITCH_OPEN_CHILD,
        onClick: () => void openCommittedChild(childId),
      },
    });
  };

  const submit = async ({
    text,
    attachmentCount,
  }: {
    text: string;
    attachmentCount: number;
  }): Promise<boolean> => {
    if (!target || !armed) return false;
    if (attachmentCount > 0) {
      toast.error(SESSION_COMPOSER_SWITCH_ATTACHMENTS_REFUSED);
      return false;
    }
    const message = composeSessionPromptWithTerminalQuote(session.id, text.trim()).trim();
    if (message === "") return false;
    const request: ContinueSessionRequest = {
      agent_name: target,
      message,
      idempotency_key: armed.idempotencyKey,
    };
    try {
      const result = await mutation.mutateAsync({
        workspaceId,
        sourceId: session.id,
        request,
        signal: abort.next(),
      });
      const child = result.session;
      if (result.derived.child_deleted || !child) {
        toast.error(SESSION_COMPOSER_SWITCH_FAILED);
        return false;
      }
      discardSessionTerminalQuote(session.id);
      land(child);
      return true;
    } catch (error) {
      refuse(error, armed.committedChildId);
      return false;
    }
  };

  return {
    offered,
    agents,
    agentsLoading: catalog.isLoading,
    agentsError: catalog.error ? catalog.error.message : null,
    /** The picker's value: the armed agent, else this session's own. */
    agentName: target ?? session.agent_name,
    /** The agent the next send continues with; null sends to this session. */
    target,
    isSwitching: mutation.isPending,
    selectAgent: (agentName: string | null) => {
      if (!agentName) return;
      store.trigger.agentChosen({
        sessionId: session.id,
        agentName,
        idempotencyKey: newIdempotencyKey(),
      });
    },
    /**
     * Composer submit interceptor: while a switch is armed it claims every send, so files and a
     * staged terminal quote never reach this session behind the operator's back.
     */
    submitInterceptor: {
      claims: () => target !== null,
      submit,
    },
  };
}

export type SessionComposerAgentSwitch = ReturnType<typeof useSessionComposerAgentSwitch>;
