import * as m from "@compozy/i18n/messages/agent_moves";
import type { Locale } from "@compozy/i18n";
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

const WORKS_HERE: Pick<AgentMoveState, "row" | "notice"> = { row: null, notice: null };

function rowOf(
  instance: AgentInstancePayload,
  move: AgentMove | null,
  agent: string,
  locale: Locale
): AgentMoveRowView | null {
  if (move) return agentMoveRow(move, agent, locale);
  if (instance.moved_to_computer_id) {
    return agentMovedAwayRow(agent, instance.moved_to_computer_name ?? "", locale);
  }
  return agentHeldRow(instance, locale);
}

/** The words for an agent that a move holds. A failed move gives the agent back, so it has none. */
function heldCopy(
  instance: AgentInstancePayload,
  move: AgentMove | null,
  locale: Locale
): Pick<AgentMoveState, "row" | "notice"> {
  const agent = instance.label || instance.agent_name;
  const row = rowOf(instance, move, agent, locale);
  return row ? { row, notice: agentMoveNotice(row, agent, locale) } : WORKS_HERE;
}

/** The list of live agents does not have the agent of this session, so it is archived here. */
function archivedHere({ instance, listKnown, superseded }: AgentMoveStateInput): boolean {
  return !superseded && instance === null && listKnown;
}

/** The agent of the session: the live one, or the archived one by its ID. */
function useSessionAgent(input: AgentMoveStateInput): AgentInstancePayload | null {
  const { session, instance, computerId } = input;
  const archived = archivedHere(input);
  const { data } = useQuery(agentInstanceOptions(session.instance_id ?? "", computerId, archived));
  if (instance) return instance;
  return archived && data ? { ...data, profile_name: session.profile_name } : null;
}

function heldAgent(
  agent: AgentInstancePayload | null,
  superseded: boolean
): AgentInstancePayload | null {
  return agent && !superseded && agentInstanceMoving(agent) ? agent : null;
}

/**
 * The record of the move that holds the agent. A move that fails gives the agent back at once.
 * This window keeps the record that it followed, so it can say why.
 */
function useFollowedMove(current: string, computerId: ComputerId) {
  const [followed, setFollowed] = useState("");
  if (current !== "" && current !== followed) setFollowed(current);
  const { data, isLoading } = useQuery(agentMoveOptions(current || followed, computerId));
  return { move: data ?? null, loading: isLoading };
}

/** Where the agent of a session is, from the daemon. Every window of the session reads the same. */
export function useAgentMoveState(input: AgentMoveStateInput): AgentMoveState {
  const { computerId, superseded } = input;
  const locale = useLocale();
  const instance = useSessionAgent(input);
  const holder = heldAgent(instance, superseded);
  const { move, loading } = useFollowedMove(holder?.move_id ?? "", computerId);
  useAgentMoveEnd(move, computerId, instance?.id ?? "");
  const copy = holder && !loading ? heldCopy(holder, move, locale) : WORKS_HERE;
  return { instance, held: holder !== null, move, ...copy };
}

/** The end of a move rereads the agent. A failure with no open dialog also says so. */
function useAgentMoveEnd(move: AgentMove | null, computerId: ComputerId, instanceId: string) {
  const locale = useLocale();
  const queryClient = useQueryClient();
  const settled = agentMoveSettled(move ?? undefined);
  const [running, setRunning] = useState("");
  const moveId = move?.move_id ?? "";
  if (moveId !== "" && !settled && running !== moveId) setRunning(moveId);
  const ended = settled && running === moveId;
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
