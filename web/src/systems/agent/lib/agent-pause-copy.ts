import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent";
import * as moves from "@compozy/i18n/messages/agent_moves";

import type { AgentInstancePauseReason } from "../types";
import { agentUnattendedSteps, type AgentPauseFacts } from "./agent-instance";

/** Why it stopped, the way you'd say it to a colleague. */
type CountedReason = "" | "fatigue" | "unattended";

const PAUSE_PLAIN = (
  locale: Locale
): Record<Exclude<AgentInstancePauseReason, CountedReason>, string> => ({
  get manual() {
    return m.agent_you_paused_it_9({}, { locale });
  },
  get agent() {
    return m.agent_another_agent_paused_it_plain({}, { locale });
  },
  get daily_budget() {
    return m.agent_its_daily_budget_is_holding_the_next_automatic({}, { locale });
  },
  get daily_budget_recovery() {
    return m.agent_its_daily_usage_ledger_could_not_be_verified({}, { locale });
  },
  get definition_not_always_on() {
    return m.agent_it_was_changed_to_on_demand_so_it({}, { locale });
  },
  get definition_missing() {
    return m.agent_its_setup_was_deleted_so_it_cant_come({}, { locale });
  },
  get moving() {
    return moves.agent_moves_panel_moving({}, { locale });
  },
  get arriving() {
    return moves.agent_moves_panel_moving({}, { locale });
  },
});

/** The same reason, short enough for a card. */
const PAUSE_SHORT = (
  locale: Locale
): Record<Exclude<AgentInstancePauseReason, CountedReason>, string> => ({
  get manual() {
    return m.agent_you_paused_it({}, { locale });
  },
  get agent() {
    return m.agent_another_agent_paused_it({}, { locale });
  },
  get daily_budget() {
    return m.agent_daily_budget_needs_review({}, { locale });
  },
  get daily_budget_recovery() {
    return m.agent_daily_spend_record_needs_review({}, { locale });
  },
  get definition_not_always_on() {
    return m.agent_now_on_demand_so_it_cant_be_always({}, { locale });
  },
  get definition_missing() {
    return m.agent_its_setup_was_deleted({}, { locale });
  },
  get moving() {
    return moves.agent_moves_badge_moving({}, { locale });
  },
  get arriving() {
    return moves.agent_moves_badge_moving({}, { locale });
  },
});

export function agentPausePlain(instance: AgentPauseFacts, locale: Locale = getLocale()) {
  const reason = instance.pause_reason;
  if (!reason) return "";
  if (reason === "fatigue") {
    return m.agent_it_stopped_itself_after_fatigue_limit_heartbeats_in(
      {
        fatigue_limit: instance.fatigue_limit,
      },
      { locale }
    );
  }
  if (reason === "unattended") {
    const steps = agentUnattendedSteps(instance);
    return steps
      ? m.agent_it_took_steps_steps_without_you({ steps }, { locale })
      : m.agent_it_took_many_steps_without_you({}, { locale });
  }
  return PAUSE_PLAIN(locale)[reason];
}

/** The headline of a stop that the person did not ask for. Only `fatigue` means failed heartbeats. */
export function agentPauseTitle(
  reason: Exclude<AgentInstancePauseReason, "">,
  locale: Locale = getLocale()
) {
  switch (reason) {
    case "fatigue":
      return m.agent_heartbeats_kept_failing({}, { locale });
    case "definition_missing":
    case "definition_not_always_on":
      return m.agent_it_cant_resume({}, { locale });
    case "unattended":
      return m.agent_paused({}, { locale });
    default:
      return PAUSE_SHORT(locale)[reason];
  }
}

export function agentPauseShort(instance: AgentPauseFacts, locale: Locale = getLocale()) {
  const reason = instance.pause_reason;
  if (!reason) return "";
  if (reason === "fatigue")
    return m.agent_stopped_after_fatigue_limit_failed_heartbeats(
      {
        fatigue_limit: instance.fatigue_limit,
      },
      { locale }
    );
  if (reason === "unattended") {
    const steps = agentUnattendedSteps(instance);
    return steps
      ? m.agent_took_steps_steps_without_you({ steps }, { locale })
      : m.agent_took_many_steps_without_you({}, { locale });
  }
  return PAUSE_SHORT(locale)[reason];
}
