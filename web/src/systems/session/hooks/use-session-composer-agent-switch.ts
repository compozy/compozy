import { useLocale } from "@compozy/i18n/react";
import { useQueryClient } from "@tanstack/react-query";
import { useSelector, useStore } from "@xstate/store-react";
import { toast } from "@compozy/ui";
import { use } from "react";

import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import { AgentIdentityScopeContext, useAgents } from "@/systems/agent";
import type { TerminalQuote } from "@/systems/terminal";

import {
  SessionDeriveCommittedError,
  type ContinueSessionRequest,
} from "../adapters/session-derive-api";
import { sessionDetailOptions } from "../lib/query-options";
import {
  getSessionComposerSwitchAttachmentsRefused,
  getSessionComposerSwitchCommitted,
  getSessionComposerSwitchFailed,
  getSessionComposerSwitchOpenChild,
  getSessionComposerSwitchOpenChildFailed,
  getSessionComposerSwitchUnavailable,
  sessionComposerSwitchAgents,
  sessionComposerSwitchTarget,
} from "../lib/session-composer-agent-switch";
import {
  discardSessionTerminalQuote,
  peekSessionTerminalQuote,
} from "../lib/session-terminal-quote";
import { composeSessionPromptWithTerminalQuote } from "../lib/session-terminal-quote-prompt";
import { sessionRowKeyFor } from "../lib/session-row-ref";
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
  computerId?: ComputerId;
  /** False where the composer cannot switch: the hook then lists nothing and claims nothing. */
  offered: boolean;
  availabilityError?: string | null;
  /** The host's in-place landing: the new session replaces this one in the window. */
  openInThisWindow: (child: SessionPayload) => void;
}

function newIdempotencyKey(): string {
  return `web-composer-switch-${globalThis.crypto.randomUUID()}`;
}

