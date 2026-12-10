/**
 * Proposed TranscriptBlock v1 (expanded), operator decision pending.
 *
 * Extends the closed 11-node built-in vocabulary in `.compozy/tasks/transcript-components/_dx.md`
 * with the generic data, chart, list, timeline, media, draft, citation, and decision nodes from
 * `visualization-map-v2.md` §2. Every card across screens 00–06 is rendered from these JSON trees
 * by one `ComponentBlockView` renderer.
 *
 * Preserved approved proposals from rounds 1–4:
 * 1. `metadata.items[].image` (`{ url: string; alt: string }`, plus optional `tone` and `icon`).
 * 2. `table.rows[].cells[key]` (`string | { text: string; tone?: TranscriptTone }`, extended with
 *    typed numeric, delta, sparkline, person, and link cells for spreadsheet-grade tables).
 */
import type {
  BreakdownNode,
  ChartNode,
  ChoiceNode,
  DraftNode,
  GalleryNode,
  ListNode,
  SourcesNode,
  TimelineNode,
} from "./types-viz";

export type {
  BreakdownItem,
  BreakdownNode,
  ChartKind,
  ChartNode,
  ChartSeries,
  ChoiceNode,
  ChoiceOption,
  DraftNode,
  DraftVariant,
  GalleryItem,
  GalleryNode,
  ListItemData,
  ListItemLead,
  ListItemTrailing,
  ListNode,
  SourceItem,
  SourcesNode,
  TimelineEntry,
  TimelineNode,
  TimelineState,
} from "./types-viz";

export type TranscriptTone = "neutral" | "info" | "success" | "warning" | "danger";
export type TextTone = "default" | "muted" | "success" | "warning" | "danger";
export type TextWeight = "regular" | "medium";
export type StackDirection = "vertical" | "horizontal";
export type StackGap = "sm" | "md" | "lg";
export type ImageAspect = "square" | "wide";

export type NumericFormat =
  | "number"
  | "compact"
  | "currency"
  | "currency:USD"
  | "currency:EUR"
  | "percent"
  | "duration"
  | "date"
  | "temp:C"
  | "temp:F";

export type GoodWhen = "up" | "down";

export type TranscriptIconToken =
  | "linear"
  | "github"
  | "sentry"
  | "sheets"
  | "stripe"
  | "meta"
  | "hubspot"
  | "aws"
  | "weather"
  | "calendar"
  | "shipping"
  | "buffer"
  | "places"
  | "issue"
  | "workflow"
  | "bug"
  | "release"
  | "check"
  | "clock"
  | "git-branch"
  | "git-pr"
  | "layers"
  | "shield"
  | "terminal"
  | "sparkles"
  | "activity"
  | "sun"
  | "moon"
  | "package"
  | "route"
  | "megaphone"
  | "coins"
  | "chart-bar"
  | "users"
  | "user"
  | "mail"
  | "file-text"
  | "globe"
  | "star"
  | "compass"
  | "briefcase"
  | "target"
  | "bookmark"
  | "alert"
  | "info"
  | "send"
  | "zap"
  | "scale"
  | "tag";

export type TranscriptActionKind =
  | "tool"
  | "url"
  | "copy"
  | "navigate"
  | "prompt_session"
  | "handler";

export interface TranscriptAction {
  id: string;
  title: string;
  icon?: TranscriptIconToken;
  primary?: boolean;
  destructive?: boolean;
  kind: TranscriptActionKind;
  tool?: string;
  input?: Record<string, unknown>;
  url?: string;
  content?: string;
  app?: string;
  handler?: string;
}

export interface CardBadgeProps {
  label: string;
  tone?: TranscriptTone;
}

export interface CardNode {
  type: "card";
  id?: string;
  props: {
    title?: string;
    subtitle?: string;
    icon?: TranscriptIconToken;
    badge?: CardBadgeProps;
  };
  children?: readonly TranscriptNode[];
}

export interface StackNode {
  type: "stack";
  id?: string;
  props: {
    direction?: StackDirection;
    gap?: StackGap;
    columns?: 1 | 2 | 3 | 4;
  };
  children?: readonly TranscriptNode[];
}

export interface TextNode {
  type: "text";
  id?: string;
  props: {
    content: string;
    tone?: TextTone;
    weight?: TextWeight;
    variant?: "body" | "callout";
    icon?: TranscriptIconToken;
  };
}

