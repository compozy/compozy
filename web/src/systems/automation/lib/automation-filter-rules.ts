import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/automation";
/**
 * Typed rules of a trigger: the rows of the editor, the exact request, the words of one rule, and
 * the same match as the daemon (`internal/automation/filter_rules.go`) for the example event.
 */

import type { AutomationFilterRule } from "../types";
import { humanizeFilterKey } from "./trigger-filter";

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
export type FilterOperator = (typeof FILTER_OPERATORS)[number];

/** One row. `values` keeps the saved list until the person changes the text. */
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

export function ruleOperatorLabel(op: string, locale = getLocale()): string {
  switch (op) {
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

/** Fields with a closed list of values. */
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

export type SampleFields = Readonly<Record<string, unknown>>;

function sampleText(value: unknown): string | null {
  if (typeof value === "string") return value;
  if (typeof value === "number" || typeof value === "boolean") return String(value);
  return null;
}

/** A field of the example event as text. A list shows its parts. */
export function sampleFieldText(value: unknown): string {
  if (Array.isArray(value)) return value.map(item => sampleText(item) ?? "").join(", ");
  return sampleText(value) ?? "";
}

function instant(value: string): number {
  return /^\d{4}-\d{2}-\d{2}(T.+)?$/.test(value) ? Date.parse(value) : Number.NaN;
}

function compareOperands(a: string, b: string): number {
  const numbers = [a, b].map(value => (value.trim() === "" ? Number.NaN : Number(value)));
  const [first, second] = numbers.every(Number.isFinite) ? numbers : [instant(a), instant(b)];
  if (first === undefined || second === undefined) return 0;
  return Number.isNaN(first) || Number.isNaN(second) ? 0 : first - second;
}

function operandMatches(rule: AutomationFilterRule, actual: string): boolean {
  const values = rule.value ?? [];
  const got = actual.toLowerCase();
  const want = (values[0] ?? "").toLowerCase();
  switch (rule.op) {
    case "equals":
    case "not_equals":
      return got === want;
    case "contains":
    case "not_contains":
      return got.includes(want);
    case "starts_with":
      return got.startsWith(want);
    case "in":
      return values.some(value => value.toLowerCase() === got);
    case "gt":
      return compareOperands(actual, values[0] ?? "") > 0;
    case "lt":
      return compareOperands(actual, values[0] ?? "") < 0;
    default:
      return false;
  }
}

/** An absent field fails each rule, except "is not present". */
export function ruleMatches(rule: AutomationFilterRule, sample: SampleFields): boolean {
  const values = rule.value ?? [];
  if (values.length === 0) return false;
  const actual = sample[bareField(rule.field)];
  const present = actual !== undefined && actual !== null;
  if (rule.op === "exists") return present === (values[0]?.toLowerCase() === "true");
  if (!present) return false;
  const negative = rule.op === "not_equals" || rule.op === "not_contains";
  const matches = (value: unknown) => {
    const text = sampleText(value);
    return text !== null && operandMatches(rule, text);
  };
  if (Array.isArray(actual)) return actual.some(matches) !== negative;
  return sampleText(actual) !== null && matches(actual) !== negative;
}
