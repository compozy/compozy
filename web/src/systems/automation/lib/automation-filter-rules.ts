import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/automation";
/**
 * Typed rules of a trigger: the rows of the editor, the exact request, and the words of one rule.
 */

import type { AutomationFilterRule } from "../types";
import { EXACT_OPERATOR, ruleOperatorLabel } from "./automation-filter-operators";
import type { AutomationCondition } from "./automation-form-conditions";
import { humanizeFilterKey } from "./trigger-filter";

/** One row. `op` is an operator of the daemon or `EXACT_OPERATOR`. `values` keeps the saved list until the person changes the text. */
export interface FilterRuleRow {
  id: string;
  field: string;
  op: string;
  text: string;
  values?: readonly string[];
}

let rowSequence = 0;

export function filterRuleRow(field = "", op = "equals", text = ""): FilterRuleRow {
  rowSequence += 1;
  return { id: `rule-${rowSequence}`, field, op, text };
}

export function filterRuleRows(
  rules: readonly AutomationFilterRule[] | null | undefined
): FilterRuleRow[] {
  return (rules ?? []).map(rule => {
    const values = rule.value ?? [];
    return { ...filterRuleRow(rule.field, rule.op, values.join(", ")), values };
  });
}

/** An exact condition as a row, so both kinds have the same fields. */
export function exactConditionRow({ id, key, value }: AutomationCondition): FilterRuleRow {
  return { id, field: key, op: EXACT_OPERATOR, text: value };
}

function rowValues(row: FilterRuleRow): string[] {
  if (row.values) return [...row.values];
  if (row.op !== "in") return [row.text.trim()];
  return row.text
    .split(",")
    .map(item => item.trim())
    .filter(item => item !== "");
}

/** The exact `filter_rules` that the save sends. */
export function filterRulesRequest(rows: readonly FilterRuleRow[]): AutomationFilterRule[] {
  return rows.map(row => ({ field: row.field.trim(), op: row.op, value: rowValues(row) }));
}

/** Rows with no field or no value. The save waits until the person completes or removes them. */
export function incompleteRuleRows(rows: readonly FilterRuleRow[]): ReadonlySet<string> {
  const incomplete = new Set<string>();
  for (const row of rows) {
    const values = rowValues(row);
    if (row.field.trim() === "" || values.length === 0 || values[0]?.trim() === "")
      incomplete.add(row.id);
  }
  return incomplete;
}

function bareField(field: string): string {
  return field.trim().replace(/^data\./, "");
}

export function ruleFieldLabel(field: string, locale = getLocale()): string {
  switch (bareField(field)) {
    case "path":
      return m.automation_field_path({}, { locale });
    case "change":
      return m.automation_field_change({}, { locale });
    case "number":
      return m.automation_field_number({}, { locale });
    case "title":
      return m.automation_field_title({}, { locale });
    case "author":
      return m.automation_field_author({}, { locale });
    case "labels":
      return m.automation_field_labels({}, { locale });
    case "url":
      return m.automation_field_url({}, { locale });
  }
  const words = humanizeFilterKey(field.trim(), locale);
  return words.charAt(0).toUpperCase() + words.slice(1);
}

/** Fields of a changed file with a closed list of values. */
const LISTED_VALUES: Readonly<Record<string, readonly string[]>> = {
  change: ["created", "modified", "deleted"],
};

export function listedRuleValues(field: string): readonly string[] | undefined {
  return LISTED_VALUES[bareField(field)];
}

/** One stored value in the words of the screen. */
export function ruleValueLabel(field: string, value: string, locale = getLocale()): string {
  if (bareField(field) !== "change") return value;
  switch (value.toLowerCase()) {
    case "created":
      return m.automation_change_created({}, { locale });
    case "modified":
      return m.automation_change_modified({}, { locale });
    case "deleted":
      return m.automation_change_deleted({}, { locale });
    default:
      return value;
  }
}

/** A rule as one phrase: `Labels contains bug`. */
export function ruleText(rule: AutomationFilterRule, locale = getLocale()): string {
  const field = ruleFieldLabel(rule.field, locale);
  const values = rule.value ?? [];
  if (rule.op === "exists") {
    return values[0]?.toLowerCase() === "true"
      ? m.automation_rule_present({ field }, { locale })
      : m.automation_rule_absent({ field }, { locale });
  }
  const operator = ruleOperatorLabel(rule.op, locale);
  const value = values.map(item => ruleValueLabel(rule.field, item, locale)).join(", ");
  return `${field} ${operator} ${value}`;
}

/** A row of the editor as one phrase. */
export function rowText(row: FilterRuleRow, locale = getLocale()): string {
  return ruleText({ field: row.field, op: row.op, value: rowValues(row) }, locale);
}

/** The text that the daemon stores for a rule that stopped an event. */
function storedRuleText(rule: AutomationFilterRule): string {
  return `${rule.field} ${rule.op} ${(rule.value ?? []).join(", ")}`;
}

/**
 * The rule that stopped an event. The stored text stays true after an edit of the filter, so the
 * current rule gives the words only when it is still the same rule.
 */
export function discardedRuleText(
  event: { rule_index: number; failed_rule: string },
  rules: readonly AutomationFilterRule[] | null | undefined,
  locale = getLocale()
): string {
  const current = rules?.[event.rule_index];
  return current && storedRuleText(current) === event.failed_rule
    ? ruleText(current, locale)
    : event.failed_rule;
}
