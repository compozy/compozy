/** The filter of a ready trigger: rows, the fields of each template and the match of one event. */
import type { AutomationCopy, FilterOp } from "./copy";

export type TemplateId = "file" | "issue";
export type EventFields = Readonly<Record<string, string>>;

export interface FilterRow {
  id: string;
  field: string;
  op: FilterOp;
  value: string;
}

export interface Template {
  fields: readonly string[];
  /** Fields with a closed list of values. */
  values: Readonly<Record<string, readonly string[]>>;
  sample: EventFields;
  rows: readonly FilterRow[];
}

export const TEMPLATES: Record<TemplateId, Template> = {
  file: {
    fields: ["path", "change"],
    values: { change: ["added", "changed", "removed"] },
    sample: { path: "catalog/prices/eu/2027-winter-collection.csv", change: "changed" },
    rows: [
      { id: "file-path", field: "path", op: "starts_with", value: "catalog/prices/eu/" },
      { id: "file-change", field: "change", op: "not_equals", value: "removed" },
    ],
  },
  issue: {
    fields: ["title", "labels", "author", "number", "url"],
    values: {
      labels: ["bug", "checkout", "question", "payments", "good first issue"],
      author: ["dependabot[bot]", "marta-lind", "jonas-weber", "support-bridge"],
    },
    sample: {
      title: "The coupon field stays red after I remove the coupon",
      labels: "bug, checkout",
      author: "jonas-weber",
      number: "1284",
      url: "https://github.com/northwind/storefront/issues/1284",
    },
    rows: [
      { id: "issue-label", field: "labels", op: "contains", value: "bug" },
      { id: "issue-author", field: "author", op: "not_equals", value: "dependabot[bot]" },
    ],
  },
};

/** Same rules as the spec: a field that is absent fails each row, except "is present: No". */
export function rowMatches(row: FilterRow, event: EventFields): boolean {
  const raw = event[row.field];
  if (row.op === "exists") return (raw !== undefined) === (row.value !== "false");
  if (raw === undefined) return false;
  const actual = raw.toLowerCase();
  const wanted = row.value.trim().toLowerCase();
  switch (row.op) {
    case "equals":
      return actual === wanted;
    case "not_equals":
      return actual !== wanted;
    case "contains":
      return actual.includes(wanted);
    case "not_contains":
      return !actual.includes(wanted);
    case "starts_with":
      return actual.startsWith(wanted);
    case "in":
      return wanted
        .split(",")
        .map(item => item.trim())
        .includes(actual);
    case "gt":
      return Number(actual) > Number(wanted);
    case "lt":
      return Number(actual) < Number(wanted);
  }
}

/** One stored value in the words of the screen. */
export function valueLabel(t: AutomationCopy, field: string, value: string): string {
  return field === "change" ? (t.changes[value] ?? value) : value;
}

/** A row as one phrase: "Labels contains bug". */
export function rowPhrase(t: AutomationCopy, row: Omit<FilterRow, "id">): string {
  const lead = `${t.fields[row.field]} ${t.ops[row.op]}`;
  if (row.op === "exists") return `${lead}: ${row.value === "false" ? t.no : t.yes}`;
  return `${lead} ${valueLabel(t, row.field, row.value)}`;
}
