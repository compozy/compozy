import { useSelector } from "@xstate/store-react";

import { normalizeComputerId, type ComputerId } from "@/lib/computer-scope";
import type { AgentInstancePayload } from "@/systems/agent";

import {
  agentMoveDialogStore,
  closeAgentMoveDialog,
  requestAgentPausedDialog,
  type AgentMoveDialogTarget,
} from "../../hooks/use-agent-move-dialog-store";
import { useAgentMoveOpenThere, type AgentMoveOwner } from "../../hooks/use-agent-move-open-there";
import type { AgentMoveState } from "../../hooks/use-agent-move-state";
import { agentMoveSubjectName } from "../../lib/agent-move-copy";
import type { SessionPayload } from "../../types";
import { AgentMoveDialog, AgentRestoreDialog } from "./agent-move-dialogs";
import { LazyAgentPausedDialog } from "./agent-move-on-demand";

interface AgentMoveHostDialogProps {
  target: AgentMoveDialogTarget;
  instance: AgentInstancePayload;
  computerId: ComputerId;
  /** Shows a session of the same computer, for a blocker that another session holds. */
  openSession: (sessionId: string) => void;
  /** Shows the main session of the other computer in this window. */
  openInThisWindow?: (session: SessionPayload) => void;
}

export interface AgentMoveHostProps extends Omit<AgentMoveHostDialogProps, "instance" | "target"> {
  state: AgentMoveState;
  /** Two windows can show one agent: only the focused one shows its dialog. */
  focused: boolean;
}

function isFor(
  target: AgentMoveDialogTarget | null,
  instance: AgentInstancePayload,
  computerId: ComputerId
): target is AgentMoveDialogTarget {
  return (
    target?.instanceId === instance.id && target.computerId === normalizeComputerId(computerId)
  );
}

/** The dialogs of the move of the agent that this window shows. */
export function AgentMoveHost({ state, focused, ...rest }: AgentMoveHostProps) {
  const target = useSelector(agentMoveDialogStore, snapshot => snapshot.context.target);
  const { instance } = state;
  if (!focused || !instance || !isFor(target, instance, rest.computerId)) return null;
  return <AgentMoveHostDialog {...rest} instance={instance} target={target} />;
}

function AgentMoveHostDialog({
  target,
  instance,
  computerId,
  openSession,
  openInThisWindow,
}: AgentMoveHostDialogProps) {
  const there = useAgentMoveOpenThere({
    instanceId: instance.id,
    agent: agentMoveSubjectName(instance),
    openInThisWindow,
    onPaused: paused => requestAgentPausedDialog(instance.id, paused, computerId),
  });
  const props = {
    instance,
    computerId,
    onClose: closeAgentMoveDialog,
    onOpenThere: (owner: AgentMoveOwner) => {
      closeAgentMoveDialog();
      there.open(owner);
    },
  };
  switch (target.kind) {
    case "restore":
      return <AgentRestoreDialog {...props} />;
    case "paused":
      return (
        <LazyAgentPausedDialog
          agent={agentMoveSubjectName(instance)}
          onClose={closeAgentMoveDialog}
          openInThisWindow={openInThisWindow}
          there={target.there}
        />
      );
    case "move":
      return <AgentMoveDialog {...props} openSession={openSession} />;
  }
}
