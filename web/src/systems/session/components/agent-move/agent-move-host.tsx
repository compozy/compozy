import { useSelector } from "@xstate/store-react";
import { useNavigate } from "@tanstack/react-router";

import { isRemoteComputerId, normalizeComputerId, type ComputerId } from "@/lib/computer-scope";
import { agentInstanceBinding, type AgentInstancePayload } from "@/systems/agent";

import { openAgentMovePanel } from "../../hooks/open-agent-move-panel";
import { useAgentMoveDialog } from "../../hooks/use-agent-move-dialog";
import {
  agentMoveDialogStore,
  closeAgentMoveDialog,
  type AgentMoveDialogTarget,
} from "../../hooks/use-agent-move-dialog-store";
import { useAgentMoveOpenThere } from "../../hooks/use-agent-move-open-there";
import { useAgentMoveRestore } from "../../hooks/use-agent-move-restore";
import type { AgentMoveState } from "../../hooks/use-agent-move-state";
import type { AgentMoveBlockerPlace } from "../../lib/agent-move-blockers";
import type { SessionPayload } from "../../types";
import { SessionMoveAccessDialog } from "../session-move-access-dialog";
import { AgentMoveDialogView } from "./agent-move-dialog-view";
import {
  AgentMoveElsewhereView,
  AgentMoveRestoreView,
  AgentMoveUnfinishedView,
} from "./agent-move-restore-view";

interface AgentMoveDialogProps {
  instance: AgentInstancePayload;
  computerId: ComputerId;
  /** Shows a session of the same computer, for a blocker that another session holds. */
  openSession: (sessionId: string) => void;
  /** Shows the main session of the other computer in this window. */
  openInThisWindow?: (session: SessionPayload) => void;
}

export interface AgentMoveHostProps extends Omit<AgentMoveDialogProps, "instance"> {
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
  const props = { ...rest, instance };
  return target.kind === "restore" ? <RestoreDialog {...props} /> : <MoveDialog {...props} />;
}

function nameOf(instance: AgentInstancePayload): string {
  return instance.label || instance.agent_name;
}

function MoveDialog({ instance, computerId, openSession, openInThisWindow }: AgentMoveDialogProps) {
  const navigate = useNavigate();
  const { entry, ...model } = useAgentMoveDialog(instance, computerId);
  const agent = nameOf(instance);
  const there = useAgentMoveOpenThere(instance.id, agent, openInThisWindow);
  const { move } = model;
  const openPlace = (place: AgentMoveBlockerPlace) => {
    closeAgentMoveDialog();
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
        onOpenChange={open => !open && closeAgentMoveDialog()}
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
      onClose={closeAgentMoveDialog}
      onOpenBlocker={openPlace}
      onOpenThere={() => {
        if (!move) return;
        closeAgentMoveDialog();
        there.open({ id: move.target.computer_id, name: move.target.computer_name });
      }}
      remote={isRemoteComputerId(computerId)}
    />
  );
}

function RestoreDialog({ instance, computerId, openInThisWindow }: AgentMoveDialogProps) {
  const agent = nameOf(instance);
  const there = useAgentMoveOpenThere(instance.id, agent, openInThisWindow);
  const restore = useAgentMoveRestore({
    moveId: instance.move_id ?? "",
    agent,
    computerId,
    onRestored: closeAgentMoveDialog,
  });
  const { move, refusal } = restore;
  if (refusal?.kind === "unfinished") {
    return <AgentMoveUnfinishedView agent={agent} onClose={closeAgentMoveDialog} />;
  }
  if (refusal) {
    const { owner } = refusal;
    const open = () => {
      closeAgentMoveDialog();
      there.open(owner);
    };
    return (
      <AgentMoveElsewhereView
        agent={agent}
        onClose={closeAgentMoveDialog}
        onOpen={owner.id ? open : undefined}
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
      onClose={closeAgentMoveDialog}
      onRestore={restore.onRestore}
      pending={restore.pending}
    />
  );
}
