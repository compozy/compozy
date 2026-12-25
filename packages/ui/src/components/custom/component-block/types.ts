/**
 * `TranscriptBlock v1`: the closed node vocabulary that extensions and agents send to the
 * transcript. The shapes match the "Built-in node reference" in the transcript-components
 * `_dx.md` contract. The daemon validates and truncates blocks before they reach the renderer,
 * so the renderer stays defensive but never re-validates.
 */
import type { ReactNode } from "react";

export type BlockTone = "neutral" | "info" | "success" | "warning" | "danger";
export type TextTone = "default" | "muted" | "success" | "warning" | "danger";
/** `number | compact | currency:<ISO 4217> | percent | duration | date`. */
export type BlockNumberFormat = string;
export type GoodWhen = "up" | "down";
/** A CompozyOS icon token, such as `issue`, `clock`, or `github`. Unknown tokens render nothing. */
export type BlockIconToken = string;

export type ActionKind = "tool" | "url" | "copy" | "navigate" | "prompt_session" | "handler";

export interface BlockAction {
  id: string;
  title: string;
  icon?: BlockIconToken;
  primary?: boolean;
  destructive?: boolean;
  kind: ActionKind;
  tool?: string;
  input?: Record<string, unknown>;
  url?: string;
  content?: string;
  app?: string;
  handler?: string;
}

/** Truncation count the daemon adds when it caps an array. */
interface Overflow {
  overflow?: number;
}

interface NodeBase {
  id?: string;
}

export interface CardNode extends NodeBase {
  type: "card";
  props: {
    title?: string;
    subtitle?: string;
    icon?: BlockIconToken;
    badge?: { label: string; tone: BlockTone };
  };
  children?: BlockNode[];
}

export interface StackNode extends NodeBase {
  type: "stack";
  props: {
    direction: "vertical" | "horizontal";
    gap: "sm" | "md" | "lg";
    columns?: 2 | 3 | 4;
  };
  children?: BlockNode[];
}

export interface TextNode extends NodeBase {
  type: "text";
  props: {
    content: string;
    tone?: TextTone;
    weight?: "regular" | "medium";
    variant?: "callout";
  };
}

export interface MarkdownNode extends NodeBase {
  type: "markdown";
  props: { content: string };
}

export interface BadgeNode extends NodeBase {
  type: "badge";
  props: { label: string; tone: BlockTone };
}

export interface MetadataItem {
  label: string;
  value: string;
  /** `https:` URL shown as a small avatar before the value. */
  image?: string;
  icon?: BlockIconToken;
}

export interface MetadataNode extends NodeBase {
  type: "metadata";
  props: { items: MetadataItem[] } & Overflow;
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
  align?: "start" | "end" | "left" | "right" | "center";
  kind?: TableColumnKind;
  format?: BlockNumberFormat;
}

export type TableCell =
  | string
  | number
  | number[]
  | { text: string; tone?: BlockTone }
  | { text: string; image?: string }
  | { text: string; url: string };

export interface TableRow {
  cells: Record<string, TableCell>;
}

export interface TableNode extends NodeBase {
  type: "table";
  props: {
    columns: TableColumn[];
    rows: TableRow[];
    totals?: TableRow;
    highlight?: number;
  } & Overflow;
}

export interface StatNode extends NodeBase {
  type: "stat";
  props: {
    label: string;
    value: string | number;
    format?: BlockNumberFormat;
    previous?: number;
    goodWhen?: GoodWhen;
    delta?: string;
    tone?: BlockTone;
    spark?: number[];
    size?: "md" | "hero";
    icon?: BlockIconToken;
    caption?: string;
  };
}

export interface ProgressSegment {
  label: string;
  value: number;
  tone?: BlockTone;
}

export interface ProgressNode extends NodeBase {
  type: "progress";
  props: {
    value: number | null;
    label?: string;
    tone?: BlockTone;
    segments?: ProgressSegment[];
    variant?: "bar" | "ring";
    warnAt?: number;
  };
}

export interface ImageNode extends NodeBase {
  type: "image";
  props: { url: string; alt: string; aspect?: "square" | "wide" };
}

export interface ActionsNode extends NodeBase {
  type: "actions";
  props: { items: BlockAction[] };
}

export type ChartNodeKind = "line" | "area" | "bar" | "stacked" | "sparkline" | "heatmap";

export interface ChartNodeSeries {
  label: string;
  values: (number | null)[];
  previous?: (number | null)[];
  tone?: BlockTone;
}

export interface ChartNode extends NodeBase {
  type: "chart";
  props: {
    kind: ChartNodeKind;
    labels: string[];
    series: ChartNodeSeries[];
    format?: BlockNumberFormat;
    limit?: { value: number; label: string };
    caption?: string;
    height?: "sm" | "md";
  } & Overflow;
}

export interface BreakdownItem {
  label: string;
  value: number;
  tone?: BlockTone;
}

export interface BreakdownNode extends NodeBase {
  type: "breakdown";
  props: {
    items: BreakdownItem[];
    total?: number;
    format?: BlockNumberFormat;
    variant?: "bar" | "ring";
  } & Overflow;
}