export interface MarkdownNode {
  type: "markdown";
  id?: string;
  props: {
    content: string;
    truncated?: boolean;
  };
}

export interface BadgeNode {
  type: "badge";
  id?: string;
  props: {
    label: string;
    tone?: TranscriptTone;
  };
}

export interface MetadataItem {
  label: string;
  value: string;
  tone?: TextTone;
  icon?: TranscriptIconToken;
  image?: {
    url: string;
    alt: string;
  };
}

export interface MetadataNode {
  type: "metadata";
  id?: string;
  props: {
    items: readonly MetadataItem[];
  };
}

export type TableColumnKind =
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
  kind?: TableColumnKind;
  format?: NumericFormat;
  goodWhen?: GoodWhen;
}

export type TableCellValue =
  | string
  | number
  | {
      readonly text: string;
      readonly tone?: TranscriptTone;
    }
  | {
      readonly value: number;
      readonly previous?: number;
      readonly format?: NumericFormat;
      readonly tone?: TranscriptTone;
      readonly share?: number;
    }
  | {
      readonly values: readonly number[];
      readonly labels?: readonly string[];
      readonly tone?: TranscriptTone;
    }
  | {
      readonly name: string;
      readonly image?: string;
      readonly subtitle?: string;
    }
  | {
      readonly label: string;
      readonly url: string;
    };

export interface TableRowData {
  id?: string;
  cells: Readonly<Record<string, TableCellValue>>;
}

export interface TableNode {
  type: "table";
  id?: string;
  props: {
    columns: readonly TableColumn[];
    rows: readonly TableRowData[];
    totals?: Readonly<Record<string, TableCellValue>>;
    highlight?: string;
    copyable?: boolean;
    visibleRows?: number;
  };
}

export interface StatNode {
  type: "stat";
  id?: string;
  props: {
    label: string;
    value: string | number;
    format?: NumericFormat;
    unit?: string;
    previous?: number;
    goodWhen?: GoodWhen;
    delta?: string;
    deltaLabel?: string;
    spark?: readonly number[];
    sparkLabels?: readonly string[];
    size?: "md" | "hero";
    icon?: TranscriptIconToken;
    caption?: string;
    tone?: TranscriptTone;
  };
}

export interface ProgressSegment {
  label: string;
  value: number;
  tone?: TranscriptTone;
}

export interface ProgressNode {
  type: "progress";
  id?: string;
  props: {
    value: number | null;
    label?: string;
    caption?: string;
    tone?: TranscriptTone;
    segments?: readonly ProgressSegment[];
    total?: number;
    unit?: string;
    format?: NumericFormat;
    variant?: "bar" | "ring";
    warnAt?: number;
  };
}

export interface ImageNode {
  type: "image";
  id?: string;
  props: {
    url?: string;
    alt: string;
    aspect?: ImageAspect;
  };
}

export interface ActionsNode {
  type: "actions";
  id?: string;
  props: {
    items: readonly TranscriptAction[];
  };
}

export type TranscriptNode =
  | CardNode
  | StackNode
  | TextNode
  | MarkdownNode
  | BadgeNode
  | MetadataNode
  | TableNode
  | StatNode
  | ProgressNode
  | ImageNode
  | ActionsNode
  | ChartNode
  | BreakdownNode
  | ListNode
  | TimelineNode
  | GalleryNode
  | DraftNode
  | SourcesNode
  | ChoiceNode;

export interface TranscriptBlock {
  block: "v1";
  root: TranscriptNode;
  footer?: string;
}

export type ExtensionLifecycleStatus = "active" | "inactive" | "removed";

export interface ComponentProvenance {
  extensionId: string;
  extensionTitle: string;
  extensionVersion: string;
  status: ExtensionLifecycleStatus;
  componentId: string;
  description?: string;
  sourceToolName?: string;
  sourceUrl?: string;
  sourceLabel?: string;
}

export type ComponentLiveState =
  | { status: "none" }
  | { status: "connected" }
  | { status: "paused" }
  | { status: "closed"; updatedLabel: string; updatedIso?: string };

export type ComponentActionFeedback =
  | { status: "idle" }
  | { status: "pending"; actionId: string }
  | { status: "resolved"; actionId?: string; summary: string; timestamp?: string };

export type ComponentFailureReason =
  | "timeout"
  | "invalid"
  | "unavailable"
  | "disabled"
  | "interrupted";
