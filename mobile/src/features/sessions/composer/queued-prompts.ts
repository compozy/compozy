import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_composer";

import type { QueuedInput } from "@/data/sessions";
import { pluralForm } from "@/lib/plural";

import { parseMoveArrival } from "../transcript/move-arrival";

export type QueueAction = "edit" | "steer" | "remove";

/** Who sent a message that the user did not write. */
export type QueueSource =
  | "monitor"
  | "session_reply"
  | "subagent"
  | "child_session"
  | "system"
  | "extension"
  | "another_session"
  /** Monitors that fired together. */
  | { monitors: number }
  /** Child sessions whose results wait as one message. */
  | { children: number }
  /** The title or the agent of a session. */
  | { name: string };

/** When the agent sees a message, or why it does not go out. */
export type QueueState =
  | "held_archived"
  | "held_provider"
  | "held"
  | "waiting_tool"
  | "after_turn"
  | "interrupting";

/** One message that waits for the running turn, as the row above the field shows it. */
export interface QueuedPrompt {
  /** The message ID when there is one. It joins the row with the prompt that the phone sent. */
  id: string;
  /** The ID of the queue routes. Null until the computer lists the message. */
  entryId: string | null;
  text: string;
  /** The first line with content, without its markdown marker. Null when no line has any. */
  preview: string | null;
  /** The message starts with a code block, so the preview is a line of code. */
  code: boolean;
  /** Null for a message of the user. */
  source: QueueSource | null;
  /** Null for the usual "after this turn". */
  state: QueueState | null;
  imageCount: number;
  /** What the computer accepts for this message. */
  actions: readonly QueueAction[];
}

type InputText = Pick<QueuedInput, "text">;

