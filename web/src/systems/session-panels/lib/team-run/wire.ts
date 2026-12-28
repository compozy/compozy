/** Small readers of the panel tree. Only the mappers of the team model use them. */
import type { PanelBlock, PanelCause, PanelTab } from "../../types";
import type {
  TeamCause,
  TeamCauseCode,
  TeamGroupKind,
  TeamSpanKind,
  TeamTabId,
  TeamText,
  WorkState,
} from "./types";

export interface WireContext {
  /** The program answers the event `part`. Without it, no reference reaches a view. */
  parts: boolean;
}

export function partRef(ref: string | undefined, { parts }: WireContext): string | undefined {
  return parts && ref ? ref : undefined;
}

/** Epoch ms of a wire time, or nothing for a text that is not a time. */
export function timeOf(value: string | undefined | null): number | undefined {
  if (!value) return undefined;
  const at = Date.parse(value);
  return Number.isFinite(at) ? at : undefined;
}

export function countOf(value: unknown): number | undefined {
  return typeof value === "number" && Number.isFinite(value) ? value : undefined;
}

export const LIST_BLOCKS: ReadonlySet<string> = new Set(["list"]);

/** A role names the purpose of a block. A block of another type cannot fill it. */
export function blocksOf(
  blocks: readonly PanelBlock[] | undefined,
  role: string,
  types: ReadonlySet<string>
): readonly PanelBlock[] {
  return blocks?.filter(block => block.role === role && types.has(block.type ?? "")) ?? [];
}

export function blockOf(
  blocks: readonly PanelBlock[] | undefined,
  role: string,
  type: string
): PanelBlock | undefined {
  return blocks?.find(block => block.role === role && block.type === type);
}

const REQUIRED_BLOCK: Record<TeamTabId, { role: string; type: string }> = {
  overview: { role: "tasks", type: "progress" },
  activity: { role: "entries", type: "timeline" },
  messages: { role: "feed", type: "feed" },
  members: { role: "team", type: "list" },
};

export function isTeamTabId(id: string): id is TeamTabId {
  return Object.hasOwn(REQUIRED_BLOCK, id);
}

/** Without its required block, a tab uses the standard renderer. */
export function hasTeamBlocks(id: TeamTabId, tab: PanelTab): boolean {
  const { role, type } = REQUIRED_BLOCK[id];
  return blockOf(tab.blocks, role, type) !== undefined;
}

export function textOf(
  source: { text?: string; truncated?: boolean; part?: string },
  context: WireContext
): TeamText {
  return {
    text: source.text ?? "",
    truncated: source.truncated ?? false,
    part: partRef(source.part, context),
  };
}

const WORK_STATES: ReadonlySet<string> = new Set<WorkState>([
  "needs_you",
  "failed",
  "working",
  "waiting",
  "idle",
  "ready",
  "finished",
  "closed",
  "restarting",
]);

/** `absent` is the state of a row without a status. A status that this Web does not know is `unknown`. */
export function workStateOf(status: string | undefined, absent: WorkState = "idle"): WorkState {
  if (!status) return absent;
  return WORK_STATES.has(status) ? (status as WorkState) : "unknown";
}

const GROUP_KINDS: ReadonlySet<string> = new Set<TeamGroupKind>([
  "research",
  "build",
  "review",
  "check",
  "docs",
  "design",
  "mobile",
  "other",
]);

export function groupKindOf(kind: string | undefined): TeamGroupKind | undefined {
  return kind && GROUP_KINDS.has(kind) ? (kind as TeamGroupKind) : undefined;
}

const CAUSE_CODES: ReadonlySet<string> = new Set<TeamCauseCode>([
  "rate_limited",
  "sign_in",
  "crashed",
  "stopped_by_you",
  "stopped_by_lead",
  "unknown",
]);

export function causeOf(cause: PanelCause | undefined | null): TeamCause | undefined {
  if (!cause) return undefined;
  return {
    code: CAUSE_CODES.has(cause.code) ? (cause.code as TeamCauseCode) : "unknown",
    until: timeOf(cause.until),
    detail: cause.detail || undefined,
  };
}

const SPAN_KIND: Readonly<Record<string, TeamSpanKind>> = {
  waiting: "wait",
  wait: "wait",
  needs_you: "needs_you",
  failed: "failed",
  error: "failed",
};

export function spanKindOf(status: string | undefined): TeamSpanKind {
  return (status && SPAN_KIND[status]) || "work";
}
