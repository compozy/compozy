import type {
  BadgeProps as BadgeNodeProps,
  TranscriptNodeProps,
} from "@compozy/extension-sdk/transcript";
import type { JSONValue } from "@compozy/extension-sdk";
import { createElement } from "react";
import type { ReactElement, ReactNode } from "react";

/** An optional node `id`. The block keeps it, so a frame patch can address the node. */
interface NodeID {
  id?: string;
}

type TextChildren = string | number | readonly (string | number)[];

export type CardProps = TranscriptNodeProps["card"] & NodeID & { children?: ReactNode };
export type StackProps = TranscriptNodeProps["stack"] & NodeID & { children?: ReactNode };
export type TextProps = Omit<TranscriptNodeProps["text"], "content"> &
  NodeID & { content?: string; children?: TextChildren };
export type MarkdownProps = NodeID & { content?: string; children?: TextChildren };
export type BadgeProps = Omit<BadgeNodeProps, "tone"> & NodeID & { tone?: BadgeNodeProps["tone"] };
export type MetadataProps = TranscriptNodeProps["metadata"] & NodeID;
export type TableProps = TranscriptNodeProps["table"] & NodeID;
export type StatProps = TranscriptNodeProps["stat"] & NodeID;
export type ProgressProps = TranscriptNodeProps["progress"] & NodeID;
export type ImageProps = TranscriptNodeProps["image"] & NodeID;
export type ChartProps = TranscriptNodeProps["chart"] & NodeID;
export type BreakdownProps = TranscriptNodeProps["breakdown"] & NodeID;
export type ListProps = TranscriptNodeProps["list"] & NodeID;
export type TimelineProps = TranscriptNodeProps["timeline"] & NodeID;
export type GalleryProps = TranscriptNodeProps["gallery"] & NodeID;
export type DraftProps = TranscriptNodeProps["draft"] & NodeID;
export type SourcesProps = TranscriptNodeProps["sources"] & NodeID;
export type ChoiceProps = TranscriptNodeProps["choice"] & NodeID;
export type ActionsProps = NodeID & { children?: ReactNode };

/** How an action looks. Without `id`, the block numbers actions in render order. */
export interface ActionAppearance {
  id?: string;
  title: string;
  icon?: string;
  primary?: boolean;
  destructive?: boolean;
}

/** A `handler` action. It runs in the extension and exists only while the card is live. */
export interface ActionProps extends ActionAppearance {
  onAction: (context: { signal: AbortSignal }) => void | Promise<void>;
}
export interface ActionOpenProps extends ActionAppearance {
  url: string;
}
export interface ActionCopyProps extends ActionAppearance {
  content: string;
}
export interface ActionToolProps extends ActionAppearance {
  tool: string;
  input?: Record<string, JSONValue>;
}
export interface ActionOpenAppProps extends ActionAppearance {
  app: string;
}
export interface ActionPromptSessionProps extends ActionAppearance {
  content: string;
}

export function Card({ children, ...props }: CardProps): ReactElement {
  return createElement("transcript-card", props, children);
}

export function Stack({ children, ...props }: StackProps): ReactElement {
  return createElement("transcript-stack", props, children);
}

export function Text({ children, ...props }: TextProps): ReactElement {
  return createElement("transcript-text", props, children);
}

export function Markdown({ children, ...props }: MarkdownProps): ReactElement {
  return createElement("transcript-markdown", props, children);
}

export function Badge({ tone = "neutral", ...props }: BadgeProps): ReactElement {
  return createElement("transcript-badge", { ...props, tone });
}

export function Metadata(props: MetadataProps): ReactElement {
  return createElement("transcript-metadata", props);
}

export function Table(props: TableProps): ReactElement {
  return createElement("transcript-table", props);
}

export function Stat(props: StatProps): ReactElement {
  return createElement<StatProps>("transcript-stat", props);
}

export function Progress(props: ProgressProps): ReactElement {
  return createElement("transcript-progress", props);
}

export function Image(props: ImageProps): ReactElement {
  return createElement("transcript-image", props);
}

export function Chart(props: ChartProps): ReactElement {
  return createElement("transcript-chart", props);
}

export function Breakdown(props: BreakdownProps): ReactElement {
  return createElement("transcript-breakdown", props);
}

export function List(props: ListProps): ReactElement {
  return createElement("transcript-list", props);
}

export function Timeline(props: TimelineProps): ReactElement {
  return createElement("transcript-timeline", props);
}

export function Gallery(props: GalleryProps): ReactElement {
  return createElement("transcript-gallery", props);
}

export function Draft(props: DraftProps): ReactElement {
  return createElement("transcript-draft", props);
}

export function Sources(props: SourcesProps): ReactElement {
  return createElement("transcript-sources", props);
}

export function Choice(props: ChoiceProps): ReactElement {
  return createElement("transcript-choice", props);
}

export function Actions({ children, ...props }: ActionsProps): ReactElement {
  return createElement("transcript-actions", props, children);
}

function ActionRoot(props: ActionProps): ReactElement {
  return createElement("transcript-action", props);
}

function ActionOpen({ url, ...props }: ActionOpenProps): ReactElement {
  return createElement("transcript-action", { ...props, action: { kind: "url", url } });
}

function ActionCopy({ content, ...props }: ActionCopyProps): ReactElement {
  return createElement("transcript-action", { ...props, action: { kind: "copy", content } });
}

function ActionTool({ tool, input = {}, ...props }: ActionToolProps): ReactElement {
  return createElement("transcript-action", { ...props, action: { kind: "tool", tool, input } });
}

function ActionOpenApp({ app, ...props }: ActionOpenAppProps): ReactElement {
  return createElement("transcript-action", { ...props, action: { kind: "navigate", app } });
}

function ActionPromptSession({ content, ...props }: ActionPromptSessionProps): ReactElement {
  return createElement("transcript-action", {
    ...props,
    action: { kind: "prompt_session", content },
  });
}

/**
 * One block action. `<Action onAction>` runs a handler in the extension while the card is live.
 * The variants are declarative: the daemon or the Web runs them from the snapshot or the frame.
 */
export const Action = Object.assign(ActionRoot, {
  Open: ActionOpen,
  Copy: ActionCopy,
  Tool: ActionTool,
  OpenApp: ActionOpenApp,
  PromptSession: ActionPromptSession,
});
