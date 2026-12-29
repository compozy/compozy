import { useLocale } from "@compozy/i18n/react";
import { useQuery } from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";
import { AgentIdentityMark } from "@/systems/agent";
import {
  getSessionDisplayTitle,
  sessionOwnerOptions,
  sessionScopedDetailOptions,
} from "@/systems/session";
import { useSessionPeerComputer } from "@/systems/session/hooks/use-session-peer-computer";
import {
  terminalOpenedByLabel,
  terminalRemoteOwner,
  type TerminalInfo,
  type TerminalOwnerSession,
} from "@/systems/terminal";

import { useAttentionJump } from "../../../hooks/use-attention-jump";

/**
 * The session whose agent opened this terminal, for the window's head.
 *
 * A terminal that a person opened has no owner to name. A session that cannot be read any more
 * leaves the head as it was, because the terminal still works without it. An agent on another
 * computer is always named, because the terminal keeps that record.
 */
export function useTerminalOwnerSession(
  terminal: TerminalInfo | undefined,
  computerId: ComputerId
): TerminalOwnerSession | undefined {
  const remote = useTerminalRemoteOwnerSession(terminal, computerId);
  const local = useTerminalLocalOwnerSession(terminal, computerId);
  return remote ?? local;
}

/** "Opened by {agent} on {computer}", with a way to that session when this app has the computer. */
function useTerminalRemoteOwnerSession(
  terminal: TerminalInfo | undefined,
  computerId: ComputerId
): TerminalOwnerSession | undefined {
  const locale = useLocale();
  const jump = useAttentionJump();
  const remote = terminal ? terminalRemoteOwner(terminal) : undefined;
  const sessionId = remote?.session_id?.trim() ?? "";
  const peer = useSessionPeerComputer(
    { computerId: remote?.computer_id, computerName: remote?.computer_name },
    computerId
  );
  // No peer with an address means that the session is on the computer of this window.
  const ownerComputerId = peer ? peer.id : remote?.computer_id?.trim() ? computerId : null;
  const session = useQuery({
    ...sessionOwnerOptions(sessionId, ownerComputerId ?? computerId),
    enabled: sessionId !== "" && ownerComputerId !== null,
  });
  if (!remote) return undefined;
  const agentName = remote.agent_name?.trim() ?? "";
  const workspaceId = session.data?.workspace_id ?? "";
  return {
    title: remote.title?.trim() || sessionId || agentName,
    openedBy: terminalOpenedByLabel(remote, locale),
    ...(agentName && ownerComputerId !== null
      ? {
          mark: (
            <AgentIdentityMark
              agentScope={{ computerId: ownerComputerId, workspace: workspaceId || null }}
              aria-hidden="true"
              name={agentName}
              quietIdle
              size={16}
            />
          ),
        }
      : {}),
    ...(session.isSuccess && ownerComputerId !== null
      ? {
          onOpen: () =>
            jump({
              sessionId,
              workspaceId,
              computerId: ownerComputerId,
              ...(agentName ? { agentName } : {}),
            }),
        }
      : {}),
  };
}

function useTerminalLocalOwnerSession(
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