export interface ListLead {
  kind: "icon" | "avatar" | "image" | "rank" | "check" | "dot";
  value?: string | number | boolean;
  tone?: BlockTone;
}

export interface ListTrailing {
  kind: "text" | "value" | "delta" | "badge";
  value: string | number;
  format?: BlockNumberFormat;
  tone?: BlockTone;
}

export interface ListItem {
  title: string;
  subtitle?: string;
  lead?: ListLead;
  trailing?: ListTrailing;
  href?: string;
}

export interface ListNode extends NodeBase {
  type: "list";
  props: { variant?: "rows" | "check"; items: ListItem[]; max?: number } & Overflow;
}

export type TimelineState = "done" | "current" | "upcoming" | "failed";

export interface TimelinePerson {
  name: string;
  image?: string;
}

export interface TimelineEntry {
  time?: string;
  end?: string;
  title: string;
  detail?: string;
  state?: TimelineState;
  tag?: string;
  people?: TimelinePerson[];
}

export interface TimelineNode extends NodeBase {
  type: "timeline";
  props: { variant: "steps" | "agenda"; entries: TimelineEntry[] } & Overflow;
}

export interface GalleryItem {
  image: string;
  title: string;
  subtitle?: string;
  badge?: { label: string; tone: BlockTone };
  meta?: string[];
  href?: string;
}

export interface GalleryNode extends NodeBase {
  type: "gallery";
  props: { columns?: 2 | 3; items: GalleryItem[]; max?: number } & Overflow;
}

export interface DraftVariant {
  id: string;
  label: string;
  body: string;
}

export interface DraftNode extends NodeBase {
  type: "draft";
  props: {
    kind: "email" | "post" | "message";
    fields?: { label: string; value: string }[];
    body: string;
    variants?: DraftVariant[];
  };
}

export interface SourceItem {
  id: string;
  title: string;
  site: string;
  url: string;
  date?: string;
}

export interface SourcesNode extends NodeBase {
  type: "sources";
  props: { items: SourceItem[] } & Overflow;
}

export interface ChoiceOption {
  id: string;
  title: string;
  summary?: string;
  recommended?: boolean;
}

export interface ChoiceNode extends NodeBase {
  type: "choice";
  props: { question: string; options: ChoiceOption[] };
}

export type BlockNode =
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

export type BlockNodeType = BlockNode["type"];

export interface TranscriptBlock {
  block: "v1";
  root: BlockNode;
  /** Daemon-set provenance line, for example "From Linear". */
  footer?: string;
}

export type ExtensionStatus = "active" | "inactive" | "removed";

/** Who rendered the block. The host resolves it; the extension never sets it. */
export interface ComponentProvenance {
  extensionTitle: string;
  status?: ExtensionStatus;
  /** Extension mark (icon or logo). Falls back to the block's card icon. */
  mark?: ReactNode;
  version?: string;
  componentId?: string;
  description?: string;
  /** Tool that produced the block, shown as "from `tool`" under the title. */
  toolName?: string;
  sourceUrl?: string;
  sourceLabel?: string;
}

export type ComponentLiveState =
  | { status: "none" }
  | { status: "connected" }
  | { status: "paused" }
  | { status: "closed"; updatedLabel: string };

/** What the renderer knows about an action press beyond the action itself. */
export interface BlockActionContext {
  /** The draft variant the operator picked, set when the action content is `$active_draft`. */
  draftVariant?: string;
}

/** Runs a `tool`, `navigate`, `prompt_session`, or `handler` action for the host. */
export type BlockActionHandler = (action: BlockAction, context: BlockActionContext) => void;

/**
 * The host action wiring of one block: who runs actions, which ones it can run, the pending or
 * resolved feedback, and where a `choice` option goes.
 */
export interface ComponentBlockActionProps {
  /** Fetch a public image through the host without credentials or a referrer. */
  loadImage?: (url: string, signal: AbortSignal) => Promise<Blob>;
  /**
   * Runs `tool`, `navigate`, `prompt_session`, and `handler` actions. `url` and `copy` actions run
   * in the renderer. `copy`/`prompt_session` content of `$active_draft` arrives already resolved.
   */
  onAction?: BlockActionHandler;
  /** Action kinds the host can run here. Others are not shown. Defaults to `url` and `copy`. */
  availableActionKinds?: readonly ActionKind[];
  /**
   * Ids of the host-run actions the daemon allows now. When set, a `tool`, `navigate`,
   * `prompt_session`, or `handler` action shows only if its id is in the list.
   */
  availableActionIds?: readonly string[];
  actionFeedback?: ComponentActionFeedback;
  /** Sends a picked `choice` option. Without it, `choice` options are static rows. */
  onChoose?: (option: ChoiceOption) => void;
}

export type ComponentActionFeedback =
  | { status: "idle" }
  | { status: "pending"; actionId: string }
  | { status: "resolved"; actionId?: string; summary: string };

/** Error codes the daemon records when a component cannot render. */
export type ComponentBlockErrorCode =
  | "component_render_timeout"
  | "component_extension_unavailable"
  | "component_block_invalid"
  | "component_extension_inactive"
  | "component_render_interrupted";
