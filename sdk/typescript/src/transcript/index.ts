import type { JSONValue } from "../base-types.js";
import type {
  Action,
  BadgeProps,
  MetadataItem,
  NodeOf,
  TranscriptBlock,
  TranscriptNode,
  TranscriptNodeProps,
} from "./types.js";

export * from "./types.js";
export type { ComponentHandler } from "../extension-components.js";
export type {
  ComponentContext,
  ComponentRenderRequest,
  TranscriptComponent,
  TranscriptConfig,
} from "../generated/contracts.js";

export function block(root: TranscriptNode): TranscriptBlock {
  return { block: "v1", root };
}

export function card(
  props: TranscriptNodeProps["card"],
  children?: readonly TranscriptNode[]
): NodeOf<"card"> {
  return { type: "card", props, ...(children?.length ? { children } : {}) };
}

export function stack(
  props: TranscriptNodeProps["stack"],
  children?: readonly TranscriptNode[]
): NodeOf<"stack"> {
  return { type: "stack", props, ...(children?.length ? { children } : {}) };
}

export function text(
  content: string,
  options: Omit<TranscriptNodeProps["text"], "content"> = {}
): NodeOf<"text"> {
  return { type: "text", props: { ...options, content } };
}

export function markdown(content: string): NodeOf<"markdown"> {
  return { type: "markdown", props: { content } };
}

export function badge(
  label: string,
  options: Partial<Pick<BadgeProps, "tone">> = {}
): NodeOf<"badge"> {
  return { type: "badge", props: { label, tone: options.tone ?? "neutral" } };
}

export function metadata(items: readonly MetadataItem[]): NodeOf<"metadata"> {
  return { type: "metadata", props: { items } };
}

export function table(props: TranscriptNodeProps["table"]): NodeOf<"table"> {
  return { type: "table", props };
}

export function stat(props: TranscriptNodeProps["stat"]): NodeOf<"stat"> {
  return { type: "stat", props };
}

export function progress(props: TranscriptNodeProps["progress"]): NodeOf<"progress"> {
  return { type: "progress", props };
}

export function image(props: TranscriptNodeProps["image"]): NodeOf<"image"> {
  return { type: "image", props };
}

export function actions(items: readonly Action[]): NodeOf<"actions"> {
  return { type: "actions", props: { items } };
}

export function chart(props: TranscriptNodeProps["chart"]): NodeOf<"chart"> {
  return { type: "chart", props };
}

export function breakdown(props: TranscriptNodeProps["breakdown"]): NodeOf<"breakdown"> {
  return { type: "breakdown", props };
}

export function list(props: TranscriptNodeProps["list"]): NodeOf<"list"> {
  return { type: "list", props };
}

export function timeline(props: TranscriptNodeProps["timeline"]): NodeOf<"timeline"> {
  return { type: "timeline", props };
}

export function gallery(props: TranscriptNodeProps["gallery"]): NodeOf<"gallery"> {
  return { type: "gallery", props };
}

export function draft(props: TranscriptNodeProps["draft"]): NodeOf<"draft"> {
  return { type: "draft", props };
}

export function sources(props: TranscriptNodeProps["sources"]): NodeOf<"sources"> {
  return { type: "sources", props };
}

export function choice(props: TranscriptNodeProps["choice"]): NodeOf<"choice"> {
  return { type: "choice", props };
}

export function link(id: string, title: string, url: string): Extract<Action, { kind: "url" }> {
  return { id, title, kind: "url", url };
}

export function copy(
  id: string,
  title: string,
  content: string
): Extract<Action, { kind: "copy" }> {
  return { id, title, kind: "copy", content };
}

export function navigate(
  id: string,
  title: string,
  app: string
): Extract<Action, { kind: "navigate" }> {
  return { id, title, kind: "navigate", app };
}

export function promptSession(
  id: string,
  title: string,
  content: string
): Extract<Action, { kind: "prompt_session" }> {
  return { id, title, kind: "prompt_session", content };
}

export function toolAction(
  id: string,
  title: string,
  tool: string,
  input: Record<string, JSONValue> = {}
): Extract<Action, { kind: "tool" }> {
  return { id, title, kind: "tool", tool, input };
}
