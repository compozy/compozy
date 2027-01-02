import * as m from "@compozy/i18n/messages/agent_moves";
import { useLocale } from "@compozy/i18n/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useEffectEvent, useState } from "react";

import { toast } from "@compozy/ui";

import type { ComputerId } from "@/lib/computer-scope";
import {
  agentInstanceMoving,
  agentInstanceOptions,
  agentMoveOptions,
  agentMoveSettled,
  invalidateAgentMove,
  type AgentInstancePayload,
  type AgentMove,
} from "@/systems/agent";

import {
  agentHeldRow,
  agentMovedAwayRow,
  agentMoveFailure,
  agentMoveNotice,
  agentMoveRow,
  type AgentMoveNotice,
  type AgentMoveRowView,
} from "../lib/agent-move-copy";
import type { SessionPayload } from "../types";
import { agentMoveDialogStore } from "./use-agent-move-dialog-store";

export interface AgentMoveState {
  /** The agent of the session, also when it is archived here because it moved away. */
  instance: AgentInstancePayload | null;
  /** This copy starts no work, also while its record still loads. */
  held: boolean;
  /** The move that holds the agent, or the last one that this window followed. */
  move: AgentMove | null;
  /** The row that takes the place of the composer, or null when the agent works here. */
  row: AgentMoveRowView | null;
  /** The badge and the sentence of the panel; null together with `row`. */
  notice: AgentMoveNotice | null;
}

export interface AgentMoveStateInput {
  /** The session names its agent and its profile, also when the agent is archived. */
  session: Pick<SessionPayload, "instance_id" | "profile_name">;
  /** The live agent of the session; null when the list has none. */
  instance: AgentInstancePayload | null;
  /** The list of live agents answered, so a null `instance` means an archived agent. */
  listKnown: boolean;
  computerId: ComputerId;
  /** Another session took the place of this one, so the move is not its subject. */
  superseded: boolean;
}

function rowOf(
  instance: AgentInstancePayload,
  move: AgentMove | null,
  locale: Parameters<typeof agentMoveRow>[2]
): AgentMoveRowView | null {
  const agent = instance.label || instance.agent_name;
  if (move) return agentMoveRow(move, agent, locale);
  if (instance.moved_to_computer_id) {
    return agentMovedAwayRow(agent, instance.moved_to_computer_name ?? "", locale);
  }
  return agentHeldRow(instance, locale);
}

/** Where the agent of a session is, from the daemon. Every window of the session reads the same. */
export function useAgentMoveState({
  session,
  instance,
  listKnown,
  computerId,
  superseded,
}: AgentMoveStateInput): AgentMoveState {
  const locale = useLocale();
  const instanceId = session.instance_id ?? "";
  const archived = !superseded && instance === null && listKnown && instanceId !== "";
  const detail = useQuery(agentInstanceOptions(instanceId, computerId, archived));
  const gone =
    archived && detail.data ? { ...detail.data, profile_name: session.profile_name } : null;
  const known = instance ?? gone;
  const held = known !== null && !superseded && agentInstanceMoving(known);
  // A move that fails gives the agent back at once. This window keeps the record that it followed,
  // so it can say why.
  const [followed, setFollowed] = useState("");
  const current = held ? (known.move_id ?? "") : "";
  if (current !== "" && current !== followed) setFollowed(current);
  const record = useQuery(agentMoveOptions(current || followed, computerId));
  const move = record.data ?? null;
  const row = held && !record.isLoading ? rowOf(known, move, locale) : null;
  const agent = known ? known.label || known.agent_name : "";
  useAgentMoveEnd(move, computerId, known?.id ?? "");
  return {
    instance: known,
    held,
    move,
    row,
    notice: row ? agentMoveNotice(row, agent, locale) : null,
  };
}

/** The end of a move rereads the agent. A failure with no open dialog also says so. */
function useAgentMoveEnd(move: AgentMove | null, computerId: ComputerId, instanceId: string) {
  const locale = useLocale();
  const queryClient = useQueryClient();
  const settled = agentMoveSettled(move ?? undefined);
  const [running, setRunning] = useState("");
  const moveId = move?.move_id ?? "";
  if (moveId !== "" && !settled && running !== moveId) setRunning(moveId);
  const ended = settled && running !== "" && running === moveId;
  const onEnd = useEffectEvent(() => {
    void invalidateAgentMove(queryClient, computerId);
    const shown = agentMoveDialogStore.getSnapshot().context.target?.instanceId === instanceId;
    if (move?.phase !== "failed" || shown) return;
    toast.error(m.agent_moves_failed_to({ target: move.target.computer_name }, { locale }), {
      id: `agent-move:${move.move_id}`,
      description: agentMoveFailure(move, locale),
    });
  });
  useEffect(() => {
    if (ended) onEnd();
  }, [ended]);
}
