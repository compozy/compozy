import { useLocale } from "@compozy/i18n/react";
import { useQuery } from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";
import { AgentIdentityMark } from "@/systems/agent";
import { getSessionDisplayTitle, sessionScopedDetailOptions } from "@/systems/session";
import type { TerminalInfo, TerminalOwnerSession } from "@/systems/terminal";

import { useAttentionJump } from "../../../hooks/use-attention-jump";

/**
 * The session whose agent opened this terminal, for the window's head.
 *
 * A terminal that a person opened has no owner to name. A session that cannot be read any more
 * leaves the head as it was, because the terminal still works without it.
 */
export function useTerminalOwnerSession(
  terminal: TerminalInfo | undefined,
  computerId: ComputerId
): TerminalOwnerSession | undefined {
  const locale = useLocale();
  const jump = useAttentionJump();
  const sessionId =
    terminal?.owner?.opened_by === "agent" ? (terminal.owner.session_id ?? "").trim() : "";
  const profile = terminal?.profile_name ?? "";
  const detail = useQuery(
    sessionScopedDetailOptions(
      sessionId,
      { profile },
      { computerId, liveTail: false, enabled: sessionId !== "" && profile !== "" }
    )
  );
  const session = detail.data;
  if (!terminal || sessionId === "" || !session) return undefined;
  const workspaceId = session.workspace_id ?? "";
  return {
    title: getSessionDisplayTitle(session, undefined, locale),
    mark: (
      <AgentIdentityMark
        agentScope={{ computerId, workspace: workspaceId || null, profile }}
        aria-hidden="true"
        name={session.agent_name}
        quietIdle
        size={16}
      />
    ),
    onOpen: () => jump({ sessionId, workspaceId, computerId, agentName: session.agent_name }),
  };
}
