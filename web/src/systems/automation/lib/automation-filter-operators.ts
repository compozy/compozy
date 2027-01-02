import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/automation";
/**
 * The operators of a condition, in words. The sentence of each automation uses this module, so it
 * has no other code of the editor.
 */

export const FILTER_OPERATORS = [
  "equals",
  "not_equals",
  "contains",
  "not_contains",
  "starts_with",
  "in",
  "exists",
  "gt",
  "lt",
] as const;

/**
 * A saved `filter` entry as the editor shows it: the same text, sensitive to case. The daemon has no
 * such operator, so `filter_rules` never has it.
 */
export const EXACT_OPERATOR = "exact";

export function ruleOperatorLabel(op: string, locale = getLocale()): string {
  switch (op) {
    case EXACT_OPERATOR:
      return m.automation_operator_exact({}, { locale });
    case "equals":
      return m.automation_operator_equals({}, { locale });
    case "not_equals":
      return m.automation_operator_not_equals({}, { locale });
    case "contains":
      return m.automation_operator_contains({}, { locale });
    case "not_contains":
      return m.automation_operator_not_contains({}, { locale });
    case "starts_with":
      return m.automation_operator_starts_with({}, { locale });
    case "in":
      return m.automation_operator_in({}, { locale });
    case "exists":
      return m.automation_operator_exists({}, { locale });
    case "gt":
      return m.automation_operator_gt({}, { locale });
    case "lt":
      return m.automation_operator_lt({}, { locale });
    default:
      return op;
  }
}
