import { isFiniteNumber } from "../../chart/chart-format";
import { isHttpsUrl } from "../block-utils";
import type { BlockNodeType } from "../types";

type Check = (value: unknown) => boolean;

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

const string: Check = value => typeof value === "string";
const boolean: Check = value => typeof value === "boolean";
const scalar: Check = value => string(value) || isFiniteNumber(value);
const nullableNumber: Check = value => value === null || isFiniteNumber(value);

const optional =
  (check: Check): Check =>
  value =>
    value === undefined || check(value);
const arrayOf =
  (check: Check): Check =>
  value =>
    Array.isArray(value) && value.every(check);
const oneOf =
  (...values: readonly (string | number)[]): Check =>
  value =>
    (typeof value === "string" || typeof value === "number") && values.includes(value);
const shape =
  (fields: Record<string, Check>): Check =>
  value =>
    isRecord(value) &&
    Object.entries(fields).every(([key, check]) =>
      check(Object.hasOwn(value, key) ? value[key] : undefined)
    );

const tone = oneOf("neutral", "info", "success", "warning", "danger");
const badge = shape({ label: string, tone });
const textPair = { label: string, value: string };
const amount = shape({ label: string, value: isFiniteNumber });
const tonedAmount = shape({ label: string, value: isFiniteNumber, tone: optional(tone) });
const numbers = arrayOf(isFiniteNumber);

const tableColumn = shape({
  key: string,
  label: string,
  align: optional(oneOf("start", "end")),
  kind: optional(
    oneOf("text", "number", "delta", "badge", "bar", "sparkline", "person", "link", "date")
  ),
  format: optional(string),
});
const objectCell = shape({
  text: string,
  tone: optional(tone),
  image: optional(string),
  url: optional(string),
});
const tableRow = shape({
  cells: value =>
    isRecord(value) &&
    Object.values(value).every(cell => scalar(cell) || numbers(cell) || objectCell(cell)),
});

