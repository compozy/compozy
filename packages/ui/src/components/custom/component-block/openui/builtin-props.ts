import { isFiniteNumber } from "../../chart/chart-format";
import { isHttpsUrl } from "../block-utils";
import type { BlockNodeType } from "../types";

const INVALID = Symbol("invalid built-in prop");
type Decode = (value: unknown, partial: boolean) => unknown;

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

const check =
  (accept: (value: unknown) => boolean): Decode =>
  value =>
    accept(value) ? value : INVALID;

const string = check(value => typeof value === "string");
const number = check(isFiniteNumber);
const boolean = check(value => typeof value === "boolean");
const scalar = check(value => typeof value === "string" || isFiniteNumber(value));
const leadValue = check(
  value => typeof value === "boolean" || typeof value === "string" || isFiniteNumber(value)
);
const nullableNumber = check(value => value === null || isFiniteNumber(value));
const text: Decode = value =>
  typeof value === "string" || isFiniteNumber(value) ? String(value) : INVALID;

function withDefault(decode: Decode, fallback: unknown): Decode {
  return (value, partial) => {
    const result = decode(value, partial);
    return result === INVALID ? fallback : result;
  };
}

const optional = (decode: Decode): Decode => withDefault(decode, undefined);

function arrayOf(decode: Decode, keepValidWhileStreaming = false): Decode {
  return (value, partial) => {
    if (!Array.isArray(value)) return INVALID;
    const items: unknown[] = [];
    for (const item of value) {
      const result = decode(item, partial);
      if (result !== INVALID) items.push(result);
      else if (!partial || !keepValidWhileStreaming) return INVALID;
    }
    return items;
  };
}

const oneOf = (...values: (string | number)[]): Decode =>
  check(
    value => (typeof value === "string" || typeof value === "number") && values.includes(value)
  );

function shape(fields: Record<string, Decode>): Decode {
  return (value, partial) => {
    if (!isRecord(value)) return INVALID;
    const entries: [string, unknown][] = [];
    for (const [key, decode] of Object.entries(fields)) {
      const result = decode(Object.hasOwn(value, key) ? value[key] : undefined, partial);
      if (result === INVALID) return INVALID;
      if (result !== undefined) entries.push([key, result]);
    }
    return Object.fromEntries(entries);
  };
}

const tone = oneOf("neutral", "info", "success", "warning", "danger");
const badge = shape({ label: text, tone: withDefault(tone, "neutral") });
const textPair = { label: text, value: text };
const amount = shape({ label: text, value: number });
const tonedAmount = shape({ label: text, value: number, tone: optional(tone) });
const numbers = arrayOf(number);

const tableColumn = shape({
  key: string,
  label: text,
  align: optional(oneOf("start", "end", "left", "right", "center")),
  kind: optional(
    oneOf("text", "number", "delta", "badge", "bar", "sparkline", "person", "link", "date")
  ),
  format: optional(string),
});
const objectCell = shape({
  text,
  tone: optional(tone),
  image: optional(string),
  url: optional(string),
});

const tableRow = shape({
  cells: (value, partial) => {
    if (!isRecord(value)) return INVALID;
    const cells: [string, unknown][] = [];
    for (const [key, cell] of Object.entries(value)) {
      let decoded = scalar(cell, partial);
      if (typeof cell === "boolean") decoded = String(cell);
      else if (Array.isArray(cell)) decoded = numbers(cell, partial);
      else if (isRecord(cell)) decoded = objectCell(cell, partial);
      if (decoded === INVALID) return INVALID;
      cells.push([key, decoded]);
    }
    return Object.fromEntries(cells);
  },
});

const chartShape = shape({
  kind: oneOf("line", "area", "bar", "stacked", "sparkline", "heatmap"),
  labels: arrayOf(text),
  series: arrayOf(
    shape({
      label: text,
      values: arrayOf(nullableNumber),
      previous: optional(arrayOf(nullableNumber)),
      tone: optional(tone),
    }),
    true
  ),
  format: optional(string),
  limit: optional(amount),
  caption: optional(text),
  height: optional(oneOf("sm", "md")),
});

