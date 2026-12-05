import { toast } from "@compozy/ui";
import { use, useState } from "react";

import { AgentIdentityScopeContext, useAgents } from "@/systems/agent";

import type { ContinueSessionRequest } from "../adapters/session-derive-api";
import {
  SESSION_COMPOSER_SWITCH_ATTACHMENTS_REFUSED,
  SESSION_COMPOSER_SWITCH_FAILED,
  sessionComposerSwitchAgents,
  sessionComposerSwitchTarget,
} from "../lib/session-composer-agent-switch";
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

interface ArmedSwitch {
  sessionId: string;
  agentName: string;
  /** One key per armed switch, kept across failures like the Continue dialog's. */
  idempotencyKey: string;
}

function newIdempotencyKey(): string {
  return `web-composer-switch-${globalThis.crypto.randomUUID()}`;
}

/**
 * The composer's agent picker. Choosing another agent arms a switch: the next send continues this
 * session with that agent and the typed message as its first message (`POST …/continue`), and the
 * new session opens in this window. This session stays unchanged, as with "Continue with another
 * agent…". Choosing this session's agent again disarms the switch.
 *
 * Each armed switch keeps one idempotency key across failures, as the dialog does: a retry after a
 * lost response replays, and a retry after a failure that followed the commit completes that same
 * session instead of creating a second one. Arming again takes a new key.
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
  const [chosen, setChosen] = useState<ArmedSwitch | null>(null);
  const mutation = useSessionContinue();
  const abort = useSessionDeriveAbort();

  const target = offered ? sessionComposerSwitchTarget(chosen, session) : null;
  const agents = offered ? sessionComposerSwitchAgents(catalog.data ?? [], session.agent_name) : [];

  const submit = async ({
    text,
    attachmentCount,
  }: {
    text: string;
    attachmentCount: number;
  }): Promise<boolean> => {
    const agentName = target;
    const message = text.trim();
    if (!agentName || !chosen || message === "") return false;
    if (attachmentCount > 0) {
      toast.error(SESSION_COMPOSER_SWITCH_ATTACHMENTS_REFUSED);
      return false;
    }
    const request: ContinueSessionRequest = {
      agent_name: agentName,
      message,
      idempotency_key: chosen.idempotencyKey,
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
      setChosen(null);
      openInThisWindow(child);
      return true;
    } catch (error) {
      const failure = error instanceof Error ? sessionDeriveFailureText(error) : "";
      if (failure !== null) toast.error(failure || SESSION_COMPOSER_SWITCH_FAILED);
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
      // Picking the armed agent again keeps its key.
      setChosen(previous =>
        previous?.sessionId === session.id && previous.agentName === agentName
          ? previous
          : { sessionId: session.id, agentName, idempotencyKey: newIdempotencyKey() }
      );
    },
    /** Composer submit interceptor: claims every non-empty send while a switch is armed. */
    submitInterceptor: {
      claims: (text: string) => target !== null && text.trim() !== "",
      submit,
    },
  };
}

export type SessionComposerAgentSwitch = ReturnType<typeof useSessionComposerAgentSwitch>;