// The daemon's OpenUI schema describes positions and top-level types. Check nested
// data here before it can reach a TranscriptBlock renderer.
const builtins = {
  card: shape({
    title: optional(string),
    subtitle: optional(string),
    icon: optional(string),
    badge: optional(badge),
  }),
  stack: shape({
    direction: oneOf("vertical", "horizontal"),
    gap: oneOf("sm", "md", "lg"),
    columns: optional(oneOf(2, 3, 4)),
  }),
  text: shape({
    content: string,
    tone: optional(oneOf("default", "muted", "success", "warning", "danger")),
    weight: optional(oneOf("regular", "medium")),
    variant: optional(oneOf("callout")),
  }),
  markdown: shape({ content: string }),
  badge,
  metadata: shape({
    items: arrayOf(shape({ ...textPair, image: optional(string), icon: optional(string) })),
  }),
  table: shape({
    columns: arrayOf(tableColumn),
    rows: arrayOf(tableRow),
    totals: optional(tableRow),
    highlight: optional(isFiniteNumber),
  }),
  stat: shape({
    label: string,
    value: scalar,
    format: optional(string),
    previous: optional(isFiniteNumber),
    goodWhen: optional(oneOf("up", "down")),
    delta: optional(string),
    tone: optional(tone),
    spark: optional(numbers),
    size: optional(oneOf("md", "hero")),
    icon: optional(string),
    caption: optional(string),
  }),
  progress: shape({
    value: nullableNumber,
    label: optional(string),
    tone: optional(tone),
    segments: optional(arrayOf(tonedAmount)),
    variant: optional(oneOf("bar", "ring")),
    warnAt: optional(isFiniteNumber),
  }),
  image: shape({ url: isHttpsUrl, alt: string, aspect: optional(oneOf("square", "wide")) }),
  chart: shape({
    kind: oneOf("line", "area", "bar", "stacked", "sparkline", "heatmap"),
    labels: arrayOf(string),
    series: arrayOf(
      shape({
        label: string,
        values: arrayOf(nullableNumber),
        previous: optional(arrayOf(nullableNumber)),
        tone: optional(tone),
      })
    ),
    format: optional(string),
    limit: optional(amount),
    caption: optional(string),
    height: optional(oneOf("sm", "md")),
  }),
  breakdown: shape({
    items: arrayOf(tonedAmount),
    total: optional(isFiniteNumber),
    format: optional(string),
    variant: optional(oneOf("bar", "ring")),
  }),
  list: shape({
    variant: optional(oneOf("rows", "check")),
    max: optional(isFiniteNumber),
    items: arrayOf(
      shape({
        title: string,
        subtitle: optional(string),
        href: optional(string),
        lead: optional(
          shape({
            kind: oneOf("icon", "avatar", "image", "rank", "check", "dot"),
            value: optional(value => scalar(value) || boolean(value)),
            tone: optional(tone),
          })
        ),
        trailing: optional(
          shape({
            kind: oneOf("text", "value", "delta", "badge"),
            value: scalar,
            format: optional(string),
            tone: optional(tone),
          })
        ),
      })
    ),
  }),
  timeline: shape({
    variant: oneOf("steps", "agenda"),
    entries: arrayOf(
      shape({
        title: string,
        time: optional(string),
        end: optional(string),
        detail: optional(string),
        state: optional(oneOf("done", "current", "upcoming", "failed")),
        tag: optional(string),
        people: optional(arrayOf(shape({ name: string, image: optional(string) }))),
      })
    ),
  }),
  gallery: shape({
    columns: optional(oneOf(2, 3)),
    max: optional(isFiniteNumber),
    items: arrayOf(
      shape({
        image: string,
        title: string,
        subtitle: optional(string),
        badge: optional(badge),
        meta: optional(arrayOf(string)),
        href: optional(string),
      })
    ),
  }),
  draft: shape({
    kind: oneOf("email", "post", "message"),
    body: string,
    fields: optional(arrayOf(shape(textPair))),
    variants: optional(arrayOf(shape({ id: string, label: string, body: string }))),
  }),
  sources: shape({
    items: arrayOf(
      shape({ id: string, title: string, site: string, url: string, date: optional(string) })
    ),
  }),
  choice: shape({
    question: string,
    options: arrayOf(
      shape({
        id: string,
        title: string,
        summary: optional(string),
        recommended: optional(boolean),
      })
    ),
  }),
} satisfies Record<Exclude<BlockNodeType, "actions">, Check>;

/** Map position-based rows to the same keys as the rendered column headers. */
function normalizeTable(props: Record<string, unknown>): Record<string, unknown> | null {
  if (!Array.isArray(props.columns) || !Array.isArray(props.rows)) return null;
  const columns: unknown[] = props.columns.map((column: unknown, index) =>
    typeof column === "string" ? { key: `column-${index}`, label: column } : column
  );
  const keys: string[] = [];
  for (const column of columns) {
    if (!isRecord(column) || typeof column.key !== "string") return null;
    keys.push(column.key);
  }
  if (new Set(keys).size !== keys.length) return null;

  const rows: unknown[] = [];
  for (const row of props.rows as unknown[]) {
    if (!Array.isArray(row)) {
      rows.push(row);
      continue;
    }
    if (row.length > keys.length) return null;
    const cells = Object.fromEntries(
      keys.flatMap((key, index) => {
        const cell: unknown = row[index];
        if (cell === null || cell === undefined) return [];
        return [[key, typeof cell === "boolean" ? String(cell) : cell]];
      })
    );
    rows.push({ cells });
  }
  return { ...props, columns, rows };
}

export function validatedBuiltinProps(
  type: Exclude<BlockNodeType, "actions">,
  props: Record<string, unknown>
): Record<string, unknown> | null {
  const normalized = type === "table" ? normalizeTable(props) : props;
  return builtins[type](normalized) ? normalized : null;
}