const chart: Decode = (value, partial) => {
  const props = chartShape(value, partial);
  if (!isRecord(props) || !Array.isArray(props.labels) || !Array.isArray(props.series)) {
    return INVALID;
  }
  const count = props.labels.length;
  const series = props.series.filter(
    entry =>
      entry.values.length === count &&
      (entry.previous === undefined || entry.previous.length === count)
  );
  if (!partial && series.length !== props.series.length) return INVALID;
  return { ...props, series };
};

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
    direction: withDefault(oneOf("vertical", "horizontal"), "vertical"),
    gap: withDefault(oneOf("sm", "md", "lg"), "md"),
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
    items: arrayOf(shape({ ...textPair, image: optional(string), icon: optional(string) }), true),
  }),
  table: normalizeTable,
  stat: shape({
    label: string,
    value: scalar,
    format: optional(string),
    previous: optional(number),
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
    segments: optional(arrayOf(tonedAmount, true)),
    variant: optional(oneOf("bar", "ring")),
    warnAt: optional(number),
  }),
  image: shape({ url: check(isHttpsUrl), alt: string, aspect: optional(oneOf("square", "wide")) }),
  chart,
  breakdown: shape({
    items: arrayOf(tonedAmount, true),
    total: optional(number),
    format: optional(string),
    variant: optional(oneOf("bar", "ring")),
  }),
  list: shape({
    variant: optional(oneOf("rows", "check")),
    max: optional(number),
    items: arrayOf(
      shape({
        title: string,
        subtitle: optional(string),
        href: optional(string),
        lead: optional(
          shape({
            kind: oneOf("icon", "avatar", "image", "rank", "check", "dot"),
            value: optional(leadValue),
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
      }),
      true
    ),
  }),
  timeline: shape({
    variant: withDefault(oneOf("steps", "agenda"), "steps"),
    entries: arrayOf(
      shape({
        title: string,
        time: optional(string),
        end: optional(string),
        detail: optional(string),
        state: optional(oneOf("done", "current", "upcoming", "failed")),
        tag: optional(string),
        people: optional(arrayOf(shape({ name: text, image: optional(string) }), true)),
      }),
      true
    ),
  }),
  gallery: shape({
    columns: optional(oneOf(2, 3)),
    max: optional(number),
    items: arrayOf(
      shape({
        image: string,
        title: string,
        subtitle: optional(string),
        badge: optional(badge),
        meta: optional(arrayOf(string)),
        href: optional(string),
      }),
      true
    ),
  }),
  draft: shape({
    kind: withDefault(oneOf("email", "post", "message"), "message"),
    body: string,
    fields: optional(arrayOf(shape(textPair), true)),
    variants: optional(arrayOf(shape({ id: string, label: text, body: string }), true)),
  }),
  sources: shape({
    items: arrayOf(
      shape({ id: string, title: text, site: text, url: string, date: optional(string) }),
      true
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
      }),
      true
    ),
  }),
} satisfies Record<Exclude<BlockNodeType, "actions">, Decode>;

/** Map position-based rows to the same keys as the rendered column headers. */
function positionalRow(value: unknown, keys: readonly string[]): unknown {
  if (!Array.isArray(value)) return value;
  // The parser can omit an unresolved reference. A short row has no reliable column mapping.
  if (value.length !== keys.length) return INVALID;
  const cells = Object.fromEntries(
    keys.flatMap((key, index) => {
      const cell: unknown = value[index];
      return cell === null || cell === undefined ? [] : [[key, cell]];
    })
  );
  return { cells };
}

function normalizeTable(props: unknown, partial: boolean): unknown {
  if (!isRecord(props) || !Array.isArray(props.columns) || !Array.isArray(props.rows)) {
    return INVALID;
  }
  const columns: unknown[] = [];
  const keys: string[] = [];
  for (const [index, column] of props.columns.entries()) {
    const name = text(column, partial);
    const normalized = tableColumn(
      name === INVALID ? column : { key: `column-${index}`, label: name },
      partial
    );
    if (!isRecord(normalized) || typeof normalized.key !== "string") return INVALID;
    columns.push(normalized);
    keys.push(normalized.key);
  }
  if (new Set(keys).size !== keys.length) return INVALID;

  const rows: unknown[] = [];
  let highlight: number | undefined;
  for (const [index, row] of props.rows.entries()) {
    if (row === undefined) continue;
    const decoded = tableRow(positionalRow(row, keys), partial);
    if (decoded === INVALID) continue;
    if (props.highlight === index) highlight = rows.length;
    rows.push(decoded);
  }
  if (!partial && rows.length === 0 && props.rows.some(row => row !== undefined)) return INVALID;
  const totals = tableRow(positionalRow(props.totals, keys), partial);
  return {
    columns,
    rows,
    ...(totals === INVALID ? {} : { totals }),
    ...(highlight === undefined ? {} : { highlight }),
  };
}

export function validatedBuiltinProps(
  type: Exclude<BlockNodeType, "actions">,
  props: Record<string, unknown>,
  partial: boolean
): Record<string, unknown> | null {
  const result = builtins[type](props, partial);
  return isRecord(result) ? result : null;
}
