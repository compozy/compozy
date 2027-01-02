import type { CompanionScope } from "../components/always-on/companion/always-on-companion-types";
import { useCompanionActivity } from "./use-companion-activity";
import { useCompanionBudget } from "./use-companion-budget";
import { useCompanionFollowUps } from "./use-companion-follow-ups";
import { useCompanionNeeds } from "./use-companion-needs";
import { useCompanionToday } from "./use-companion-today";
import { useCompanionUncertain } from "./use-companion-uncertain";

export function useCompanionSections(scope: CompanionScope) {
  const uncertain = useCompanionUncertain(scope);
  // A send with an unknown result must not offer approval again.
  const needs = useCompanionNeeds(scope, uncertain.items);
  const followUps = useCompanionFollowUps(scope);
  const activity = useCompanionActivity(scope);
  const monthlyBudget = useCompanionBudget(scope);
  const today = useCompanionToday(scope);
  return { uncertain, needs, followUps, activity, monthlyBudget, today };
}
