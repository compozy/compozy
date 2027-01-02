import { createBlankScheduleDraft, type AgentScheduleDraft } from "../lib/agent-schedule-draft";
import type { ProposalKinds } from "../adapters/agent-check-in-controls";
import { agentInstanceFixture } from "./instance-fixtures";

export function routineFixture(state: string): ProposalKinds {
  return {
    notices_today: 0,
    notices_per_day: 6,
    routine_model:
      state === "fallback"
        ? { model: "Opus 5.6", agent_model: "Opus 5.6", uses_agent_model: true }
        : {
            model: "Haiku 5.5",
            agent_model: "Opus 5.6",
            uses_agent_model: false,
            ...(state === "unpriced" ? {} : { saving_percent: 90 }),
          },
    kinds: [
      {
        kind: "calendar",
        picked: 2,
        seen: 8,
        pick_rate: 0.25,
        ...(state === "released"
          ? { ignored: 0 }
          : { ignored: 2, hold_reason: "ignored", held_until: "2030-12-29T15:00:00Z" }),
      },
    ],
  };
}

export const monthlyLimitFixture = agentInstanceFixture({
  monthly_budget: {
    tokens: 10000,
    usd: 20,
    month: "2026-12",
    used_tokens: 10000,
    used_usd: 6.75,
    paused: true,
    resumed: false,
    notified: true,
    has_unpriced_usage: true,
  },
});

export function scheduleModeFixture(state: string): AgentScheduleDraft {
  const draft = createBlankScheduleDraft("America/Sao_Paulo");
  draft.deliveryMode = state === "check" || state === "report_always" ? state : "act";
  draft.name = "Morning summary";
  draft.prompt = "Review new issues and send a summary to the support team.";
  return draft;
}
