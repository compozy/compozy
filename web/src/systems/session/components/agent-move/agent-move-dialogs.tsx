import { useNavigate } from "@tanstack/react-router";

import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import { agentInstanceBinding, type AgentInstancePayload } from "@/systems/agent";

import { openAgentMovePanel } from "../../hooks/open-agent-move-panel";
import { useAgentMoveDialog } from "../../hooks/use-agent-move-dialog";
import type { AgentMoveOwner } from "../../hooks/use-agent-move-open-there";
import { useAgentMoveRestore } from "../../hooks/use-agent-move-restore";
import type { AgentMoveBlockerPlace } from "../../lib/agent-move-blockers";
import { agentMoveSubjectName } from "../../lib/agent-move-copy";
import { SessionMoveAccessDialog } from "../session-move-access-dialog";
import { AgentMoveDialogView } from "./agent-move-dialog-view";
import {
  AgentMoveElsewhereView,
  AgentMoveRestoreView,
  AgentMoveUnfinishedView,
} from "./agent-move-restore-view";

interface AgentRestoreDialogProps {
  instance: AgentInstancePayload;
  computerId: ComputerId;
  onClose: () => void;
  /** Shows the agent on the computer that has it. */
  onOpenThere: (owner: AgentMoveOwner) => void;
}

interface AgentMoveDialogProps extends AgentRestoreDialogProps {
  /** Shows a session of the same computer, for a blocker that another session holds. */
  openSession: (sessionId: string) => void;
}

/** The plan, the steps and the result of a move. */
export function AgentMoveDialog({
  instance,
  computerId,
  openSession,
  onClose,
  onOpenThere,
}: AgentMoveDialogProps) {
  const navigate = useNavigate();
  const { entry, ...model } = useAgentMoveDialog(instance, computerId);
  const agent = agentMoveSubjectName(instance);
  const { move } = model;
  const openPlace = (place: AgentMoveBlockerPlace) => {
    onClose();
    switch (place.kind) {
      case "session":
        if (place.sessionId !== instance.main_session_id) openSession(place.sessionId);
        openAgentMovePanel(place);
        return;
      case "loop":
        void navigate({ to: "/loop-runs/$runId", params: { runId: place.runId } });
        return;
      case "schedules":
        void navigate({ to: "/automations" });
        return;
      case "instructions":
        void navigate({
          to: "/agents/$name",
          params: { name: instance.agent_name },
          search: agentInstanceBinding(instance),
        });
    }
  };
  // A move that runs stays on screen, whatever the account says now.
  if (!move && (entry === "upgrade" || entry === "link")) {
    return (
      <SessionMoveAccessDialog
        // The next read of this computer's link changes `entry`, and the plan takes its place.
        onLinked={() => undefined}
        onOpenChange={open => !open && onClose()}
        open
        reason={entry}
        subject="agent"
      />
    );
  }
  return (
    <AgentMoveDialogView
      {...model}
      agent={agent}
      mainSessionId={instance.main_session_id}
      onClose={onClose}
      onOpenBlocker={openPlace}
      onOpenThere={() => {
        if (move) onOpenThere({ id: move.target.computer_id, name: move.target.computer_name });
      }}
      remote={isRemoteComputerId(computerId)}
    />
  );
}

/** **Restore here**, or the reason that refuses it. */
export function AgentRestoreDialog({
  instance,
  computerId,
  onClose,
  onOpenThere,
}: AgentRestoreDialogProps) {
  const agent = agentMoveSubjectName(instance);
  const restore = useAgentMoveRestore({
    moveId: instance.move_id ?? "",
    agent,
    computerId,
    onRestored: onClose,
  });
  const { move, refusal } = restore;
  if (refusal?.kind === "unfinished") {
    return <AgentMoveUnfinishedView agent={agent} onClose={onClose} />;
  }
  if (refusal) {
    const { owner } = refusal;
    return (
      <AgentMoveElsewhereView
        agent={agent}
        onClose={onClose}
        onOpen={owner.id ? () => onOpenThere(owner) : undefined}
        place={owner.name || null}
      />
    );
  }
  if (!move) return null;
  return (
    <AgentMoveRestoreView
      agent={agent}
      error={restore.error}
      move={move}
      onClose={onClose}
      onRestore={restore.onRestore}
      pending={restore.pending}
    />
  );
}