/**
 * The composer's agent picker. Choosing another agent arms a switch: the next send continues this
 * session with that agent (`POST …/continue`), and the new session opens in this window. The
 * message is the typed text with any staged terminal quote. The source stays in the list if its
 * remote daemon lacks replacement support. Choosing the current agent disarms the switch.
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
  computerId: ownerComputerId,
  offered,
  availabilityError = null,
  openInThisWindow,
}: UseSessionComposerAgentSwitchInput) {
  const locale = useLocale();

  const computerId = ownerComputerId ?? session.computerId;
  const owner = use(AgentIdentityScopeContext);
  const sessionKey = sessionRowKeyFor(session, computerId);
  const remote = isRemoteComputerId(computerId);
  const profile = remote ? session.profile_name : (owner.profile ?? undefined);
  const catalog = useAgents(workspaceId, {
    enabled: offered,
    computerId,
    profile,
  });
  const store = useStore(sessionComposerAgentSwitchLogic);
  const armed = useSelector(store, snapshot => snapshot.context.armed);
  const queryClient = useQueryClient();
  const mutation = useSessionContinue();
  const abort = useSessionDeriveAbort();
  const agentsError = availabilityError ?? catalog.error?.message ?? null;

  // A chosen agent keeps its claim on sends even while the switch is not offered (for example,
  // while a failed instances read leaves the always-on check unknown): those sends are refused,
  // never quietly sent to this session's agent.
  const chosenTarget = sessionComposerSwitchTarget(armed, session);
  const target = offered ? chosenTarget : null;
  const agents = offered ? sessionComposerSwitchAgents(catalog.data ?? [], session.agent_name) : [];

  /**
   * The new session takes this window. The quote that went with the send leaves the composer; a
   * quote staged while the request flew stays.
   */
  const land = (child: SessionPayload, sentQuote: TerminalQuote | null) => {
    store.trigger.switchLanded();
    if (sentQuote && peekSessionTerminalQuote(sessionKey) === sentQuote) {
      discardSessionTerminalQuote(sessionKey);
    }
    openInThisWindow(child);
  };

  const openCommittedChild = async (childSessionId: string, sentQuote: TerminalQuote | null) => {
    try {
      land(
        await queryClient.fetchQuery(sessionDetailOptions(workspaceId, childSessionId, computerId)),
        sentQuote
      );
    } catch (error) {
      toast.error(
        error instanceof Error && error.message
          ? error.message
          : getSessionComposerSwitchOpenChildFailed({}, { locale })
      );
    }
  };

  /** The session an earlier request of this switch created, with the quote that request carried. */
  const committed = armed?.committedChildId
    ? { childSessionId: armed.committedChildId, quote: armed.committedQuote }
    : null;

  /** Shows a refusal; once a request created a session, the toast offers to open it. */
  const report = (
    message: string,
    created: { childSessionId: string; quote: TerminalQuote | null } | null
  ) => {
    if (!created) {
      toast.error(message);
      return;
    }
    const { childSessionId, quote } = created;
    toast.error(message, {
      description: getSessionComposerSwitchCommitted({}, { locale }),
      action: {
        label: getSessionComposerSwitchOpenChild({}, { locale }),
        onClick: () => void openCommittedChild(childSessionId, quote),
      },
    });
  };

  /**
   * Shows a failed request. The first created session stays offered, with the quote its request
   * carried: a quote staged for a later retry never went there.
   */
  const refuse = (error: unknown, sentQuote: TerminalQuote | null) => {
    let created = committed;
    if (error instanceof SessionDeriveCommittedError) {
      const child = { childSessionId: error.childSessionId, quote: sentQuote };
      store.trigger.childCommitted(child);
      created = committed ?? child;
    }
    const failure = error instanceof Error ? sessionDeriveFailureText(error, locale) : "";
    if (failure === null) return;
    report(failure || getSessionComposerSwitchFailed({}, { locale }), created);
  };

  const submit = async ({
    text,
    attachmentCount,
  }: {
    text: string;
    attachmentCount: number;
  }): Promise<boolean> => {
    if (!chosenTarget || !armed) return false;
    if (!target) {
      report(getSessionComposerSwitchUnavailable({}, { locale }), committed);
      return false;
    }
    if (attachmentCount > 0) {
      report(getSessionComposerSwitchAttachmentsRefused({}, { locale }), committed);
      return false;
    }
    const sentQuote = peekSessionTerminalQuote(sessionKey);
    const message = composeSessionPromptWithTerminalQuote(sessionKey, text.trim()).trim();
    if (message === "") return false;
    const request: ContinueSessionRequest = {
      agent_name: target,
      ...(!remote || session.supports_source_replacement === true ? { replace_source: true } : {}),
      message,
      idempotency_key: armed.idempotencyKey,
    };
    const send = async (): Promise<boolean> => {
      const result = await mutation.mutateAsync({
        workspaceId,
        computerId,
        profile: remote ? profile : undefined,
        sourceId: session.id,
        request,
        signal: abort.next(),
      });
      const child = result.session;
      if (result.derived.child_deleted || !child) {
        toast.error(getSessionComposerSwitchFailed({}, { locale }));
        return false;
      }
      // A retry that replays the created session lands with the quote that request carried.
      land(child, child.id === armed.committedChildId ? armed.committedQuote : sentQuote);
      return true;
    };
    try {
      return await send();
    } catch (error) {
      refuse(error, sentQuote);
      return false;
    }
  };

  return {
    offered,
    agents,
    agentsLoading: catalog.isLoading,
    agentsError,
    remoteError: remote && (offered || availabilityError) ? agentsError : null,
    /** The picker's value: the armed agent, else this session's own. */
    agentName: target ?? session.agent_name,
    /** The agent the next send continues with; null sends to this session. */
    target,
    /** A chosen agent the composer can't switch to right now; sends wait until it can, or cancel. */
    held: !offered && chosenTarget !== null,
    isSwitching: mutation.isPending,
    selectAgent: (agentName: string | null) => {
      if (!agentName) return;
      store.trigger.agentChosen({
        sessionId: session.id,
        agentName,
        idempotencyKey: newIdempotencyKey(),
      });
    },
    /** Disarms the switch without the picker, which may no longer list this session's agent. */
    cancelSwitch: () => store.trigger.switchCancelled(),
    /**
     * Composer submit interceptor: while a switch is armed it claims every send, so files and a
     * staged terminal quote never reach this session behind the operator's back.
     */
    submitInterceptor: {
      claims: () => chosenTarget !== null,
      submit,
    },
  };
}

export type SessionComposerAgentSwitch = ReturnType<typeof useSessionComposerAgentSwitch>;
