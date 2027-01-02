import { isReasoningEffort, type RuntimeSpeed } from "@/lib/api-contract";
import { normalizeRuntimeACPSelections, type RuntimeSelectorValue } from "@/systems/runtime";

import type { AgentPayload } from "../types";
import {
  agentFallbackRouteInput,
  buildSettingsDraftFromAgent,
  type AgentSettingsFallbackRoute,
} from "./agent-settings-draft";

const NO_ROUTES: AgentSettingsFallbackRoute[] = [];

/** The configuration file replaces the agent's own list, so an edit here would have no effect. */
export function agentReserveFixedByConfig(
  agent: Pick<AgentPayload, "effective_runtime"> | undefined
): boolean {
  return agent?.effective_runtime?.sources?.fallback_chain === "config_override";
}

/** The reserve models that a new conversation of the agent uses, in order. */
export function agentReserveRoutes(agent: AgentPayload | undefined): AgentSettingsFallbackRoute[] {
  if (!agent) return NO_ROUTES;
  return agentReserveFixedByConfig(agent)
    ? (agent.effective_runtime?.fallback_chain ?? []).map(agentFallbackRouteInput)
    : buildSettingsDraftFromAgent(agent).fallbackChain;
}

/** What the model selector shows for a route; an empty value for a row without a model yet. */
export function reserveRouteValue(
  route: AgentSettingsFallbackRoute | undefined
): RuntimeSelectorValue {
  const acpOptions = normalizeRuntimeACPSelections(route?.acp_options);
  const effort = route?.reasoning_effort ?? "";
  return {
    provider: route?.provider ?? "",
    model: route?.model ?? "",
    reasoning_effort: isReasoningEffort(effort) ? effort : "",
    ...(acpOptions ? { acp_options: acpOptions } : {}),
  };
}

/**
 * The route of a choice. The command and the environment belong to the provider, and no control
 * here shows them, so they stay until the person picks another provider.
 */
export function reserveRouteFromChoice(
  current: AgentSettingsFallbackRoute | undefined,
  value: RuntimeSelectorValue,
  speed: RuntimeSpeed
): AgentSettingsFallbackRoute {
  const kept = current?.provider === value.provider ? current : undefined;
  return {
    provider: value.provider,
    model: value.model,
    ...(value.reasoning_effort ? { reasoning_effort: value.reasoning_effort } : {}),
    ...(speed === "fast" || kept?.speed ? { speed } : {}),
    ...(value.acp_options?.length ? { acp_options: value.acp_options } : {}),
    ...(kept?.command ? { command: kept.command } : {}),
    ...(kept?.session_env ? { session_env: kept.session_env } : {}),
  };
}
