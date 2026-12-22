import type { AgentInstancePayload } from "@/systems/agent";
import { GLOBAL_SCOPE } from "@/systems/agent/lib/agent-instance";

/** One scope's instances: a workspace id, or `@user` for User scope. */
export function instancesInScope(instances: readonly AgentInstancePayload[], scope: string) {
  const workspaceId = scope === GLOBAL_SCOPE ? "" : scope;
  return instances.filter(instance => instance.workspace_id === workspaceId);
}

/** What a closed drawer or strip says about its agents: how many, and the loudest signal. */
export interface AlwaysOnScopeSignal {
  count: number;
  signal: "needs_you" | "working" | null;
  /** How many agents need you and how many are working, for the toggle's accessible name. */
  needsYou: number;
  working: number;
}

const COUNTED_STATES: ReadonlySet<string> = new Set(["starting", "active", "paused"]);

/**
 * BR-3/BR-4: the non-archived instances of one scope, needs you over working over none. A paused
 * agent waiting on the operator reports `needs_attention`, so it counts as needs you.
 */
export function alwaysOnScopeSignal(
  instances: readonly AgentInstancePayload[],
  scope: string
): AlwaysOnScopeSignal {
  return alwaysOnSignal(instancesInScope(instances, scope));
}

/** `alwaysOnScopeSignal` over instances already narrowed (a profile, or every scope in view). */
export function alwaysOnSignal(instances: readonly AgentInstancePayload[]): AlwaysOnScopeSignal {
  const counted = alwaysOnCounted(instances);
  const needsYou = counted.filter(instance => instance.needs_attention).length;
  const working = counted.filter(
    instance => !instance.needs_attention && instance.activity === "working"
  ).length;
  const signal = needsYou > 0 ? "needs_you" : working > 0 ? "working" : null;
  return { count: counted.length, signal, needsYou, working };
}

/** BR-3: the instances a drawer counts and a strip seats; archived ones never show. */
export function alwaysOnCounted(instances: readonly AgentInstancePayload[]) {
  return instances.filter(instance => COUNTED_STATES.has(instance.state));
}
