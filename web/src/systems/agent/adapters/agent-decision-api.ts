import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_background";
import type { OperationRequestBody, OperationResponse } from "@/lib/api-contract";
import type { ComputerId } from "@/lib/computer-scope";
import { instancePath, request, type AgentInstanceRef } from "./agent-instance-api";

type Page = OperationResponse<"listAgentInstanceDecisions", 200>;
type Rules = OperationResponse<"listAgentInstanceAlwaysAsk", 200>;

export function readAutomaticDecisions(
  ref: AgentInstanceRef,
  computerId: ComputerId,
  cursor: string,
  signal: AbortSignal
) {
  const path = instancePath(ref, "/decisions", {
    without_question: "true",
    limit: "50",
    ...(cursor ? { cursor } : {}),
  });
  return request<Page>(path, {
    computerId,
    signal,
    fallback: m.session_background_activity_failed({}, { locale: getLocale() }),
  });
}

export function readAskRules(ref: AgentInstanceRef, computerId: ComputerId, signal: AbortSignal) {
  return request<Rules>(instancePath(ref, "/always-ask"), {
    computerId,
    signal,
    fallback: m.session_background_activity_rules_failed({}, { locale: getLocale() }),
  });
}

export function setAgentAskRule(
  ref: AgentInstanceRef,
  computerId: ComputerId,
  subject: string,
  enabled: boolean
) {
  const body: OperationRequestBody<"addAgentInstanceAlwaysAsk"> = { subject };
  return request<Rules>(instancePath(ref, "/always-ask"), {
    computerId,
    method: enabled ? "PUT" : "DELETE",
    body,
    fallback: m.session_background_activity_rule_failed({}, { locale: getLocale() }),
  });
}
