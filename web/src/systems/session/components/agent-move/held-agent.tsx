/**
 * An agent that a move holds and that has no main session: its first copy on this computer, or a
 * paused agent that leaves. No window can show it, so the list of agents shows its move.
 */
import { useLocale } from "@compozy/i18n/react";
import { MonitorUp } from "@compozy/ui/icons";
import { useQuery } from "@tanstack/react-query";
import { useState } from "react";

import { Button } from "@compozy/ui";

import { normalizeComputerId, type ComputerId } from "@/lib/computer-scope";
import { agentMoveOptions, type AgentInstancePayload } from "@/systems/agent";

import {
  useAgentMoveOpenThere,
  type AgentPausedThere,
} from "../../hooks/use-agent-move-open-there";
import {
  agentHeldRow,
  agentMoveActionLabel,
  agentMoveRow,
  agentMoveSubjectName,
  type AgentMoveAction,
  type AgentMoveRowView,
} from "../../lib/agent-move-copy";
import type { SessionListTarget } from "../../types";
import { AgentMoveDialog, AgentRestoreDialog } from "./agent-move-dialogs";
import { AgentMoveReasonView } from "./agent-move-restore-view";
import { AgentPausedDialog } from "./agent-paused-dialog";

export interface HeldAgentProps {
  instance: AgentInstancePayload;
  computerId?: ComputerId;
  /** Shows a session in the window of the list. */
  onOpenSession: (session: SessionListTarget) => void;
}

/** What the record of the move says, or the pause reason when nobody can read the record. */
function useHeldAgentRow({
  instance,
  computerId,
}: Pick<HeldAgentProps, "instance" | "computerId">) {
  const locale = useLocale();
  const { data: move, isLoading } = useQuery(agentMoveOptions(instance.move_id ?? "", computerId));
  const agent = agentMoveSubjectName(instance);
  const held = agentHeldRow(instance, locale);
  const row: AgentMoveRowView = (move ? agentMoveRow(move, agent, locale) : null) ?? {
    ...held,
    title: agent,
    line: held.title,
  };
  return { move: move ?? null, row, reading: isLoading };
}

/** The line of the agent in the list, with the one thing that the person can do about its move. */
export function HeldAgentRow({ readOnly, ...props }: HeldAgentProps & { readOnly: boolean }) {
  const { instance, computerId } = props;
  const locale = useLocale();
  const { row } = useHeldAgentRow({ instance, computerId });
  const [open, setOpen] = useState(false);
  return (
    <>
      <div className="flex min-w-0 flex-1 flex-col" data-place={row.place}>
        <span className="text-small-body font-medium text-fg">{row.title}</span>
        {row.line ? <span className="text-eyebrow text-subtle">{row.line}</span> : null}
      </div>
      {row.action ? (
        <Button
          data-testid={`held-agent-action-${instance.id}`}
          disabled={readOnly}
          onClick={() => setOpen(true)}
          size="xs"
          type="button"
          variant="secondary"
        >
          {/* The dialog of the move asks the other computer again, so the list only shows it. */}
          {agentMoveActionLabel(row.action === "retry" ? "show" : row.action, locale)}
        </Button>
      ) : null}
      {open ? <HeldAgentDialog {...props} onClose={() => setOpen(false)} /> : null}
    </>
  );
}

/** The dialog of the move, from the list or from the face of the agent. */
export function HeldAgentDialog({
  instance,
  computerId,
  onOpenSession,
  onClose,
}: HeldAgentProps & { onClose: () => void }) {
  const locale = useLocale();
  const { move, row, reading } = useHeldAgentRow({ instance, computerId });
  const [paused, setPaused] = useState<AgentPausedThere | null>(null);
  // The phase can change while a dialog works, so the first action keeps its dialog on screen.
  const [shown, setShown] = useState<AgentMoveAction | null>(null);
  const agent = agentMoveSubjectName(instance);
  const there = useAgentMoveOpenThere({
    instanceId: instance.id,
    agent,
    openInThisWindow: onOpenSession,
    onPaused: setPaused,
    onOpened: onClose,
  });
  if (shown === null && row.action) setShown(row.action);
  if (paused) {
    return (
      <AgentPausedDialog
        agent={agent}
        onClose={onClose}
        openInThisWindow={onOpenSession}
        there={paused}
      />
    );
  }
  const props = {
    instance,
    computerId: normalizeComputerId(computerId),
    onClose,
    onOpenThere: there.open,
  };
  switch (shown) {
    case "restore":
      return <AgentRestoreDialog {...props} />;
    case "show":
    case "retry":
      return (
        <AgentMoveDialog
          {...props}
          openSession={id =>
            onOpenSession({
              id,
              agent_name: instance.agent_name,
              workspace_id: instance.workspace_id,
              ...(computerId ? { computerId } : {}),
            })
          }
        />
      );
    default: {
      if (reading) return null;
      const owner = {
        id: move?.owner_computer_id ?? "",
        name: move?.owner_computer_name ?? "",
      };
      return (
        <AgentMoveReasonView
          action={
            shown === "open" && owner.id ? (
              <Button disabled={there.pending} onClick={() => there.open(owner)} type="button">
                {agentMoveActionLabel("open", locale)}
              </Button>
            ) : null
          }
          body={row.line}
          icon={MonitorUp}
          onClose={onClose}
          title={row.title}
        />
      );
    }
  }
}
