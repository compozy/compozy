import type { Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import { useQuery } from "@tanstack/react-query";
import { useState } from "react";

import { useRelativeTick } from "@compozy/ui";

import { isRemoteComputerId, LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";
import { agentMovePlanOptions, type AgentInstancePayload, type AgentMove } from "@/systems/agent";

import { agentMoveErrorText } from "../lib/agent-move-error";
import { agentMoveTargets, type AgentMoveTargetInput } from "../lib/agent-move-targets";
import type { SessionMoveComputers } from "./use-session-move-computers";

function targetRows(
  computers: SessionMoveComputers,
  computerId: ComputerId,
  refused: AgentMoveTargetInput["refused"],
  now: number,
  locale: Locale
) {
  const remote = isRemoteComputerId(computerId);
  return agentMoveTargets(
    {
      computers: computers.linked,
      sourceId: remote ? computerId : computers.localId,
      local:
        remote && computers.localId
          ? { id: computers.localId, computer: computers.computer(LOCAL_COMPUTER_ID) }
          : null,
      describe: id => {
        const status = computers.status(id);
        return {
          computer: computers.computer(id),
          status: status === "unlinked" ? "offline" : status,
        };
      },
      refused,
      now,
    },
    locale
  );
}

interface PlanRead {
  data: AgentMove | undefined;
  error: unknown;
  isFetching: boolean;
}

/** The plan for one computer, or its refusal. A plan that is read again has no refusal yet. */
function planOf(read: PlanRead, target: { id: string; name: string }, locale: Locale) {
  const sentence = read.isFetching ? null : agentMoveErrorText(read.error, target.name, locale);
  return {
    plan: sentence ? null : (read.data ?? null),
    planLoading: target.id !== "" && read.isFetching,
    refused: sentence && target.id ? { computerId: target.id, sentence } : null,
  };
}

/** The computers that the person can choose, the chosen one (or "") and its plan. */
export function useAgentMoveTarget(
  instance: AgentInstancePayload,
  computers: SessionMoveComputers,
  computerId: ComputerId,
  planned: boolean
) {
  const locale = useLocale();
  // The rows say when an offline computer was last connected.
  const now = useRelativeTick(computers.linked.map(item => item.last_connected_at ?? "").join());
  const [chosen, setChosen] = useState<string | null>(null);

  const open = targetRows(computers, computerId, null, now, locale);
  const selectedId = chosen ?? open.find(row => row.refusal === null)?.computerId ?? "";
  const selectedName = open.find(row => row.computerId === selectedId)?.name ?? "";
  const { data, error, isFetching, refetch } = useQuery(
    agentMovePlanOptions(instance, selectedId, computerId, planned)
  );
  const { refused, ...plan } = planOf(
    { data, error, isFetching },
    { id: selectedId, name: selectedName },
    locale
  );
  return {
    ...plan,
    selectedId,
    selectedName,
    targets: refused ? targetRows(computers, computerId, refused, now, locale) : open,
    choose: setChosen,
    readPlan: refetch,
  };
}
