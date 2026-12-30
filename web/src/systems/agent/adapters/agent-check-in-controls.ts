import type { ComputerId } from "@/lib/api-client";
import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent_editors";
import type { OperationResponse, OperationRequestBody } from "@/lib/api-contract";
import {
  instancePath,
  request as requestAgentInstance,
  type AgentInstanceRef,
} from "./agent-instance-api";
import type { AgentInstanceWirePayload } from "../types";

export type ProposalKinds = OperationResponse<"listAgentInstanceProposalKinds", 200>;
export type MonthlyLimits = Required<
  NonNullable<OperationRequestBody<"updateAgentInstance">["monthly_budget"]>
>;

export function fetchProposalKinds(
  ref: AgentInstanceRef,
  signal: AbortSignal,
  computerId?: ComputerId
) {
  return requestAgentInstance<ProposalKinds>(instancePath(ref, "/proposal-kinds"), {
    signal,
    computerId,
    fallback: m.agent_editors_routine_failed({}, { locale: getLocale() }),
  });
}

export function releaseProposalKind(ref: AgentInstanceRef, kind: string, computerId?: ComputerId) {
  return requestAgentInstance<ProposalKinds>(
    instancePath(ref, `/proposal-kinds/${encodeURIComponent(kind)}/release`),
    {
      method: "POST",
      computerId,
      fallback: m.agent_editors_routine_release_failed({}, { locale: getLocale() }),
    }
  );
}

export async function saveMonthlyLimits(ref: AgentInstanceRef, limits: MonthlyLimits) {
  const { instance } = await requestAgentInstance<{ instance: AgentInstanceWirePayload }>(
    instancePath(ref),
    {
      method: "PATCH",
      body: { monthly_budget: limits },
      fallback: m.agent_editors_routine_month_failed({}, { locale: getLocale() }),
    }
  );
  return instance;
}
