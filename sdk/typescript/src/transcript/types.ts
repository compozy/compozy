import type { JSONValue } from "../base-types.js";
import type { TranscriptNodeType } from "../generated/contracts.js";

export type Tone = "neutral" | "info" | "success" | "warning" | "danger";
export type TextTone = "default" | "muted" | "success" | "warning" | "danger";
export type Format =
  | "number"
  | "compact"
  | `currency:${Uppercase<string>}`
  | "percent"
  | "duration"
  | "date";
export type GoodWhen = "up" | "down";
export type MeterVariant = "bar" | "ring";

export interface BadgeProps {
  label: string;
  tone: Tone;
}
export interface LabelValue {
  label: string;
  value: string;
}
export interface MeterItem {
  label: string;
  value: number;
  tone?: Tone;
}
export interface MetadataItem extends LabelValue {
  image?: string;
  icon?: string;
}
export type ColumnKind =
  | "text"
  | "number"
  | "delta"
  | "badge"
  | "bar"
  | "sparkline"
  | "person"
  | "link"
  | "date";
export interface TableColumn {
  key: string;
  label: string;
  align?: "left" | "right" | "center";
  kind?: ColumnKind;
  format?: Format;
}
export type TableCell =
  | string
  | number
  | readonly number[]
  | { text: string; tone: Tone }
  | { text: string; image?: string }
  | { text: string; url: string };
export interface TableRow {
  cells: Readonly<Record<string, TableCell>>;
}
export interface ChartSeries {
  label: string;
  values: readonly (number | null)[];
  previous?: readonly (number | null)[];
  tone?: Tone;
}
export interface ListItem {
  title: string;
  subtitle?: string;
  lead?: {
    kind: "icon" | "avatar" | "image" | "rank" | "check" | "dot";
    value?: string | number;
    tone?: Tone;
  };
  trailing?: {
    kind: "text" | "value" | "delta" | "badge";
    value: string | number;
    format?: Format;
    tone?: Tone;
  };
  href?: string;
}
export interface TimelineEntry {
  time?: string;
  end?: string;
  title: string;
  detail?: string;
  state?: "done" | "current" | "upcoming" | "failed";
  tag?: string;
  people?: readonly { name: string; image?: string }[];
}
export interface GalleryItem {
  image: string;
  title: string;
  subtitle?: string;
  badge?: BadgeProps;
  meta?: readonly string[];
  href?: string;
}
export interface DraftVariant {
  id: string;
  label: string;
  body: string;
}
export interface SourceItem {
  id: string;
  title: string;
  site: string;
  url: string;
  date?: string;
}
export interface ChoiceOption {
  id: string;
  title: string;
  summary?: string;
  recommended?: boolean;
}

interface ActionAppearance {
  id: string;
  title: string;
  icon?: string;
  primary?: boolean;
  destructive?: boolean;
}

export type Action = ActionAppearance &
  (
    | { kind: "tool"; tool: string; input: Record<string, JSONValue> }
    | { kind: "url"; url: string }
    | { kind: "copy"; content: string }
    | { kind: "navigate"; app: string }
    | { kind: "prompt_session"; content: string }
    | { kind: "handler"; handler: string }
  );
export type { Action as TranscriptAction };

interface Overflow {
  overflow?: number;
}

export interface TranscriptNodeProps {
  card: { title?: string; subtitle?: string; icon?: string; badge?: BadgeProps };
  stack: { direction: "horizontal" | "vertical"; gap: "sm" | "md" | "lg"; columns?: 2 | 3 | 4 };
  text: { content: string; tone?: TextTone; weight?: "regular" | "medium"; variant?: "callout" };
  markdown: { content: string };
  badge: BadgeProps;
  metadata: Overflow & { items: readonly MetadataItem[] };
  table: Overflow & {
    columns: readonly TableColumn[];
    rows: readonly TableRow[];
    totals?: TableRow;
    highlight?: number;
  };
  stat: Overflow & {
    label: string;
    previous?: number;
    goodWhen?: GoodWhen;
    delta?: string;
    tone?: Tone;
    spark?: readonly number[];
    size?: "md" | "hero";
    icon?: string;
    caption?: string;
  } & ({ value: string; format?: Format } | { value: number; format: Format });
  progress: Overflow & {
    value: number | null;
    label?: string;
    tone?: Tone;
    segments?: readonly MeterItem[];
    variant?: MeterVariant;
    warnAt?: number;
  };
  image: { url: string; alt: string; aspect?: "square" | "wide" };
  actions: { items: readonly Action[] };
  chart: {
    kind: "line" | "area" | "bar" | "stacked" | "sparkline" | "heatmap";
    labels: readonly string[];
    series: readonly ChartSeries[];
    format?: Format;
    limit?: LabelValueNumber;
    caption?: string;
    height?: "sm" | "md";
  };
  breakdown: Overflow & {
    items: readonly MeterItem[];
    total?: number;
    format?: Format;
    variant?: MeterVariant;
  };
  list: Overflow & { variant?: "rows" | "check"; items: readonly ListItem[]; max?: number };
  timeline: Overflow & { variant: "steps" | "agenda"; entries: readonly TimelineEntry[] };
  gallery: Overflow & { columns?: 2 | 3; items: readonly GalleryItem[]; max?: number };
  draft: {
    kind: "email" | "post" | "message";
    fields?: readonly LabelValue[];
    body: string;
    variants?: readonly DraftVariant[];
  };
  sources: Overflow & { items: readonly SourceItem[] };
  choice: { question: string; options: readonly ChoiceOption[] };
}

interface LabelValueNumber {
  label: string;
  value: number;
}

type ContainerType = "card" | "stack";
export type NodeOf<K extends TranscriptNodeType> = {
  type: K;
  id?: string;
  props: TranscriptNodeProps[K];
} & (K extends ContainerType ? { children?: readonly TranscriptNode[] } : { children?: never });

export type TranscriptNode = { [K in TranscriptNodeType]: NodeOf<K> }[TranscriptNodeType];
export type { TranscriptNodeType };
export interface TranscriptBlock {
  block: "v1";
  root: TranscriptNode;
  footer?: string;
}
export type { TranscriptBlock as Block, TranscriptNode as Node };

export type CardNode = NodeOf<"card">;
export type StackNode = NodeOf<"stack">;
export type TextNode = NodeOf<"text">;
export type MarkdownNode = NodeOf<"markdown">;
export type BadgeNode = NodeOf<"badge">;
export type MetadataNode = NodeOf<"metadata">;
export type TableNode = NodeOf<"table">;
export type StatNode = NodeOf<"stat">;
export type ProgressNode = NodeOf<"progress">;
export type ImageNode = NodeOf<"image">;
export type ActionsNode = NodeOf<"actions">;
export type ChartNode = NodeOf<"chart">;
export type BreakdownNode = NodeOf<"breakdown">;
export type ListNode = NodeOf<"list">;
export type TimelineNode = NodeOf<"timeline">;
export type GalleryNode = NodeOf<"gallery">;
export type DraftNode = NodeOf<"draft">;
export type SourcesNode = NodeOf<"sources">;
export type ChoiceNode = NodeOf<"choice">;

export interface ComponentRenderResponse {
  block: TranscriptBlock;
}