const FENCE = /^(?:`{3,}|~{3,})/;
/** Heading, quote, task box, bullet, and ordered number at the start of a line. */
const LINE_MARKER =
  /^(?:#{1,6}(?:\s+|$)|>\s?|- \[[ xX]\](?:\s+|$)|[-*+](?:\s+|$)|\d+[.)](?:\s+|$))/;

const WAKE_SOURCE: Record<string, QueueSource> = {
  monitor: "monitor",
  session_reply: "session_reply",
  subagent_wake: "subagent",
  session_child: "child_session",
  session_child_settled: "child_session",
};

/** One line of a message (web parity: `queued-prompt-preview.ts`). */
export function promptPreview({ text }: InputText): Pick<QueuedPrompt, "preview" | "code"> {
  const shown = parseMoveArrival(text)?.rest ?? text;
  const lines = shown.split(/\r?\n/).flatMap(line => line.trim() || []);
  const [first = "", ...rest] = lines;
  if (FENCE.test(first)) {
    return { code: true, preview: rest.find(line => !FENCE.test(line)) ?? null };
  }
  return { code: false, preview: first.replace(LINE_MARKER, "").trim() || null };
}

function wakeSource(input: QueuedInput): QueueSource | null {
  const wakes = input.coalesced_wakes ?? 0;
  if (wakes > 0) {
    return input.synthetic_kind === "session_child" ? { children: wakes } : { monitors: wakes };
  }
  if (input.synthetic_kind) return WAKE_SOURCE[input.synthetic_kind] ?? "system";
  return null;
}

function originSource(origin: QueuedInput["origin"]): QueueSource | null {
  if (!origin || origin.kind === "operator" || origin.kind === "component") return null;
  if (origin.kind === "extension") return "extension";
  const title = "title_at_send" in origin ? origin.title_at_send : undefined;
  const agent = "agent_name" in origin ? origin.agent_name : undefined;
  const name = title?.trim() || agent?.trim();
  return name ? { name } : "another_session";
}

function sourceOf(input: QueuedInput): QueueSource | null {
  const known = wakeSource(input) ?? originSource(input.origin);
  if (known) return known;
  const owner = input.owner_kind?.trim();
  return owner && owner !== "user" ? "system" : null;
}

const HELD_STATE: Record<string, QueueState> = {
  instance_archived: "held_archived",
  provider_limit: "held_provider",
};

function stateOf(input: QueuedInput): QueueState | null {
  if (input.held) return HELD_STATE[input.held_reason ?? ""] ?? "held";
  switch (input.steer_delivery) {
    case "pending_boundary":
    case "pending_injection":
      return "waiting_tool";
    case "after_turn":
      return "after_turn";
    case "interrupt_fallback":
      return "interrupting";
    default:
      return null;
  }
}

/**
 * The rules of the desktop queue: a message of another session keeps its text, and a held message or
 * one that is on its way takes no change (web parity: `queued-prompt.ts`). An edit replaces the complete
 * text, so a message with the notice of a move keeps its text too.
 */
function actionsOf(input: QueuedInput): QueueAction[] {
  const own = sourceOf(input) === null;
  const fromSession = !own && !wakeSource(input) && input.origin?.kind === "session";
  if (input.status !== "queued" || !(own || fromSession)) return [];
  if (input.held) return ["remove"];
  const actions: QueueAction[] = [];
  if (own && input.origin?.kind !== "component" && !parseMoveArrival(input.text)) {
    actions.push("edit");
  }
  if (input.mode !== "steer" && input.mode !== "interrupt") actions.push("steer");
  return [...actions, "remove"];
}

/** Only the user's own messages count against the cap of the queue. */
export function isQueueFull(queued: readonly QueuedPrompt[], cap: number | undefined): boolean {
  return cap !== undefined && queued.filter(({ source }) => source === null).length >= cap;
}

export function queuedPrompt(input: QueuedInput): QueuedPrompt {
  return {
    id: input.message_id ?? input.id,
    entryId: input.id,
    text: input.text,
    ...promptPreview(input),
    source: sourceOf(input),
    state: stateOf(input),
    imageCount: input.attachments?.length ?? 0,
    actions: actionsOf(input),
  };
}

const SOURCE = {
  monitor: m.mobile_composer_source_monitor,
  session_reply: m.mobile_composer_source_session_reply,
  subagent: m.mobile_composer_source_subagent,
  child_session: m.mobile_composer_source_child_session,
  system: m.mobile_composer_source_system,
  extension: m.mobile_composer_source_extension,
  another_session: m.mobile_composer_source_another_session,
};

const STATE = {
  held_archived: m.mobile_composer_state_held_archived,
  held_provider: m.mobile_composer_state_held_provider,
  held: m.mobile_composer_state_held,
  waiting_tool: m.mobile_composer_state_waiting_tool,
  after_turn: m.mobile_composer_state_after_turn,
  interrupting: m.mobile_composer_state_interrupting,
};

const MONITORS = {
  one: m.mobile_composer_source_monitors_one,
  other: m.mobile_composer_source_monitors_other,
};

const IMAGES = {
  one: m.mobile_composer_queued_images_one,
  other: m.mobile_composer_queued_images_other,
};

function sourceText(source: QueueSource, locale: Locale): string {
  if (typeof source === "string") return SOURCE[source]({}, { locale });
  if ("name" in source) return source.name;
  if ("children" in source) {
    return m.mobile_composer_source_child_session_updates({ count: source.children }, { locale });
  }
  const count = source.monitors;
  return MONITORS[pluralForm(count, locale)]({ count }, { locale });
}

export function queuedPreviewText(
  { preview, code }: Pick<QueuedPrompt, "preview" | "code">,
  locale: Locale
): string {
  if (preview !== null) return preview;
  return code
    ? m.mobile_composer_queued_code_block({}, { locale })
    : m.mobile_composer_queued_message({}, { locale });
}

/** What the row says below the message: who sent it, its images, and when it runs. */
export function queuedFacts(
  { source, imageCount: count, state }: Pick<QueuedPrompt, "source" | "imageCount" | "state">,
  locale: Locale
): string[] {
  return [
    source && sourceText(source, locale),
    count > 0 ? IMAGES[pluralForm(count, locale)]({ count }, { locale }) : null,
    state && STATE[state]({}, { locale }),
  ].filter(fact => fact !== null);
}
