import type { ReactNode } from "react";

import { isRemoteComputerId } from "@/lib/computer-scope";
import {
  SessionDeriveHost,
  sessionDeriveWorkspaceId,
  useSessionDeriveHost,
} from "@/systems/session";

import { useAttentionJump } from "../hooks/use-attention-jump";

export interface OsSessionsDeriveHostProps {
  /** Workspace used when a source row does not name its own. */
  workspaceId: string | null;
  /** The child landed in its window; the list surface may step aside. */
  onLanded?: () => void;
  /** Receives whether the dialog is open, so an enclosing modal can hold dismissal. */
  children: (state: { deriveOpen: boolean }) => ReactNode;
}

/**
 * Continue and Fork for session lists that live outside any session window (the
 * sessions modal, agent detail). Continue replaces an open source window.
 * Fork opens in its own window.
 */
export function OsSessionsDeriveHost({
  workspaceId,
  onLanded,
  children,
}: OsSessionsDeriveHostProps) {
  const jump = useAttentionJump();
  const host = useSessionDeriveHost({ workspaceId: workspaceId ?? "" });
  return (
    <SessionDeriveHost
      host={host}
      openReplacement={(child, source) => {
        onLanded?.();
        jump({
          sessionId: child.id,
          agentName: child.agent_name,
          workspaceId: sessionDeriveWorkspaceId(child, host.workspaceId),
          computerId: child.computerId,
          replaceSessionId: source.id,
        });
      }}
      openInNewWindow={child => {
        onLanded?.();
        const remote = isRemoteComputerId(child.computerId);
        jump({
          sessionId: child.id,
          agentName: child.agent_name,
          workspaceId: sessionDeriveWorkspaceId(child, host.workspaceId),
          ...(remote ? { computerId: child.computerId } : {}),
          placement: "split",
        });
      }}
    >
      {children({ deriveOpen: host.open })}
    </SessionDeriveHost>
  );
}
