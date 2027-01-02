import type { FilterRuleRow } from "./automation-filter-rules";
import type { AutomationFormDraft } from "./automation-form-draft";
import { rulePath } from "./automation-filter-match";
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

function fieldFits(path: string, def: EventDef | undefined): boolean {
  return path === "" || Object.keys(retainValidFilters({ [path]: "" }, def)).length > 0;
}

/** Keeps only the rows whose field fits the event (the trigger form's rule). */
export function retainValidConditions(
  conditions: readonly AutomationCondition[],
  def: EventDef | undefined
): AutomationCondition[] {
  return conditions.filter(condition => fieldFits(condition.key.trim(), def));
}

/** Keeps only the typed rules whose field fits the event. */
export function retainValidRules(
  rules: readonly FilterRuleRow[],
  def: EventDef | undefined
): FilterRuleRow[] {
  return rules.filter(rule => fieldFits(rulePath(rule.field), def));
}

const NO_RULES: readonly FilterRuleRow[] = [];

/** The typed rules that the draft uses. The rules of a ready trigger do not go to a link. */
export function automationFormRules(
  draft: Pick<AutomationFormDraft, "rules" | "start" | "template_id">
): readonly FilterRuleRow[] {
  if (draft.template_id && draft.start !== "event") return NO_RULES;
  return draft.rules ?? NO_RULES;
}
