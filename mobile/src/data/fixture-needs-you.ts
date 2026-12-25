import {
  needsYouItemKey,
  type InteractionAnswerResult,
  type PendingInteraction,
} from "@compozy/client-core";

import { ComputerApiError } from "./api-error";
import type { NeedsYouApi, NeedsYouComputer, RequestTarget } from "./needs-you";
import { fixtureDeviceNames } from "./needs-you-fixtures";

export interface FixtureNeedsYouOptions {
  /** This phone's device ID. Answers carry it in `resolved_by`. */
  deviceId: string;
  latencyMs?: number;
  /** Runs before each answer. It can throw a `ComputerApiError` or return another outcome. */
  onAnswer?(target: RequestTarget): InteractionAnswerResult | undefined;
}

const delay = (ms: number) => new Promise<void>(resolve => setTimeout(resolve, ms));

/** In-memory requests. An answer removes its request and tells the watchers, as a computer does. */
export function createFixtureNeedsYou(
  computers: readonly NeedsYouComputer[],
  options: FixtureNeedsYouOptions
): NeedsYouApi {
  const latency = options.latencyMs ?? 600;
  const watchers = new Set<() => void>();
  const outcomes = new Map<string, InteractionAnswerResult>();

  const key = (computerId: string, requestId: string) => `${computerId}/${requestId}`;
  const isOpen = (computerId: string, interaction: PendingInteraction) =>
    !outcomes.has(key(computerId, interaction.provider_request_id));

  async function settle(
    target: RequestTarget,
    answer: Pick<InteractionAnswerResult, "decision" | "resolved_answer">
  ): Promise<InteractionAnswerResult> {
    await delay(latency);
    const id = key(target.computerId, target.requestId);
    const winner = outcomes.get(id);
    if (winner) {
      return {
        ...winner,
        outcome: "already-resolved",
        resolved_decision: winner.resolved_decision ?? winner.decision,
      };
    }
    const result: InteractionAnswerResult = options.onAnswer?.(target) ?? {
      outcome: "applied",
      resolved_by: `device:${options.deviceId}`,
      resolved_at: new Date().toISOString(),
      ...answer,
    };
    if (result.outcome !== "queue-full") {
      outcomes.set(id, result);
      for (const watcher of watchers) watcher();
    }
    return result;
  }

  return {
    async list() {
      await delay(latency);
      return computers.map(entry => ({
        ...entry,
        interactions: entry.interactions.filter(ask => isOpen(entry.computer.id, ask)),
      }));
    },
    watch(onChange) {
      watchers.add(onChange);
      return () => watchers.delete(onChange);
    },
    approve: (target, body) => settle(target, { decision: body.decision }),
    answer: (target, body) => settle(target, { resolved_answer: body.text }),
    async read(target) {
      await delay(latency);
      const entry = computers.find(candidate => candidate.computer.id === target.computerId);
      const ask = entry?.interactions.find(
        ({ interaction_id, provider_request_id }) =>
          target.requestId === interaction_id || target.requestId === provider_request_id
      );
      if (!entry || !ask) {
        throw new ComputerApiError({ status: 404, code: "interaction_not_found" });
      }
      const outcome = outcomes.get(key(target.computerId, ask.provider_request_id));
      return {
        computerName: entry.computer.name,
        session: entry.sessions?.get(ask.session_id) ?? null,
        interaction: outcome ? null : ask,
        permission: outcome
          ? null
          : (entry.permissions?.get(needsYouItemKey(target.computerId, ask)) ?? null),
        read: outcome
          ? {
              kind: ask.kind,
              status: "resolved",
              decision: outcome.resolved_decision ?? outcome.decision,
              answer: outcome.resolved_answer,
              resolved_by: outcome.resolved_by,
              resolved_at: outcome.resolved_at,
            }
          : { kind: ask.kind, status: ask.status },
      };
    },
    async deviceNames() {
      return fixtureDeviceNames;
    },
  };
}
