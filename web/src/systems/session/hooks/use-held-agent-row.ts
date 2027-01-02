import { useLocale } from "@compozy/i18n/react";
import { useQuery } from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";
import { agentMoveOptions, type AgentInstancePayload } from "@/systems/agent";

import {
  agentHeldRow,
  agentMoveRow,
  agentMoveSubjectName,
  type AgentMoveRowView,
} from "../lib/agent-move-copy";

/** What the record of the move says, or the pause reason when nobody can read the record. */
export function useHeldAgentRow({
  instance,
  computerId,
}: {
  instance: AgentInstancePayload;
  computerId?: ComputerId;
}) {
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
