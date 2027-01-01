import type { EventDef } from "./trigger-catalog";
import { retainValidFilters } from "./trigger-preview";

/**
 * One "Only if" row. Rows stay a list while editing so two rows on one field
 * (or two blank rows) can't collide; the request projects them to the
 * daemon's `filter` object.
 */
export interface AutomationCondition {
  id: string;
  key: string;
  value: string;
}

let conditionSequence = 0;

/** A condition row with a fresh identity for list rendering. */
export function automationCondition(key = "", value = ""): AutomationCondition {
  conditionSequence += 1;
  return { id: `condition-${conditionSequence}`, key, value };
}

/** The daemon `filter` object for a condition list; blank keys are not sent. */
export function automationConditionsFilter(
  conditions: readonly AutomationCondition[]
): Record<string, string> {
  const filter: Record<string, string> = {};
  for (const condition of conditions) {
    const key = condition.key.trim();
    if (key !== "") filter[key] = condition.value;
  }
  return filter;
}

/** Keeps only the rows whose field fits the event (the trigger form's rule). */
export function retainValidConditions(
  conditions: readonly AutomationCondition[],
  def: EventDef | undefined
): AutomationCondition[] {
  return conditions.filter(
    condition =>
      condition.key.trim() === "" ||
      Object.keys(retainValidFilters({ [condition.key]: condition.value }, def)).length > 0
  );
}
