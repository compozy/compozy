/**
 * The same match as the daemon (`internal/automation/trigger_filter.go` and `filter_rules.go`) for
 * the example event. An exact condition is sensitive to case, and a typed rule is not.
 */

import type { AutomationFilterRule } from "../types";
import { EXACT_OPERATOR } from "./automation-filter-operators";
import { filterRulesRequest, type FilterRuleRow } from "./automation-filter-rules";
import { isCheckObject } from "./automation-precheck";
import { ENVELOPE_KEYS } from "./trigger-catalog";

/** One event as a condition reads it. */
export interface SampleEvent {
  kind: string;
  scope: string;
  source: string;
  workspace_id: string;
  data: Readonly<Record<string, unknown>>;
}

/** The full path of a field. A typed rule can leave out the `data.` prefix. */
export function rulePath(field: string): string {
  const path = field.trim();
  const full = path.startsWith("data.") || ENVELOPE_KEYS.some(key => key === path);
  return full || path === "" ? path : `data.${path}`;
}

/** The full path of a row. An exact condition has no short form. */
export function rowPath(row: FilterRuleRow): string {
  return row.op === EXACT_OPERATOR ? row.field.trim() : rulePath(row.field);
}

function dataValue(data: SampleEvent["data"], path: string): unknown {
  let current: unknown = data;
  for (const segment of path.split(".")) {
    const key = segment.trim();
    if (key === "" || !isCheckObject(current) || !Object.hasOwn(current, key)) return undefined;
    current = current[key];
  }
  return current;
}

/** The value at a full path. It is `undefined` when the event does not have the field. */
export function sampleValue(event: SampleEvent, path: string): unknown {
  const key = ENVELOPE_KEYS.find(name => name === path);
  if (key) return event[key].trim();
  return path.startsWith("data.") ? dataValue(event.data, path.slice(5)) : undefined;
}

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

/** One entry of `filter`: the same text. A list and an object never match. */
export function exactMatches(field: string, want: string, event: SampleEvent): boolean {
  return sampleText(sampleValue(event, field.trim())) === want.trim();
}

/** The dates of the daemon: a day, or RFC 3339 with its zone. */
const INSTANT =
  /^(\d{4}-\d{2}-\d{2})(?:T(?:[01]\d|2[0-3]):[0-5]\d:[0-5]\d(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2}))?$/;

function instant(value: string): number {
  const day = INSTANT.exec(value)?.[1];
  const midnight = day === undefined ? Number.NaN : Date.parse(day);
  // A day that the month does not have can go to the next month here. The daemon refuses it.
  if (Number.isNaN(midnight) || !new Date(midnight).toISOString().startsWith(`${day}T`))
    return Number.NaN;
  return Date.parse(value);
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

/** One entry of `filter_rules`. An absent field fails each rule, except "is not present". */
export function ruleMatches(rule: AutomationFilterRule, event: SampleEvent): boolean {
  const values = rule.value ?? [];
  if (values.length === 0) return false;
  const actual = sampleValue(event, rulePath(rule.field));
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

/** A row of the editor, with the comparison of its kind. */
export function rowMatches(row: FilterRuleRow, event: SampleEvent): boolean {
  return row.op === EXACT_OPERATOR
    ? exactMatches(row.field, row.text, event)
    : filterRulesRequest([row]).every(rule => ruleMatches(rule, event));
}
