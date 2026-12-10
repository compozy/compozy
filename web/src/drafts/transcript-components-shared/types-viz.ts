/**
 * Expanded data-visualization, list, timeline, media, draft, citation, and decision node types
 * for `TranscriptBlock v1 (expanded)` (`visualization-map-v2.md` §2). Re-exported by `./types`.
 */
import type {
  CardBadgeProps,
  GoodWhen,
  NumericFormat,
  TextTone,
  TranscriptIconToken,
  TranscriptTone,
} from "./types";

export type ChartKind = "line" | "area" | "bar" | "stacked" | "sparkline" | "heatmap";

export interface ChartSeries {
  label: string;
  values: readonly (number | null)[];
  previous?: boolean;
  tone?: TranscriptTone;
}

export interface ChartNode {
  type: "chart";
  id?: string;
  props: {
    kind: ChartKind;
    labels: readonly string[];
    tooltipLabels?: readonly string[];
    series: readonly ChartSeries[];
    format?: NumericFormat;
    axisFormat?: NumericFormat;
    unit?: string;
    /** Start axis at zero (default `true`). Set `false` to zoom rates/averages. */
    zero?: boolean;
    limit?: { value: number; label: string };
    caption?: string;
    height?: number;
    emptyText?: string;
  };
}

export interface BreakdownItem {
  id?: string;
  label: string;
  value: number;
  tone?: TranscriptTone;
}

export interface BreakdownNode {
  type: "breakdown";
  id?: string;
  props: {
    items: readonly BreakdownItem[];
    total?: number;
    totalLabel?: string;
    previous?: number;
    delta?: number;
    goodWhen?: GoodWhen;
    format?: NumericFormat;
    unit?: string;
    variant?: "bar" | "ring";
    caption?: string;
  };
}

export type ListItemLead =
  | { kind: "icon"; icon: TranscriptIconToken; tone?: TranscriptTone }
  | { kind: "avatar"; name: string; image?: string }
  | { kind: "image"; url: string; alt: string }
  | { kind: "rank"; rank: number }
  | { kind: "check"; checked?: boolean }
  | { kind: "dot"; tone?: TranscriptTone };

export interface ListItemTrailing {
  text?: string;
  subtext?: string;
  value?: number;
  format?: NumericFormat;
  unit?: string;
  previous?: number;
  delta?: string;
  goodWhen?: GoodWhen;
  badge?: CardBadgeProps;
  tone?: TextTone;
}

export interface ListItemData {
  id?: string;
  title: string;
  subtitle?: string;
  checked?: boolean;
  lead?: ListItemLead;
  trailing?: ListItemTrailing;
  /** Optional relative bar share `0..1` rendered as a quiet ranked fill behind the row. */
  barShare?: number;
  href?: string;
}

export interface ListNode {
  type: "list";
  id?: string;
  props: {
    variant?: "rows" | "check";
    items: readonly ListItemData[];
    max?: number;
  };
}

export type TimelineState = "done" | "current" | "upcoming" | "failed";

export interface TimelineEntry {
  id?: string;
  time?: string;
  end?: string;
  title: string;
  detail?: string;
  state?: TimelineState;
  tag?: string | CardBadgeProps;
  avatars?: readonly { name: string; image?: string }[];
}

export interface TimelineNode {
  type: "timeline";
  id?: string;
  props: {
    variant: "steps" | "agenda";
    entries: readonly TimelineEntry[];
  };
}

export interface GalleryItem {
  id?: string;
  image: string;
  alt?: string;
  title: string;
  subtitle?: string;
  badge?: CardBadgeProps;
  meta?: readonly string[];
  href?: string;
}

export interface GalleryNode {
  type: "gallery";
  id?: string;
  props: {
    columns?: 2 | 3;
    items: readonly GalleryItem[];
    max?: number;
  };
}

export interface DraftVariant {
  id: string;
  label: string;
  body: string;
  fields?: readonly { label: string; value: string }[];
}

export interface DraftNode {
  type: "draft";
  id?: string;
  props: {
    kind: "email" | "post" | "message";
    fields: readonly { label: string; value: string }[];
    body: string;
    variants?: readonly DraftVariant[];
  };
}

export interface SourceItem {
  id: string;
  title: string;
  site: string;
  url?: string;
  date?: string;
  quote?: string;
  highlight?: readonly string[];
}

export interface SourcesNode {
  type: "sources";
  id?: string;
  props: {
    items: readonly SourceItem[];
    max?: number;
  };
}

export interface ChoiceOption {
  id: string;
  title: string;
  summary?: string;
  recommended?: boolean;
  /** Exact prompt text sent through the `prompt_session` confirmation flow when chosen. */
  prompt?: string;
}

export interface ChoiceNode {
  type: "choice";
  id?: string;
  props: {
    question: string;
    options: readonly ChoiceOption[];
  };
}
